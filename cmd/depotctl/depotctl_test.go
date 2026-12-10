package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"depotgrid/pkg/chunker"
	"depotgrid/pkg/idempotency"
	"depotgrid/pkg/s3presign"
	"depotgrid/services/depot-service/servertest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
)

func synthBytes(size int, seed uint64) []byte {
	buf := make([]byte, size)
	var blk [8]byte
	for off := 0; off < size; off += 32 {
		binary.LittleEndian.PutUint64(blk[:], seed+uint64(off))
		sum := sha256.Sum256(blk[:])
		copy(buf[off:], sum[:])
	}
	return buf
}

func TestEndToEndTwelveMiBFastCDCDeltaPatchAndDLQIsolation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping MinIO/Postgres/NATS depotctl e2e test in -short mode")
	}

	dsn := envOrTest("DATABASE_URL", "postgres://depotgrid:local_compose_only@127.0.0.1:5436/depotgrid?sslmode=disable")
	minioEndpoint := envOrTest("MINIO_ENDPOINT", "127.0.0.1:8510")
	minioPublic := envOrTest("MINIO_PUBLIC_ENDPOINT", "http://127.0.0.1:8510")
	natsURL := envOrTest("NATS_URL", "nats://127.0.0.1:8522")

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil || adminPool.Ping(ctx) != nil {
		if adminPool != nil {
			adminPool.Close()
		}
		t.Skip("postgres unreachable for depotctl e2e test")
	}
	defer adminPool.Close()

	nc, err := nats.Connect(natsURL, nats.Timeout(2*time.Second))
	if err != nil {
		t.Skipf("nats unreachable (%v)", err)
	}
	defer nc.Close()
	js, err := nc.JetStream()
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}

	uid, _ := idempotency.NewUUID()
	shortID := strings.ReplaceAll(uid[:8], "-", "")
	schemaName := "test_depot_" + shortID
	bucketName := "depot-test-" + shortID

	presigner, err := s3presign.New(s3presign.Config{
		InternalEndpoint: minioEndpoint,
		PublicURL:        minioPublic,
		AccessKey:        envOrTest("MINIO_ACCESS_KEY", "depotgrid_local"),
		SecretKey:        envOrTest("MINIO_SECRET_KEY", "local_compose_only"),
		Bucket:           bucketName,
	})
	if err != nil || presigner.EnsureBucket(ctx) != nil {
		t.Skip("minio unreachable for depotctl e2e test")
	}

	_, err = adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", pgx.Identifier{schemaName}.Sanitize()))
	if err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", pgx.Identifier{schemaName}.Sanitize()))
	})

	cfg, _ := pgxpool.ParseConfig(dsn)
	cfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("scoped pool: %v", err)
	}
	defer pool.Close()

	sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "migrations", "expand", "003_depot_manifests_keys.sql"))
	if err != nil {
		t.Fatalf("read 003 migration: %v", err)
	}
	if _, err := pool.Exec(ctx, string(sqlBytes)); err != nil {
		t.Fatalf("apply 003 migration: %v", err)
	}

	pub1, priv1, err := chunker.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO signing_keys (key_id, public_key_hex, status) VALUES ('k1', $1, 'active')`, pub1); err != nil {
		t.Fatalf("insert signing key: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO entitlements (account_id, game_id, source_order_id) VALUES ('acct-player-01', 'game-karelian-signal', 'ord-1')`); err != nil {
		t.Fatalf("insert entitlement: %v", err)
	}

	harness, err := servertest.Start(ctx, pool, js, presigner)
	if err != nil {
		t.Fatalf("start depot test harness: %v", err)
	}
	srv := harness.Server
	defer srv.Close()

	// Create 12 MiB multi-file build v1.0 (two 6 MiB asset packs).
	buildDir := t.TempDir()
	installDir := t.TempDir()
	packA := synthBytes(6*1024*1024, 100)
	packB := synthBytes(6*1024*1024, 500000)
	if err := os.WriteFile(filepath.Join(buildDir, "world_a.pak"), packA, 0o644); err != nil {
		t.Fatalf("write packA: %v", err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "world_b.pak"), packB, 0o644); err != nil {
		t.Fatalf("write packB: %v", err)
	}

	pushV1, err := PushBuild(ctx, srv.URL, "game-karelian-signal", "stable", "1.0.0", buildDir, "k1", priv1, nil)
	if err != nil {
		t.Fatalf("PushBuild v1.0.0: %v", err)
	}
	if pushV1.TotalBytes != 12*1024*1024 {
		t.Fatalf("expected 12 MiB total, got %d", pushV1.TotalBytes)
	}

	syncV1, err := SyncBuild(ctx, srv.URL, "acct-player-01", "game-karelian-signal", "stable", installDir, nil)
	if err != nil {
		t.Fatalf("SyncBuild v1.0.0: %v", err)
	}
	if syncV1.DownloadedRawBytes != 12*1024*1024 {
		t.Fatalf("expected initial sync to download 12 MiB, got %d", syncV1.DownloadedRawBytes)
	}

	// Mutate 4 KiB inside packA for v1.1.0; packB and >85% of total chunks stay identical.
	mutatedA := append([]byte(nil), packA...)
	copy(mutatedA[2*1024*1024:], synthBytes(4096, 999999))
	if err := os.WriteFile(filepath.Join(buildDir, "world_a.pak"), mutatedA, 0o644); err != nil {
		t.Fatalf("write mutated packA: %v", err)
	}

	pushV2, err := PushBuild(ctx, srv.URL, "game-karelian-signal", "stable", "1.1.0", buildDir, "k1", priv1, nil)
	if err != nil {
		t.Fatalf("PushBuild v1.1.0: %v", err)
	}
	uploadRatio := float64(pushV2.UploadedRawBytes) / float64(pushV2.TotalBytes)
	if uploadRatio >= 0.15 {
		t.Fatalf("expected v1.1.0 patch upload < 15%% bytes, uploaded %.1f%% (%d/%d)", uploadRatio*100, pushV2.UploadedRawBytes, pushV2.TotalBytes)
	}

	syncV2, err := SyncBuild(ctx, srv.URL, "acct-player-01", "game-karelian-signal", "stable", installDir, nil)
	if err != nil {
		t.Fatalf("SyncBuild v1.1.0: %v", err)
	}
	dlRatio := float64(syncV2.DownloadedRawBytes) / float64(syncV2.TotalBytes)
	if dlRatio >= 0.15 {
		t.Fatalf("expected v1.1.0 delta sync download < 15%% bytes, downloaded %.1f%%", dlRatio*100)
	}

	installedA, err := os.ReadFile(filepath.Join(installDir, "world_a.pak"))
	if err != nil || !bytes.Equal(installedA, mutatedA) {
		t.Fatalf("patched world_a.pak did not match expected bytes")
	}

	// Verify poison-pill isolation and dlq-replay recovery.
	poisonID := "poison-" + shortID
	if err := runDLQReplay(ctx, []string{"--nats-url", natsURL, "--inject-poison-id", poisonID}); err != nil {
		t.Fatalf("inject poison: %v", err)
	}
	fixFile := filepath.Join(t.TempDir(), "repaired.json")
	fixBody := fmt.Sprintf(`{"order_id":"ord-repaired-%s","account_id":"acct-player-01","game_ids":["game-orbital-salvage"],"currency_code":"EUR","total_cents":1249}`, shortID)
	_ = os.WriteFile(fixFile, []byte(fixBody), 0o644)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		info, sErr := js.StreamInfo("COMMERCE_DLQ")
		if sErr == nil && info.State.Msgs > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if err := runDLQReplay(ctx, []string{"--nats-url", natsURL, "--msg-id", poisonID, "--fix-payload", fixFile}); err != nil {
		t.Fatalf("dlq replay: %v", err)
	}

	var owned bool
	grantDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(grantDeadline) {
		owned, _ = harness.HasEntitlement(ctx, "acct-player-01", "game-orbital-salvage")
		if owned {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !owned {
		t.Fatalf("expected replayed DLQ order to grant game-orbital-salvage entitlement")
	}
}

func envOrTest(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
