package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"depotgrid/pkg/chunker"
	"depotgrid/pkg/s3presign"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	migrateDir := flag.String("migrations", "migrations/expand", "expand migrations directory to apply before seeding")
	skipMinio := flag.Bool("skip-minio", false, "skip seeding initial synthetic FastCDC build into MinIO")
	keyOutFile := flag.String("write-ephemeral-key", ".local-cluster/depot-signing-k1.key", "path to write ephemeral Ed25519 private key hex")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	dsn := envOr("DATABASE_URL", "postgres://depotgrid:local_compose_only@127.0.0.1:5436/depotgrid?sslmode=disable")
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed connect db: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	if *migrateDir != "" {
		if err := applySQLDirectory(ctx, pool, *migrateDir); err != nil {
			fmt.Fprintf(os.Stderr, "seed migrations failed: %v\n", err)
			os.Exit(1)
		}
	}

	if err := seedCatalogAndDemoAccount(ctx, pool); err != nil {
		fmt.Fprintf(os.Stderr, "seed catalog failed: %v\n", err)
		os.Exit(1)
	}

	pubHex, privHex, err := ensureSigningKeyK1(ctx, pool, *keyOutFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seed signing key failed: %v\n", err)
		os.Exit(1)
	}
	_ = pubHex

	if !*skipMinio && privHex != "" {
		if err := seedInitialDepotBuild(ctx, pool, privHex); err != nil {
			fmt.Fprintf(os.Stderr, "seed initial depot build warning: %v\n", err)
		}
	}

	fmt.Println("OK: expand migrations, fictional 8-game catalog, demo wallet, and Ed25519 keyring seeded")
}

func applySQLDirectory(ctx context.Context, pool *pgxpool.Pool, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".sql" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		sqlBytes, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil {
			return readErr
		}
		if _, execErr := pool.Exec(ctx, string(sqlBytes)); execErr != nil {
			return fmt.Errorf("apply %s: %w", name, execErr)
		}
	}
	return nil
}

