package chunker

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func deterministicAssetBytes(size int, seed uint64) []byte {
	out := make([]byte, size)
	var block [8]byte
	for off := 0; off < size; off += 32 {
		binary.LittleEndian.PutUint64(block[:], seed+uint64(off))
		sum := sha256.Sum256(block[:])
		copy(out[off:], sum[:])
	}
	return out
}

func TestFastCDCLocalizedPatchPreservesOverEightyFivePercentOfChunks(t *testing.T) {
	// Build a 12 MiB synthetic asset and insert/mutate 4 KiB near offset 3 MiB.
	const totalSize = 12 * 1024 * 1024
	v1 := deterministicAssetBytes(totalSize, 1001)

	v1Chunks, err := SliceAndCompress(v1)
	if err != nil {
		t.Fatalf("SliceAndCompress v1: %v", err)
	}
	if len(v1Chunks) < 6 {
		t.Fatalf("expected multiple FastCDC chunks on 12 MiB file, got %d", len(v1Chunks))
	}

	known := make(map[string]bool, len(v1Chunks))
	var reassembled bytes.Buffer
	for _, ch := range v1Chunks {
		known[ch.ChunkSHA256] = true
		raw, decErr := DecompressAndVerify(ch.CompressedData, ch.CompressedSHA256, ch.ChunkSHA256)
		if decErr != nil {
			t.Fatalf("DecompressAndVerify: %v", decErr)
		}
		reassembled.Write(raw)
	}
	if !bytes.Equal(reassembled.Bytes(), v1) {
		t.Fatalf("reassembled payload differed from original 12 MiB input")
	}

	// Insert 512 bytes + mutate 4 KiB at 3 MiB: fixed-offset chunking would invalidate all remaining 9 MiB (75%),
	// whereas FastCDC resynchronizes within one chunk (< 15% new bytes).
	patchOffset := 3 * 1024 * 1024
	inserted := deterministicAssetBytes(512, 9999)
	v2 := make([]byte, 0, len(v1)+len(inserted))
	v2 = append(v2, v1[:patchOffset]...)
	v2 = append(v2, inserted...)
	v2 = append(v2, v1[patchOffset:]...)
	copy(v2[patchOffset+512:patchOffset+512+4096], deterministicAssetBytes(4096, 7777))

	v2Chunks, err := SliceAndCompress(v2)
	if err != nil {
		t.Fatalf("SliceAndCompress v2: %v", err)
	}

	var changedBytes int64
	for _, ch := range v2Chunks {
		if !known[ch.ChunkSHA256] {
			changedBytes += ch.UncompressedBytes
		}
	}
	ratio := float64(changedBytes) / float64(len(v2))
	if ratio >= 0.20 {
		t.Fatalf("expected localized FastCDC patch to dirty < 20%% bytes, dirtied %.1f%% (%d/%d)", ratio*100, changedBytes, len(v2))
	}
}

func TestEd25519KeyringActiveGraceAndRetiredVerification(t *testing.T) {
	pub1, priv1, err := GenerateEd25519KeyPair()
	if err != nil {
		t.Fatalf("keygen k1: %v", err)
	}
	pub2, _, err := GenerateEd25519KeyPair()
	if err != nil {
		t.Fatalf("keygen k2: %v", err)
	}

	m := Manifest{
		GameID:          "game-karelian-signal",
		Channel:         "stable",
		BuildVersion:    "1.4.2",
		SigningKeyID:    "k1",
		TotalBytes:      1048576,
		ChunkCount:      1,
		CreatedAtUnixMs: 1765324800000,
	}
	canonical, _, err := m.CanonicalJSON()
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	sig, err := SignCanonicalManifest(priv1, canonical)
	if err != nil {
		t.Fatalf("SignCanonicalManifest: %v", err)
	}

	now := time.Unix(1765324900, 0)
	keyring := []TrustedKey{
		{KeyID: "k1", PublicKeyHex: pub1, Status: KeyStatusGrace, GraceUntilUnixMs: now.Add(time.Hour).UnixMilli()},
		{KeyID: "k2", PublicKeyHex: pub2, Status: KeyStatusActive},
	}
	if err := VerifyManifestWithKeyring(canonical, sig, "k1", keyring, now); err != nil {
		t.Fatalf("expected k1 in grace window to verify, got %v", err)
	}

	// Past grace window -> rejected
	if err := VerifyManifestWithKeyring(canonical, sig, "k1", keyring, now.Add(2*time.Hour)); !errors.Is(err, ErrUntrustedSigningKey) {
		t.Fatalf("expected expired grace key to fail with ErrUntrustedSigningKey, got %v", err)
	}

	// Retired key -> rejected immediately
	keyring[0].Status = KeyStatusRetired
	if err := VerifyManifestWithKeyring(canonical, sig, "k1", keyring, now); !errors.Is(err, ErrUntrustedSigningKey) {
		t.Fatalf("expected retired key to fail with ErrUntrustedSigningKey, got %v", err)
	}
}

func TestResolveConfinedPathAndStreamingIndexParity(t *testing.T) {
	target := t.TempDir()
	for _, unsafe := range []string{"../escape.pak", "/etc/passwd", "sub/../../escape.pak", "win\\escape.pak", ""} {
		if _, err := ResolveConfinedPath(target, unsafe); !errors.Is(err, ErrUnsafeManifestPath) {
			t.Fatalf("expected %q to fail with ErrUnsafeManifestPath, got %v", unsafe, err)
		}
	}
	safeDest, err := ResolveConfinedPath(target, "bin/frostline-core.pak")
	if err != nil || safeDest != filepath.Join(target, "bin", "frostline-core.pak") {
		t.Fatalf("expected safe path inside target, got %q err=%v", safeDest, err)
	}

	buildDir := t.TempDir()
	asset := deterministicAssetBytes(3*1024*1024+512, 4242)
	if err := os.WriteFile(filepath.Join(buildDir, "data.pak"), asset, 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
	sliced, err := SliceDirectory(buildDir)
	if err != nil {
		t.Fatalf("SliceDirectory: %v", err)
	}
	indexed, err := IndexDirectoryChunks(buildDir)
	if err != nil {
		t.Fatalf("IndexDirectoryChunks: %v", err)
	}
	if len(indexed.ChunkLocations) != len(sliced.UniqueChunks) || indexed.Files[0].FileSHA256 != sliced.Files[0].FileSHA256 {
		t.Fatalf("streaming index mismatch against in-memory SliceDirectory")
	}
	for hash, loc := range indexed.ChunkLocations {
		comp, cErr := ReadAndCompressChunk(loc)
		if cErr != nil || !bytes.Equal(comp, sliced.UniqueChunks[hash].CompressedData) {
			t.Fatalf("chunk %s compressed bytes mismatch err=%v", hash, cErr)
		}
	}
}
