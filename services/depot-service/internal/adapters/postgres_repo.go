package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"depotgrid/services/depot-service/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresDepotRepo persists entitlements, chunk metadata, signed manifests, and Ed25519 keys.
type PostgresDepotRepo struct {
	pool *pgxpool.Pool
}

// NewPostgresDepotRepo wraps a PostgreSQL connection pool.
func NewPostgresDepotRepo(pool *pgxpool.Pool) *PostgresDepotRepo {
	return &PostgresDepotRepo{pool: pool}
}

// GrantEntitlementsIdempotent inserts licenses ignoring duplicate NATS deliveries.
func (r *PostgresDepotRepo) GrantEntitlementsIdempotent(ctx context.Context, accountID, orderID string, gameIDs []string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const q = `
INSERT INTO entitlements (account_id, game_id, source_order_id)
VALUES ($1, $2, $3)
ON CONFLICT (account_id, game_id) DO NOTHING`
	for _, gid := range gameIDs {
		if _, err := tx.Exec(ctx, q, accountID, gid, orderID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// HasEntitlement checks whether accountID owns gameID.
func (r *PostgresDepotRepo) HasEntitlement(ctx context.Context, accountID, gameID string) (bool, error) {
	const q = `SELECT EXISTS (SELECT 1 FROM entitlements WHERE account_id = $1 AND game_id = $2)`
	var ok bool
	err := r.pool.QueryRow(ctx, q, accountID, gameID).Scan(&ok)
	return ok, err
}

// ListEntitlements returns owned games enriched with the newest stable build summary.
func (r *PostgresDepotRepo) ListEntitlements(ctx context.Context, accountID string) ([]domain.Entitlement, error) {
	const q = `
SELECT e.account_id, e.game_id, e.source_order_id, e.granted_at,
       COALESCE(b.build_version, ''), COALESCE(b.signing_key_id, ''),
       COALESCE(b.total_bytes, 0), COALESCE(b.chunk_count, 0)
  FROM entitlements e
  LEFT JOIN LATERAL (
      SELECT build_version, signing_key_id, total_bytes, chunk_count
        FROM depot_builds db
       WHERE db.game_id = e.game_id AND db.channel = 'stable'
       ORDER BY db.published_at DESC
       LIMIT 1
  ) b ON TRUE
 WHERE e.account_id = $1
 ORDER BY e.granted_at DESC`
	rows, err := r.pool.Query(ctx, q, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Entitlement
	for rows.Next() {
		var ent domain.Entitlement
		var grantedAt time.Time
		if err := rows.Scan(
			&ent.AccountID, &ent.GameID, &ent.SourceOrderID, &grantedAt,
			&ent.LatestBuildVersion, &ent.LatestSigningKeyID, &ent.LatestTotalBytes, &ent.LatestChunkCount,
		); err != nil {
			return nil, err
		}
		ent.GrantedAtUnixMs = grantedAt.UnixMilli()
		out = append(out, ent)
	}
	return out, rows.Err()
}

// FindExistingChunks returns already-stored chunk records keyed by chunk_sha256.
func (r *PostgresDepotRepo) FindExistingChunks(ctx context.Context, hashes []string) (map[string]domain.ChunkRecord, error) {
	if len(hashes) == 0 {
		return map[string]domain.ChunkRecord{}, nil
	}
	const q = `
SELECT chunk_sha256, compressed_sha256, uncompressed_bytes, compressed_bytes, object_key
  FROM depot_chunks
 WHERE chunk_sha256 = ANY($1)`
	rows, err := r.pool.Query(ctx, q, hashes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	found := make(map[string]domain.ChunkRecord, len(hashes))
	for rows.Next() {
		var cr domain.ChunkRecord
		if err := rows.Scan(&cr.ChunkSHA256, &cr.CompressedSHA256, &cr.UncompressedBytes, &cr.CompressedBytes, &cr.ObjectKey); err != nil {
			return nil, err
		}
		found[cr.ChunkSHA256] = cr
	}
	return found, rows.Err()
}

// UpsertChunks registers chunk metadata rows idempotently.
func (r *PostgresDepotRepo) UpsertChunks(ctx context.Context, chunks []domain.ChunkRecord) error {
	if len(chunks) == 0 {
		return nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const q = `
INSERT INTO depot_chunks (chunk_sha256, compressed_sha256, uncompressed_bytes, compressed_bytes, object_key)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (chunk_sha256) DO NOTHING`
	for _, ch := range chunks {
		if _, err := tx.Exec(ctx, q, ch.ChunkSHA256, ch.CompressedSHA256, ch.UncompressedBytes, ch.CompressedBytes, ch.ObjectKey); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SaveBuild stores a verified immutable build manifest.
func (r *PostgresDepotRepo) SaveBuild(ctx context.Context, build domain.StoredBuild) (int64, error) {
	const q = `
INSERT INTO depot_builds (id, game_id, channel, build_version, signing_key_id, manifest_json, manifest_sha256, signature_hex, total_bytes, chunk_count)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (game_id, channel, build_version)
DO UPDATE SET signing_key_id = EXCLUDED.signing_key_id,
              manifest_json = EXCLUDED.manifest_json,
              manifest_sha256 = EXCLUDED.manifest_sha256,
              signature_hex = EXCLUDED.signature_hex,
              published_at = NOW()
RETURNING published_at`
	var publishedAt time.Time
	err := r.pool.QueryRow(ctx, q,
		build.ID, build.Manifest.GameID, build.Manifest.Channel, build.Manifest.BuildVersion,
		build.Manifest.SigningKeyID, build.ManifestCanonicalJSON, build.ManifestSHA256,
		build.SignatureHex, build.Manifest.TotalBytes, build.Manifest.ChunkCount,
	).Scan(&publishedAt)
	if err != nil {
		return 0, err
	}
	return publishedAt.UnixMilli(), nil
}

// GetLatestBuild loads the newest published build for (gameID, channel).
func (r *PostgresDepotRepo) GetLatestBuild(ctx context.Context, gameID, channel string) (domain.StoredBuild, error) {
	const q = `
SELECT id, manifest_json, manifest_sha256, signature_hex, published_at
  FROM depot_builds
 WHERE game_id = $1 AND channel = $2
 ORDER BY published_at DESC
 LIMIT 1`
	var sb domain.StoredBuild
	var pubAt time.Time
	if err := r.pool.QueryRow(ctx, q, gameID, channel).Scan(&sb.ID, &sb.ManifestCanonicalJSON, &sb.ManifestSHA256, &sb.SignatureHex, &pubAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.StoredBuild{}, domain.ErrBuildNotFound
		}
		return domain.StoredBuild{}, err
	}
	sb.PublishedAtUnixMs = pubAt.UnixMilli()
	if err := json.Unmarshal([]byte(sb.ManifestCanonicalJSON), &sb.Manifest); err != nil {
		return domain.StoredBuild{}, fmt.Errorf("decode stored manifest: %w", err)
	}
	return sb, nil
}

// ListSigningKeys returns all keys ordered by activation timestamp.
func (r *PostgresDepotRepo) ListSigningKeys(ctx context.Context) ([]domain.SigningKey, error) {
	const q = `
SELECT key_id, public_key_hex, status, activated_at, grace_until, retired_at
  FROM signing_keys
 ORDER BY activated_at ASC`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []domain.SigningKey
	for rows.Next() {
		var k domain.SigningKey
		var actAt time.Time
		var graceUntil, retiredAt *time.Time
		if err := rows.Scan(&k.KeyID, &k.PublicKeyHex, &k.Status, &actAt, &graceUntil, &retiredAt); err != nil {
			return nil, err
		}
		k.ActivatedAtUnixMs = actAt.UnixMilli()
		if graceUntil != nil {
			k.GraceUntilUnixMs = graceUntil.UnixMilli()
		}
		if retiredAt != nil {
			k.RetiredAtUnixMs = retiredAt.UnixMilli()
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// RotateSigningKey transitions active keys to grace, activates newKeyID (if non-empty), and retires retireKeyID (if non-empty).
func (r *PostgresDepotRepo) RotateSigningKey(ctx context.Context, newKeyID, newPubHex string, graceSeconds int32, retireKeyID string) ([]domain.SigningKey, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if newKeyID != "" && newPubHex != "" {
		if graceSeconds <= 0 {
			graceSeconds = 86400
		}
		graceTime := time.Now().UTC().Add(time.Duration(graceSeconds) * time.Second)
		const moveGraceSQL = `
UPDATE signing_keys
   SET status = 'grace',
       grace_until = $1
 WHERE status = 'active' AND key_id <> $2`
		if _, err := tx.Exec(ctx, moveGraceSQL, graceTime, newKeyID); err != nil {
			return nil, err
		}
		const insertNewSQL = `
INSERT INTO signing_keys (key_id, public_key_hex, status, activated_at)
VALUES ($1, $2, 'active', NOW())
ON CONFLICT (key_id)
DO UPDATE SET public_key_hex = EXCLUDED.public_key_hex, status = 'active', grace_until = NULL, retired_at = NULL`
		if _, err := tx.Exec(ctx, insertNewSQL, newKeyID, newPubHex); err != nil {
			return nil, err
		}
	}

	if retireKeyID != "" {
		const retireSQL = `
UPDATE signing_keys
   SET status = 'retired',
       retired_at = NOW()
 WHERE key_id = $1`
		if _, err := tx.Exec(ctx, retireSQL, retireKeyID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.ListSigningKeys(ctx)
}