func seedCatalogAndDemoAccount(ctx context.Context, pool *pgxpool.Pool) error {
	now := time.Now().UTC()
	for _, st := range fictionalStudios {
		const q = `
INSERT INTO studios (id, slug, display_name, country_code)
VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO UPDATE SET display_name = EXCLUDED.display_name, country_code = EXCLUDED.country_code`
		if _, err := pool.Exec(ctx, q, st.ID, st.Slug, st.DisplayName, st.CountryCode); err != nil {
			return err
		}
	}

	for _, g := range fictionalGames {
		const gameSQL = `
INSERT INTO games (id, studio_id, slug, title, tagline, description, genres, cover_seed, base_price_cents, default_currency, released_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'EUR', $10)
ON CONFLICT (id) DO UPDATE
   SET title = EXCLUDED.title,
       tagline = EXCLUDED.tagline,
       description = EXCLUDED.description,
       genres = EXCLUDED.genres,
       cover_seed = EXCLUDED.cover_seed,
       base_price_cents = EXCLUDED.base_price_cents`
		if _, err := pool.Exec(ctx, gameSQL, g.ID, g.StudioID, g.Slug, g.Title, g.Tagline, g.Description, g.Genres, g.CoverSeed, g.EURCents, now.Add(-60*24*time.Hour)); err != nil {
			return err
		}

		tiers := []struct {
			region   string
			currency string
			cents    int64
		}{
			{"EU", "EUR", g.EURCents},
			{"US", "USD", g.USDCents},
			{"GB", "GBP", g.GBPCents},
		}
		for _, tr := range tiers {
			const tierSQL = `
INSERT INTO regional_price_tiers (game_id, region_code, currency_code, amount_cents, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (game_id, region_code) DO UPDATE SET currency_code = EXCLUDED.currency_code, amount_cents = EXCLUDED.amount_cents`
			if _, err := pool.Exec(ctx, tierSQL, g.ID, tr.region, tr.currency, tr.cents); err != nil {
				return err
			}
		}

		if g.DiscountPct > 0 {
			saleID := "sale-autumn-" + g.Slug
			const saleSQL = `
INSERT INTO sale_windows (id, game_id, campaign_name, discount_percent, starts_at, ends_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO UPDATE SET discount_percent = EXCLUDED.discount_percent, starts_at = EXCLUDED.starts_at, ends_at = EXCLUDED.ends_at`
			if _, err := pool.Exec(ctx, saleSQL, saleID, g.ID, g.CampaignName, g.DiscountPct, now.Add(-24*time.Hour), now.Add(14*24*time.Hour)); err != nil {
				return err
			}
		}

		activities := []map[string]any{
			{"id": "act-1-" + g.Slug, "kind": "patch", "summary": "Build 1.4.2 FastCDC delta manifest published with Zstd chunk compression.", "published_at_unix_ms": now.Add(-6 * time.Hour).UnixMilli()},
			{"id": "act-2-" + g.Slug, "kind": "note", "summary": "Regional Linux and Vulkan shader pre-cache layout verified.", "published_at_unix_ms": now.Add(-48 * time.Hour).UnixMilli()},
		}
		actJSON, _ := json.Marshal(activities)
		const enrichSQL = `
INSERT INTO game_enrichments (game_id, positive_ratings, total_ratings, headline, recent_activity_json, recommended_slugs, simulated_players, peak_24h_players, updated_at)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, NOW())
ON CONFLICT (game_id) DO UPDATE
   SET positive_ratings = EXCLUDED.positive_ratings,
       total_ratings = EXCLUDED.total_ratings,
       recent_activity_json = EXCLUDED.recent_activity_json,
       simulated_players = EXCLUDED.simulated_players,
       peak_24h_players = EXCLUDED.peak_24h_players`
		if _, err := pool.Exec(ctx, enrichSQL, g.ID, g.PositiveRatings, g.TotalRatings, g.Headline, string(actJSON), g.Recommended, g.CurrentPlayers, g.Peak24hPlayers); err != nil {
			return err
		}
	}

	const acctSQL = `
INSERT INTO accounts (id, handle, region_code, currency_code, wallet_balance_cents)
VALUES ('acct-player-01', 'nordic-player-01', 'EU', 'EUR', 12500)
ON CONFLICT (id) DO NOTHING`
	if _, err := pool.Exec(ctx, acctSQL); err != nil {
		return err
	}

	const entSQL = `
INSERT INTO entitlements (account_id, game_id, source_order_id)
VALUES ('acct-player-01', 'game-frostline-express', 'ord-seed-001')
ON CONFLICT (account_id, game_id) DO NOTHING`
	_, err := pool.Exec(ctx, entSQL)
	return err
}

func ensureSigningKeyK1(ctx context.Context, pool *pgxpool.Pool, outFile string) (string, string, error) {
	var existingPub string
	err := pool.QueryRow(ctx, `SELECT public_key_hex FROM signing_keys WHERE key_id = 'k1'`).Scan(&existingPub)
	if err == nil && existingPub != "" {
		if outFile != "" {
			if raw, readErr := os.ReadFile(outFile); readErr == nil {
				return existingPub, string(bytes.TrimSpace(raw)), nil
			}
		}
		return existingPub, "", nil
	}

	pubHex, privHex, err := chunker.GenerateEd25519KeyPair()
	if err != nil {
		return "", "", err
	}
	const q = `
INSERT INTO signing_keys (key_id, public_key_hex, status, activated_at)
VALUES ('k1', $1, 'active', NOW())
ON CONFLICT (key_id) DO NOTHING`
	if _, err := pool.Exec(ctx, q, pubHex); err != nil {
		return "", "", err
	}
	if outFile != "" {
		_ = os.MkdirAll(filepath.Dir(outFile), 0o700)
		_ = os.WriteFile(outFile, []byte(privHex+"\n"), 0o600)
	}
	return pubHex, privHex, nil
}

func makeDeterministicPayload(size int, baseSeed uint64) []byte {
	payload := make([]byte, size)
	for off := 0; off < len(payload); off += 32 {
		var blk [8]byte
		binary.LittleEndian.PutUint64(blk[:], baseSeed+uint64(off))
		sum := sha256.Sum256(blk[:])
		copy(payload[off:], sum[:])
	}
	return payload
}

