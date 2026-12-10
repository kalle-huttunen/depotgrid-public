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

// SyncBuild verifies the Ed25519 manifest signature locally, enforces path confinement inside targetDir,
// streams local FastCDC chunks from disk, downloads missing chunks into an on-disk staging cache, and swaps files atomically.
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

	// Validate every manifest destination path upfront before touching the filesystem.
	destPaths := make([]string, len(manifest.Files))
	for i, fm := range manifest.Files {
		destPath, pathErr := chunker.ResolveConfinedPath(targetDir, fm.RelativePath)
		if pathErr != nil {
			return SyncStats{}, pathErr
		}
		destPaths[i] = destPath
	}

	// Index existing local installation chunk offsets without buffering file bytes in RAM.
	localLocs := make(map[string]chunker.LocalChunkLocation)
	if _, statErr := os.Stat(targetDir); statErr == nil {
		if indexed, idxErr := chunker.IndexDirectoryChunks(targetDir); idxErr == nil {
			localLocs = indexed.ChunkLocations
		}
	}

	urlByHash := make(map[string]*depotgridv1.PresignedChunkDownload, len(resp.Msg.GetChunkDownloads()))
	for _, d := range resp.Msg.GetChunkDownloads() {
		urlByHash[d.GetChunkSha256()] = d
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return SyncStats{}, err
	}
	chunkCacheDir, err := os.MkdirTemp(targetDir, ".depot-chunk-cache-*")
	if err != nil {
		return SyncStats{}, err
	}
	defer func() { _ = os.RemoveAll(chunkCacheDir) }()

	fetchedFiles := make(map[string]string)
	var stats SyncStats
	stats.BuildVersion = manifest.BuildVersion
	stats.SigningKeyID = manifest.SigningKeyID
	stats.TotalBytes = manifest.TotalBytes

	type stagedSwap struct {
		tmpPath  string
		destPath string
	}
	var swaps []stagedSwap

	for i, fm := range manifest.Files {
		destPath := destPaths[i]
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
			if loc, ok := localLocs[chRef.ChunkSHA256]; ok {
				raw, rErr := chunker.ReadRawChunk(loc)
				if rErr == nil {
					rawChunk = raw
					stats.ReusedLocalBytes += int64(len(rawChunk))
				}
			}
			if rawChunk == nil {
				if cachedPath, ok := fetchedFiles[chRef.ChunkSHA256]; ok {
					raw, rErr := os.ReadFile(cachedPath)
					if rErr != nil {
						_ = outFile.Close()
						return SyncStats{}, rErr
					}
					rawChunk = raw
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
					cachePath := filepath.Join(chunkCacheDir, chRef.ChunkSHA256+".raw")
					if wErr := os.WriteFile(cachePath, raw, 0o600); wErr != nil {
						_ = outFile.Close()
						return SyncStats{}, wErr
					}
					fetchedFiles[chRef.ChunkSHA256] = cachePath
					rawChunk = raw
					stats.DownloadedChunks++
					stats.DownloadedRawBytes += int64(len(rawChunk))
				}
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
		swaps = append(swaps, stagedSwap{tmpPath: tmpPath, destPath: destPath})
	}

	// Swap all verified staged files into place only after every local chunk read and hash verification completes.
	for _, sw := range swaps {
		if err := os.Rename(sw.tmpPath, sw.destPath); err != nil {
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
	compBytes, err := io.ReadAll(io.LimitReader(resp.Body, chunker.MaxChunkSize*2))
	if err != nil {
		return nil, err
	}
	return chunker.DecompressAndVerify(compBytes, expectedCompSHA, expectedRawSHA)
}
