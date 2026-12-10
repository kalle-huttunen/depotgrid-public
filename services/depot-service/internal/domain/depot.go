package domain

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"depotgrid/pkg/chunker"
)

var (
	// ErrInvalidDepotInput indicates missing or malformed depot parameters.
	ErrInvalidDepotInput = errors.New("invalid depot input")
	// ErrNotEntitled indicates the account does not hold a license for the requested game.
	ErrNotEntitled = errors.New("account is not entitled to download this game")
	// ErrBuildNotFound indicates no build is published on the requested channel.
	ErrBuildNotFound = errors.New("published build not found for channel")
	// ErrMissingUploadedChunk indicates PublishBuild referenced a chunk absent from depot_chunks.
	ErrMissingUploadedChunk = errors.New("manifest references chunk absent from depot storage")
	// ErrUnauthorizedOperator indicates a mutating depot administrative call lacked valid operator credentials.
	ErrUnauthorizedOperator = errors.New("operator authorization code missing or invalid")
)

// Entitlement represents a granted player game license joined with latest build metadata.
type Entitlement struct {
	AccountID          string
	GameID             string
	SourceOrderID      string
	GrantedAtUnixMs    int64
	LatestBuildVersion string
	LatestSigningKeyID string
	LatestTotalBytes   int64
	LatestChunkCount   int32
}

// ChunkRecord tracks one content-addressed compressed chunk stored in object storage.
type ChunkRecord struct {
	ChunkSHA256       string
	CompressedSHA256  string
	UncompressedBytes int64
	CompressedBytes   int64
	ObjectKey         string
}

// SigningKey describes an Ed25519 manifest signing key in the depot keyring.
type SigningKey struct {
	KeyID             string
	PublicKeyHex      string
	Status            string
	ActivatedAtUnixMs int64
	GraceUntilUnixMs  int64
	RetiredAtUnixMs   int64
}

// StoredBuild holds a verified manifest and Ed25519 signature stored in depot_builds.
type StoredBuild struct {
	ID                    string
	Manifest              chunker.Manifest
	ManifestCanonicalJSON string
	ManifestSHA256        string
	SignatureHex          string
	PublishedAtUnixMs     int64
}

// ObjectKeyForChunk validates a 64-char hex SHA-256 and returns its sharded S3 object key.
func ObjectKeyForChunk(chunkSHA256 string) (string, error) {
	clean := strings.ToLower(strings.TrimSpace(chunkSHA256))
	if len(clean) != 64 {
		return "", fmt.Errorf("%w: invalid sha256 length", ErrInvalidDepotInput)
	}
	if _, err := hex.DecodeString(clean); err != nil {
		return "", fmt.Errorf("%w: non-hex sha256", ErrInvalidDepotInput)
	}
	return "chunks/" + clean[:2] + "/" + clean + ".zst", nil
}

// VerifyActivePublishSignature ensures new builds are signed strictly by a currently active key.
func VerifyActivePublishSignature(canonicalJSON, signatureHex string, keys []SigningKey, now time.Time) (chunker.Manifest, string, error) {
	var m chunker.Manifest
	if err := json.Unmarshal([]byte(canonicalJSON), &m); err != nil {
		return chunker.Manifest{}, "", fmt.Errorf("%w: decode manifest json: %w", ErrInvalidDepotInput, err)
	}
	if m.GameID == "" || m.BuildVersion == "" || m.SigningKeyID == "" {
		return chunker.Manifest{}, "", ErrInvalidDepotInput
	}
	if m.Channel == "" {
		m.Channel = "stable"
	}
	for _, f := range m.Files {
		if err := chunker.ValidateSafeRelativePath(f.RelativePath); err != nil {
			return chunker.Manifest{}, "", err
		}
	}

	var activeOnly []chunker.TrustedKey
	for _, k := range keys {
		if k.KeyID == m.SigningKeyID && k.Status == chunker.KeyStatusActive {
			activeOnly = append(activeOnly, chunker.TrustedKey{
				KeyID:            k.KeyID,
				PublicKeyHex:     k.PublicKeyHex,
				Status:           k.Status,
				GraceUntilUnixMs: k.GraceUntilUnixMs,
			})
		}
	}
	if len(activeOnly) == 0 {
		return chunker.Manifest{}, "", fmt.Errorf("%w: new builds require an active signing key (%s)", chunker.ErrUntrustedSigningKey, m.SigningKeyID)
	}
	if err := chunker.VerifyManifestWithKeyring(canonicalJSON, signatureHex, m.SigningKeyID, activeOnly, now); err != nil {
		return chunker.Manifest{}, "", err
	}
	_, shaHex, err := m.CanonicalJSON()
	if err != nil {
		return chunker.Manifest{}, "", err
	}
	return m, shaHex, nil
}
