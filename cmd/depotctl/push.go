package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/chunker"
	"depotgrid/pkg/telemetry"

	"connectrpc.com/connect"
)

// PushStats summarizes one content-addressed build upload.
type PushStats struct {
	BuildID            string
	ManifestSHA256     string
	TotalBytes         int64
	UploadedChunks     int
	UploadedRawBytes   int64
	DeduplicatedChunks int32
	DeduplicatedBytes  int64
}

func resolveOperatorCode(explicit string) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("DEPOT_OPERATOR_CODE")); v != "" {
		return v
	}
	if raw, err := os.ReadFile(".local-cluster/operator.code"); err == nil {
		if v := strings.TrimSpace(string(raw)); v != "" {
			return v
		}
	}
	return "local-dev-operator"
}

func runPush(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("push", flag.ContinueOnError)
	rpcURL := fs.String("rpc-url", "http://127.0.0.1:8503", "DepotService Connect-RPC base URL")
	gameID := fs.String("game-id", "", "game ID (for example game-karelian-signal)")
	channel := fs.String("channel", "stable", "release channel (stable or beta)")
	version := fs.String("version", "", "immutable build version string")
	dir := fs.String("dir", "", "local build directory to slice via FastCDC")
	keyID := fs.String("key-id", "k1", "active Ed25519 signing key ID")
	keyFile := fs.String("key-file", ".local-cluster/depot-signing-k1.key", "path to hex-encoded Ed25519 private key")
	opCode := fs.String("operator-code", "", "operator authorization code (or DEPOT_OPERATOR_CODE)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *gameID == "" || *version == "" || *dir == "" {
		return fmt.Errorf("--game-id, --version, and --dir are required")
	}

	rawKey, err := os.ReadFile(*keyFile)
	if err != nil {
		return fmt.Errorf("read signing key %s: %w", *keyFile, err)
	}
	privHex := strings.TrimSpace(string(rawKey))

	stats, err := PushBuildWithCode(ctx, *rpcURL, *gameID, *channel, *version, *dir, *keyID, privHex, resolveOperatorCode(*opCode), nil)
	if err != nil {
		return err
	}
	fmt.Printf(
		"PUBLISHED build_id=%s version=%s total_bytes=%d uploaded_chunks=%d uploaded_bytes=%d dedup_chunks=%d dedup_bytes=%d\n",
		stats.BuildID, *version, stats.TotalBytes, stats.UploadedChunks, stats.UploadedRawBytes, stats.DeduplicatedChunks, stats.DeduplicatedBytes,
	)
	return nil
}

// PushBuild slices dir via streaming FastCDC, uploads missing chunks directly to object storage, and publishes the signed manifest.
func PushBuild(
	ctx context.Context,
	rpcURL, gameID, channel, version, dir, keyID, privKeyHex string,
	httpClient *http.Client,
) (PushStats, error) {
	return PushBuildWithCode(ctx, rpcURL, gameID, channel, version, dir, keyID, privKeyHex, resolveOperatorCode(""), httpClient)
}

// PushBuildWithCode executes PushBuild with an explicit operator authorization code.
func PushBuildWithCode(
	ctx context.Context,
	rpcURL, gameID, channel, version, dir, keyID, privKeyHex, operatorCode string,
	httpClient *http.Client,
) (PushStats, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	indexed, err := chunker.IndexDirectoryChunks(dir)
	if err != nil {
		return PushStats{}, fmt.Errorf("index directory chunks: %w", err)
	}

	metas := make([]*depotgridv1.ChunkMeta, 0, len(indexed.ChunkLocations))
	for _, loc := range indexed.ChunkLocations {
		metas = append(metas, &depotgridv1.ChunkMeta{
			ChunkSha256:       loc.ChunkSHA256,
			CompressedSha256:  loc.CompressedSHA256,
			UncompressedBytes: loc.UncompressedBytes,
			CompressedBytes:   loc.CompressedBytes,
		})
	}

	cli := depotgridv1connect.NewDepotServiceClient(httpClient, rpcURL)
	prepReq := connect.NewRequest(&depotgridv1.PrepareUploadRequest{
		GameId: gameID,
		Chunks: metas,
	})
	prepReq.Header().Set(telemetry.HeaderOperatorCode, operatorCode)
	prepResp, err := cli.PrepareUpload(ctx, prepReq)
	if err != nil {
		return PushStats{}, fmt.Errorf("prepare upload: %w", err)
	}

	var uploadedRawBytes int64
	for _, target := range prepResp.Msg.GetRequiredUploads() {
		loc, ok := indexed.ChunkLocations[target.GetChunkSha256()]
		if !ok {
			return PushStats{}, fmt.Errorf("unknown required chunk %s", target.GetChunkSha256())
		}
		compBytes, cErr := chunker.ReadAndCompressChunk(loc)
		if cErr != nil {
			return PushStats{}, fmt.Errorf("compress chunk %s: %w", loc.ChunkSHA256, cErr)
		}
		putReq, reqErr := http.NewRequestWithContext(ctx, http.MethodPut, target.GetPutUrl(), bytes.NewReader(compBytes))
		if reqErr != nil {
			return PushStats{}, reqErr
		}
		putResp, doErr := httpClient.Do(putReq)
		if doErr != nil {
			return PushStats{}, fmt.Errorf("direct chunk PUT %s: %w", loc.ChunkSHA256, doErr)
		}
		_ = putResp.Body.Close()
		if putResp.StatusCode >= 300 {
			return PushStats{}, fmt.Errorf("direct chunk PUT %s failed with HTTP %d", loc.ChunkSHA256, putResp.StatusCode)
		}
		uploadedRawBytes += loc.UncompressedBytes
	}

	manifest := chunker.Manifest{
		GameID:          gameID,
		Channel:         channel,
		BuildVersion:    version,
		SigningKeyID:    keyID,
		TotalBytes:      indexed.TotalBytes,
		ChunkCount:      len(indexed.ChunkLocations),
		CreatedAtUnixMs: time.Now().UTC().UnixMilli(),
		Files:           indexed.Files,
	}
	canonical, _, err := manifest.CanonicalJSON()
	if err != nil {
		return PushStats{}, err
	}
	sigHex, err := chunker.SignCanonicalManifest(privKeyHex, canonical)
	if err != nil {
		return PushStats{}, err
	}

	pubReq := connect.NewRequest(&depotgridv1.PublishBuildRequest{
		ManifestCanonicalJson: canonical,
		SignatureHex:          sigHex,
	})
	pubReq.Header().Set(telemetry.HeaderOperatorCode, operatorCode)
	pubResp, err := cli.PublishBuild(ctx, pubReq)
	if err != nil {
		return PushStats{}, fmt.Errorf("publish build: %w", err)
	}

	return PushStats{
		BuildID:            pubResp.Msg.GetBuildId(),
		ManifestSHA256:     pubResp.Msg.GetManifestSha256(),
		TotalBytes:         indexed.TotalBytes,
		UploadedChunks:     len(prepResp.Msg.GetRequiredUploads()),
		UploadedRawBytes:   uploadedRawBytes,
		DeduplicatedChunks: prepResp.Msg.GetDeduplicatedChunks(),
		DeduplicatedBytes:  prepResp.Msg.GetDeduplicatedBytes(),
	}, nil
}
