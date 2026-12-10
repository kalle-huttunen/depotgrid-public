package chunker

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	KeyStatusActive  = "active"
	KeyStatusGrace   = "grace"
	KeyStatusRetired = "retired"
)

var (
	// ErrUntrustedSigningKey indicates the manifest key is unknown, retired, or past grace expiry.
	ErrUntrustedSigningKey = errors.New("manifest signing key is untrusted, retired, or expired")
	// ErrInvalidSignature indicates the Ed25519 signature failed verification.
	ErrInvalidSignature = errors.New("manifest ed25519 signature verification failed")
	// ErrUnsafeManifestPath indicates a manifest file entry attempted directory traversal or rooted paths.
	ErrUnsafeManifestPath = errors.New("manifest relative_path escapes target directory")
)

// ValidateSafeRelativePath ensures rel is a normalized forward-slash relative path within a build root.
func ValidateSafeRelativePath(rel string) error {
	if rel == "" || strings.ContainsRune(rel, '\x00') || strings.Contains(rel, "\\") {
		return fmt.Errorf("%w: %q", ErrUnsafeManifestPath, rel)
	}
	if strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: rooted path %q", ErrUnsafeManifestPath, rel)
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%w: invalid segment in %q", ErrUnsafeManifestPath, rel)
		}
	}
	if cleaned := path.Clean(rel); cleaned != rel || cleaned == "." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("%w: non-canonical path %q", ErrUnsafeManifestPath, rel)
	}
	return nil
}

// ResolveConfinedPath validates rel and verifies the joined OS path remains strictly inside targetDir.
func ResolveConfinedPath(targetDir, rel string) (string, error) {
	if err := ValidateSafeRelativePath(rel); err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(targetDir)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(absRoot, filepath.FromSlash(rel))
	relCheck, err := filepath.Rel(absRoot, dest)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q escapes %q", ErrUnsafeManifestPath, rel, absRoot)
	}
	return dest, nil
}

// ChunkRef references one content-addressed chunk inside a file manifest.
type ChunkRef struct {
	ChunkSHA256       string `json:"chunk_sha256"`
	CompressedSHA256  string `json:"compressed_sha256"`
	OffsetBytes       int64  `json:"offset_bytes"`
	UncompressedBytes int64  `json:"uncompressed_bytes"`
	CompressedBytes   int64  `json:"compressed_bytes"`
}

// FileManifest describes one file and its ordered FastCDC chunk list.
type FileManifest struct {
	RelativePath string     `json:"relative_path"`
	SizeBytes    int64      `json:"size_bytes"`
	FileSHA256   string     `json:"file_sha256"`
	Mode         uint32     `json:"mode"`
	Chunks       []ChunkRef `json:"chunks"`
}

// Manifest is the signed immutable release descriptor for one game build.
type Manifest struct {
	GameID          string         `json:"game_id"`
	Channel         string         `json:"channel"`
	BuildVersion    string         `json:"build_version"`
	SigningKeyID    string         `json:"signing_key_id"`
	TotalBytes      int64          `json:"total_bytes"`
	ChunkCount      int            `json:"chunk_count"`
	CreatedAtUnixMs int64          `json:"created_at_unix_ms"`
	Files           []FileManifest `json:"files"`
}

// TrustedKey describes an Ed25519 public key and its lifecycle status in the depot keyring.
type TrustedKey struct {
	KeyID            string
	PublicKeyHex     string
	Status           string
	GraceUntilUnixMs int64
}

// CanonicalJSON marshals Manifest deterministically (Go encoding/json preserves struct field order).
func (m Manifest) CanonicalJSON() (string, string, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return "", "", err
	}
	return string(b), sha256Hex(b), nil
}

// GenerateEd25519KeyPair returns hex-encoded public and private Ed25519 keys generated at runtime.
func GenerateEd25519KeyPair() (pubHex, privHex string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return hex.EncodeToString(pub), hex.EncodeToString(priv), nil
}

// SignCanonicalManifest signs canonicalJSON using a hex-encoded Ed25519 private key.
func SignCanonicalManifest(privKeyHex, canonicalJSON string) (string, error) {
	privBytes, err := hex.DecodeString(privKeyHex)
	if err != nil {
		return "", fmt.Errorf("decode private key hex: %w", err)
	}
	if len(privBytes) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("invalid ed25519 private key length %d", len(privBytes))
	}
	sig := ed25519.Sign(ed25519.PrivateKey(privBytes), []byte(canonicalJSON))
	return hex.EncodeToString(sig), nil
}

// VerifyManifestWithKeyring checks signingKeyID against active/grace keys and validates sigHex.
func VerifyManifestWithKeyring(canonicalJSON, sigHex, signingKeyID string, keyring []TrustedKey, now time.Time) error {
	var matched *TrustedKey
	for i := range keyring {
		if keyring[i].KeyID == signingKeyID {
			matched = &keyring[i]
			break
		}
	}
	if matched == nil {
		return fmt.Errorf("%w: key %s not found", ErrUntrustedSigningKey, signingKeyID)
	}
	switch matched.Status {
	case KeyStatusActive:
	case KeyStatusGrace:
		if matched.GraceUntilUnixMs > 0 && now.UnixMilli() > matched.GraceUntilUnixMs {
			return fmt.Errorf("%w: grace window expired for key %s", ErrUntrustedSigningKey, signingKeyID)
		}
	default:
		return fmt.Errorf("%w: key %s has status %s", ErrUntrustedSigningKey, signingKeyID, matched.Status)
	}

	pubBytes, err := hex.DecodeString(matched.PublicKeyHex)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: malformed public key for %s", ErrUntrustedSigningKey, signingKeyID)
	}
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), []byte(canonicalJSON), sigBytes) {
		return ErrInvalidSignature
	}
	return nil
}
