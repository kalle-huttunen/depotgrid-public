package domain

import (
	"errors"
	"testing"
	"time"

	"depotgrid/pkg/chunker"
)

func TestObjectKeyForChunkAndActivePublishRequirement(t *testing.T) {
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	key, err := ObjectKeyForChunk(hash)
	if err != nil || key != "chunks/01/"+hash+".zst" {
		t.Fatalf("unexpected object key %q err=%v", key, err)
	}

	pub, priv, err := chunker.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	m := chunker.Manifest{
		GameID:       "game-karelian-signal",
		Channel:      "stable",
		BuildVersion: "1.5.0",
		SigningKeyID: "k1",
	}
	canonical, _, _ := m.CanonicalJSON()
	sig, _ := chunker.SignCanonicalManifest(priv, canonical)

	// Grace key is allowed for player downloads, never for publishing brand-new builds.
	graceKeys := []SigningKey{{KeyID: "k1", PublicKeyHex: pub, Status: chunker.KeyStatusGrace}}
	if _, _, err := VerifyActivePublishSignature(canonical, sig, graceKeys, time.Now()); !errors.Is(err, chunker.ErrUntrustedSigningKey) {
		t.Fatalf("expected grace key to be rejected for new PublishBuild, got %v", err)
	}

	activeKeys := []SigningKey{{KeyID: "k1", PublicKeyHex: pub, Status: chunker.KeyStatusActive}}
	if _, _, err := VerifyActivePublishSignature(canonical, sig, activeKeys, time.Now()); err != nil {
		t.Fatalf("expected active key to succeed for PublishBuild, got %v", err)
	}

	bad := chunker.Manifest{
		GameID:       "game-karelian-signal",
		Channel:      "stable",
		BuildVersion: "1.5.1",
		SigningKeyID: "k1",
		Files:        []chunker.FileManifest{{RelativePath: "../outside.pak"}},
	}
	badJSON, _, _ := bad.CanonicalJSON()
	badSig, _ := chunker.SignCanonicalManifest(priv, badJSON)
	if _, _, err := VerifyActivePublishSignature(badJSON, badSig, activeKeys, time.Now()); !errors.Is(err, chunker.ErrUnsafeManifestPath) {
		t.Fatalf("expected path-traversal manifest to fail with ErrUnsafeManifestPath, got %v", err)
	}
}