func seedInitialDepotBuild(ctx context.Context, pool *pgxpool.Pool, privHex string) error {
	presigner, err := s3presign.New(s3presign.Config{
		InternalEndpoint: envOr("MINIO_ENDPOINT", "127.0.0.1:8510"),
		PublicURL:        envOr("MINIO_PUBLIC_ENDPOINT", "http://127.0.0.1:8510"),
		AccessKey:        envOr("MINIO_ACCESS_KEY", "depotgrid_local"),
		SecretKey:        envOr("MINIO_SECRET_KEY", "local_compose_only"),
		Bucket:           envOr("MINIO_BUCKET", "depot-chunks"),
	})
	if err != nil {
		return err
	}
	if err := presigner.EnsureBucket(ctx); err != nil {
		return err
	}

	// Shared runtime pack across all 8 titles demonstrates cross-game FastCDC content-addressed deduplication.
	sharedEngine := makeDeterministicPayload(640*1024, 4200)
	uploaded := make(map[string]bool)

	for idx, g := range fictionalGames {
		gameDir, dirErr := os.MkdirTemp("", "depotgrid-seed-"+g.Slug+"-*")
		if dirErr != nil {
			return dirErr
		}
		if err := os.WriteFile(filepath.Join(gameDir, "common-runtime.pak"), sharedEngine, 0o644); err != nil {
			_ = os.RemoveAll(gameDir)
			return err
		}
		packName := g.Slug + "-core.pak"
		if g.ID == "game-frostline-express" {
			packName = "frostline-core.pak"
		}
		gamePayload := makeDeterministicPayload(960*1024, uint64(10000+idx*4096))
		if err := os.WriteFile(filepath.Join(gameDir, packName), gamePayload, 0o644); err != nil {
			_ = os.RemoveAll(gameDir)
			return err
		}

		sliced, sliceErr := chunker.SliceDirectory(gameDir)
		_ = os.RemoveAll(gameDir)
		if sliceErr != nil {
			return sliceErr
		}

		for hash, ch := range sliced.UniqueChunks {
			if uploaded[hash] {
				continue
			}
			objKey := "chunks/" + hash[:2] + "/" + hash + ".zst"
			putURL, pErr := presigner.PresignPut(ctx, objKey)
			if pErr != nil {
				return pErr
			}
			req, rErr := http.NewRequestWithContext(ctx, http.MethodPut, putURL, bytes.NewReader(ch.CompressedData))
			if rErr != nil {
				return rErr
			}
			resp, doErr := http.DefaultClient.Do(req)
			if doErr != nil {
				return doErr
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 300 {
				return fmt.Errorf("upload seed chunk status %d", resp.StatusCode)
			}
			const chunkSQL = `
INSERT INTO depot_chunks (chunk_sha256, compressed_sha256, uncompressed_bytes, compressed_bytes, object_key)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (chunk_sha256) DO NOTHING`
			if _, err := pool.Exec(ctx, chunkSQL, ch.ChunkSHA256, ch.CompressedSHA256, ch.UncompressedBytes, ch.CompressedBytes, objKey); err != nil {
				return err
			}
			uploaded[hash] = true
		}

		manifest := chunker.Manifest{
			GameID:          g.ID,
			Channel:         "stable",
			BuildVersion:    "1.4.2",
			SigningKeyID:    "k1",
			TotalBytes:      sliced.TotalBytes,
			ChunkCount:      len(sliced.UniqueChunks),
			CreatedAtUnixMs: time.Now().UTC().UnixMilli(),
			Files:           sliced.Files,
		}
		canonical, mSHA, cErr := manifest.CanonicalJSON()
		if cErr != nil {
			return cErr
		}
		sigHex, sErr := chunker.SignCanonicalManifest(privHex, canonical)
		if sErr != nil {
			return sErr
		}

		buildID := "build-" + g.Slug + "-142"
		const buildSQL = `
INSERT INTO depot_builds (id, game_id, channel, build_version, signing_key_id, manifest_json, manifest_sha256, signature_hex, total_bytes, chunk_count)
VALUES ($1, $2, 'stable', '1.4.2', 'k1', $3, $4, $5, $6, $7)
ON CONFLICT (game_id, channel, build_version) DO NOTHING`
		if _, err := pool.Exec(ctx, buildSQL, buildID, g.ID, canonical, mSHA, sigHex, manifest.TotalBytes, manifest.ChunkCount); err != nil {
			return err
		}
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
