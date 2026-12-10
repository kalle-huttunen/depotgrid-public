-- 003_depot_manifests_keys.sql (expand phase: entitlements, Ed25519 keyring, content-addressed depot)

CREATE TABLE IF NOT EXISTS entitlements (
    account_id TEXT NOT NULL,
    game_id TEXT NOT NULL,
    source_order_id TEXT NOT NULL,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, game_id)
);

CREATE TABLE IF NOT EXISTS signing_keys (
    key_id TEXT PRIMARY KEY,
    public_key_hex TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'grace', 'retired')),
    activated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    grace_until TIMESTAMPTZ,
    retired_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS depot_chunks (
    chunk_sha256 TEXT PRIMARY KEY,
    compressed_sha256 TEXT NOT NULL,
    uncompressed_bytes BIGINT NOT NULL CHECK (uncompressed_bytes >= 0),
    compressed_bytes BIGINT NOT NULL CHECK (compressed_bytes >= 0),
    object_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS depot_builds (
    id TEXT PRIMARY KEY,
    game_id TEXT NOT NULL,
    channel TEXT NOT NULL,
    build_version TEXT NOT NULL,
    signing_key_id TEXT NOT NULL REFERENCES signing_keys(key_id),
    manifest_json TEXT NOT NULL,
    manifest_sha256 TEXT NOT NULL,
    signature_hex TEXT NOT NULL,
    total_bytes BIGINT NOT NULL CHECK (total_bytes >= 0),
    chunk_count INT NOT NULL CHECK (chunk_count >= 0),
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (game_id, channel, build_version)
);
