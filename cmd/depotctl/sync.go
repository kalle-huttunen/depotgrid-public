package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/chunker"

	"connectrpc.com/connect"
)

// SyncStats summarizes one player installation or delta-patch update.
type SyncStats struct {
	BuildVersion       string
	SigningKeyID       string
	TotalBytes         int64
	ReusedLocalBytes   int64
	DownloadedRawBytes int64
	DownloadedChunks   int
}

func runSync(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	rpcURL := fs.String("rpc-url", "http://127.0.0.1:8503", "DepotService Connect-RPC base URL")
	accountID := fs.String("account-id", "acct-player-01", "buyer account ID")
	gameID := fs.String("game-id", "", "game ID to install or patch")
	channel := fs.String("channel", "stable", "release channel")
	dir := fs.String("dir", "", "local installation target directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *gameID == "" || *dir == "" {
		return fmt.Errorf("--game-id and --dir are required")
	}

	stats, err := SyncBuild(ctx, *rpcURL, *accountID, *gameID, *channel, *dir, nil)
	if err != nil {
		return err
	}
	fmt.Printf(
		"SYNCED version=%s key=%s total_bytes=%d reused_local_bytes=%d downloaded_chunks=%d downloaded_bytes=%d\n",
		stats.BuildVersion, stats.SigningKeyID, stats.TotalBytes, stats.ReusedLocalBytes, stats.DownloadedChunks, stats.DownloadedRawBytes,
	)
	return nil
}

// SyncBuild verifies the Ed25519 manifest signature locally, reuses matching local FastCDC chunks,
// downloads only changed chunks directly from pre-signed MinIO GET URLs, and swaps files atomically.
func SyncBuild(
	ctx context.Context,
	rpcURL, accountID, gameID, channel, targetDir string,
	httpClient *http.Client,
) (SyncStats, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	cli := depotgridv1connect.NewDepotServiceClient(httpClient, rpcURL)
	resp, err := cli.GetDownloadPlan(ctx, connect.NewRequest(&depotgridv1.GetDownloadPlanRequest{
		AccountId: accountID,
		GameId:    gameID,
		Channel:   channel,
	}))
	if err != nil {
		return SyncStats{}, fmt.Errorf("get download plan: %w", err)
	}

	canonicalJSON := resp.Msg.GetManifestCanonicalJson()
	var manifest chunker.Manifest
	if err := json.Unmarshal([]byte(canonicalJSON), &manifest); err != nil {
		return SyncStats{}, fmt.Errorf("decode manifest: %w", err)
	}

	trusted := make([]chunker.TrustedKey, 0, len(resp.Msg.GetTrustedKeys()))
	for _, k := range resp.Msg.GetTrustedKeys() {
		trusted = append(trusted, chunker.TrustedKey{
			KeyID:            k.GetKeyId(),
			PublicKeyHex:     k.GetPublicKeyHex(),
			Status:           k.GetStatus(),
			GraceUntilUnixMs: k.GetGraceUntilUnixMs(),
		})
	}
	if err := chunker.VerifyManifestWithKeyring(canonicalJSON, resp.Msg.GetSignatureHex(), manifest.SigningKeyID, trusted, time.Now().UTC()); err != nil {
		return SyncStats{}, fmt.Errorf("client manifest signature verification failed: %w", err)
	}

	// Index existing local installation chunks via FastCDC so unchanged chunks require zero network transfer.
	localChunks := make(map[string][]byte)
	if _, statErr := os.Stat(targetDir); statErr == nil {
		if existing, sliceErr := chunker.SliceDirectory(targetDir); sliceErr == nil {
			for hash, ch := range existing.UniqueChunks {
				raw, decErr := chunker.DecompressAndVerify(ch.CompressedData, ch.CompressedSHA256, ch.ChunkSHA256)
				if decErr == nil {
					localChunks[hash] = raw
				}
			}
		}
	}

	urlByHash := make(map[string]*depotgridv1.PresignedChunkDownload, len(resp.Msg.GetChunkDownloads()))
	for _, d := range resp.Msg.GetChunkDownloads() {
		urlByHash[d.GetChunkSha256()] = d
	}

	fetchedChunks := make(map[string][]byte)
	var stats SyncStats
	stats.BuildVersion = manifest.BuildVersion
	stats.SigningKeyID = manifest.SigningKeyID
	stats.TotalBytes = manifest.TotalBytes

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return SyncStats{}, err
	}

	for _, fm := range manifest.Files {
		destPath := filepath.Join(targetDir, filepath.FromSlash(fm.RelativePath))
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return SyncStats{}, err
		}

		tmpPath := destPath + ".depot-tmp"
		outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(fm.Mode))
		if err != nil {
			return SyncStats{}, err
		}

		fileHasher := sha256.New()
		for _, chRef := range fm.Chunks {
			var rawChunk []byte
			if local, ok := localChunks[chRef.ChunkSHA256]; ok {
				rawChunk = local
				stats.ReusedLocalBytes += int64(len(rawChunk))
			} else if cachedNet, ok := fetchedChunks[chRef.ChunkSHA256]; ok {
				rawChunk = cachedNet
			} else {
				dlMeta, ok := urlByHash[chRef.ChunkSHA256]
				if !ok {
					_ = outFile.Close()
					return SyncStats{}, fmt.Errorf("missing presigned GET URL for chunk %s", chRef.ChunkSHA256)
				}
				raw, dlErr := downloadAndVerifyChunk(ctx, httpClient, dlMeta.GetGetUrl(), dlMeta.GetCompressedSha256(), chRef.ChunkSHA256)
				if dlErr != nil {
					_ = outFile.Close()
					return SyncStats{}, dlErr
				}
				fetchedChunks[chRef.ChunkSHA256] = raw
				rawChunk = raw
				stats.DownloadedChunks++
				stats.DownloadedRawBytes += int64(len(rawChunk))
			}

			if _, wErr := outFile.Write(rawChunk); wErr != nil {
				_ = outFile.Close()
				return SyncStats{}, wErr
			}
			_, _ = fileHasher.Write(rawChunk)
		}

		if err := outFile.Close(); err != nil {
			return SyncStats{}, err
		}
		if gotFileSHA := hex.EncodeToString(fileHasher.Sum(nil)); gotFileSHA != fm.FileSHA256 {
			_ = os.Remove(tmpPath)
			return SyncStats{}, fmt.Errorf("reassembled file %s sha256 mismatch: expected %s, got %s", fm.RelativePath, fm.FileSHA256, gotFileSHA)
		}
		if err := os.Rename(tmpPath, destPath); err != nil {
			return SyncStats{}, err
		}
	}
	return stats, nil
}

func downloadAndVerifyChunk(ctx context.Context, httpClient *http.Client, getURL, expectedCompSHA, expectedRawSHA string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, getURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("direct chunk GET %s: %w", expectedRawSHA, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("direct chunk GET %s returned HTTP %d", expectedRawSHA, resp.StatusCode)
	}
	compBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return chunker.DecompressAndVerify(compBytes, expectedCompSHA, expectedRawSHA)
}
