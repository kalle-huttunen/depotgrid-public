package app

import (
	"context"
	"strings"
	"time"

	"depotgrid/pkg/chunker"
	"depotgrid/pkg/idempotency"
	"depotgrid/services/depot-service/internal/domain"
)

// Repository defines database operations for entitlements, chunks, builds, and signing keys.
type Repository interface {
	HasEntitlement(ctx context.Context, accountID, gameID string) (bool, error)
	ListEntitlements(ctx context.Context, accountID string) ([]domain.Entitlement, error)
	FindExistingChunks(ctx context.Context, hashes []string) (map[string]domain.ChunkRecord, error)
	UpsertChunks(ctx context.Context, chunks []domain.ChunkRecord) error
	SaveBuild(ctx context.Context, build domain.StoredBuild) (int64, error)
	GetLatestBuild(ctx context.Context, gameID, channel string) (domain.StoredBuild, error)
	ListSigningKeys(ctx context.Context) ([]domain.SigningKey, error)
	RotateSigningKey(ctx context.Context, newKeyID, newPubHex string, graceSeconds int32, retireKeyID string) ([]domain.SigningKey, error)
}

// URLPresigner mints short-lived S3/MinIO PUT and GET URLs and verifies object presence.
type URLPresigner interface {
	PresignPut(ctx context.Context, objectKey string) (string, error)
	PresignGet(ctx context.Context, objectKey string) (string, error)
	StatChunk(ctx context.Context, objectKey string) (int64, error)
}

// DedupMetrics records bandwidth savings from FastCDC content-addressed deduplication.
type DedupMetrics interface {
	AddDedupSavedBytes(channel string, bytesSaved int64)
}

// UploadTarget describes one missing chunk requiring direct client PUT upload.
type UploadTarget struct {
	ChunkSHA256      string
	CompressedSHA256 string
	ObjectKey        string
	PutURL           string
}

// DownloadTarget describes one chunk and its pre-signed GET URL.
type DownloadTarget struct {
	ChunkSHA256       string
	CompressedSHA256  string
	UncompressedBytes int64
	CompressedBytes   int64
	GetURL            string
}

// DownloadPlan bundles a signed manifest, trusted keyring, and direct chunk URLs.
type DownloadPlan struct {
	Build       domain.StoredBuild
	TrustedKeys []domain.SigningKey
	Downloads   []DownloadTarget
}

// Service coordinates depot chunk deduplication, build signing verification, and download authorization.
type Service struct {
	repo      Repository
	presigner URLPresigner
	metrics   DedupMetrics
}

// NewService creates a depot application service.
func NewService(repo Repository, presigner URLPresigner, metrics DedupMetrics) *Service {
	return &Service{repo: repo, presigner: presigner, metrics: metrics}
}

func (s *Service) ListEntitlements(ctx context.Context, accountID string) ([]domain.Entitlement, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, domain.ErrInvalidDepotInput
	}
	return s.repo.ListEntitlements(ctx, accountID)
}

// PrepareUpload checks which chunks already exist and mints pre-signed PUT URLs only for missing chunks.
func (s *Service) PrepareUpload(ctx context.Context, gameID string, incoming []domain.ChunkRecord) ([]UploadTarget, int32, int64, error) {
	if strings.TrimSpace(gameID) == "" || len(incoming) == 0 {
		return nil, 0, 0, domain.ErrInvalidDepotInput
	}

	hashes := make([]string, 0, len(incoming))
	normalized := make([]domain.ChunkRecord, 0, len(incoming))
	for _, ch := range incoming {
		objKey, err := domain.ObjectKeyForChunk(ch.ChunkSHA256)
		if err != nil {
			return nil, 0, 0, err
		}
		ch.ChunkSHA256 = strings.ToLower(strings.TrimSpace(ch.ChunkSHA256))
		ch.CompressedSHA256 = strings.ToLower(strings.TrimSpace(ch.CompressedSHA256))
		ch.ObjectKey = objKey
		hashes = append(hashes, ch.ChunkSHA256)
		normalized = append(normalized, ch)
	}

	existing, err := s.repo.FindExistingChunks(ctx, hashes)
	if err != nil {
		return nil, 0, 0, err
	}

	var targets []UploadTarget
	var dedupCount int32
	var dedupBytes int64
	seen := make(map[string]bool, len(normalized))

	for _, ch := range normalized {
		if seen[ch.ChunkSHA256] {
			continue
		}
		seen[ch.ChunkSHA256] = true
		if _, ok := existing[ch.ChunkSHA256]; ok {
			dedupCount++
			dedupBytes += ch.UncompressedBytes
			continue
		}
		putURL, pErr := s.presigner.PresignPut(ctx, ch.ObjectKey)
		if pErr != nil {
			return nil, 0, 0, pErr
		}
		targets = append(targets, UploadTarget{
			ChunkSHA256:      ch.ChunkSHA256,
			CompressedSHA256: ch.CompressedSHA256,
			ObjectKey:        ch.ObjectKey,
			PutURL:           putURL,
		})
	}

	if s.metrics != nil && dedupBytes > 0 {
		s.metrics.AddDedupSavedBytes("stable", dedupBytes)
	}
	return targets, dedupCount, dedupBytes, nil
}

// PublishBuild verifies the active Ed25519 signature and confirms every referenced chunk object exists in S3 before registering chunks and advancing the channel build.
func (s *Service) PublishBuild(ctx context.Context, canonicalJSON, signatureHex string) (string, string, int64, error) {
	keys, err := s.repo.ListSigningKeys(ctx)
	if err != nil {
		return "", "", 0, err
	}
	manifest, manifestSHA, err := domain.VerifyActivePublishSignature(canonicalJSON, signatureHex, keys, time.Now().UTC())
	if err != nil {
		return "", "", 0, err
	}

	var referenced []string
	manifestChunks := make(map[string]domain.ChunkRecord)
	for _, f := range manifest.Files {
		for _, ch := range f.Chunks {
			objKey, kErr := domain.ObjectKeyForChunk(ch.ChunkSHA256)
			if kErr != nil {
				return "", "", 0, kErr
			}
			h := strings.ToLower(strings.TrimSpace(ch.ChunkSHA256))
			if _, ok := manifestChunks[h]; !ok {
				referenced = append(referenced, h)
				manifestChunks[h] = domain.ChunkRecord{
					ChunkSHA256:       h,
					CompressedSHA256:  strings.ToLower(strings.TrimSpace(ch.CompressedSHA256)),
					UncompressedBytes: ch.UncompressedBytes,
					CompressedBytes:   ch.CompressedBytes,
					ObjectKey:         objKey,
				}
			}
		}
	}

	existing, err := s.repo.FindExistingChunks(ctx, referenced)
	if err != nil {
		return "", "", 0, err
	}

	var toRegister []domain.ChunkRecord
	for _, h := range referenced {
		rec := manifestChunks[h]
		gotSize, statErr := s.presigner.StatChunk(ctx, rec.ObjectKey)
		if statErr != nil || (rec.CompressedBytes > 0 && gotSize != rec.CompressedBytes) {
			return "", "", 0, domain.ErrMissingUploadedChunk
		}
		if _, already := existing[h]; !already {
			toRegister = append(toRegister, rec)
		}
	}
	if len(toRegister) > 0 {
		if err := s.repo.UpsertChunks(ctx, toRegister); err != nil {
			return "", "", 0, err
		}
	}

	uid, err := idempotency.NewUUID()
	if err != nil {
		return "", "", 0, err
	}
	buildID := "build-" + strings.ReplaceAll(uid[:12], "-", "")
	pubAt, err := s.repo.SaveBuild(ctx, domain.StoredBuild{
		ID:                    buildID,
		Manifest:              manifest,
		ManifestCanonicalJSON: canonicalJSON,
		ManifestSHA256:        manifestSHA,
		SignatureHex:          signatureHex,
	})
	if err != nil {
		return "", "", 0, err
	}
	return buildID, manifestSHA, pubAt, nil
}

// GetDownloadPlan checks player entitlement, verifies build signature against active+grace keys, and presigns chunk GET URLs.
func (s *Service) GetDownloadPlan(ctx context.Context, accountID, gameID, channel string) (DownloadPlan, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(gameID) == "" {
		return DownloadPlan{}, domain.ErrInvalidDepotInput
	}
	if channel == "" {
		channel = "stable"
	}
	owned, err := s.repo.HasEntitlement(ctx, accountID, gameID)
	if err != nil {
		return DownloadPlan{}, err
	}
	if !owned {
		return DownloadPlan{}, domain.ErrNotEntitled
	}

	build, err := s.repo.GetLatestBuild(ctx, gameID, channel)
	if err != nil {
		return DownloadPlan{}, err
	}
	keys, err := s.repo.ListSigningKeys(ctx)
	if err != nil {
		return DownloadPlan{}, err
	}

	trusted := make([]chunker.TrustedKey, 0, len(keys))
	for _, k := range keys {
		trusted = append(trusted, chunker.TrustedKey{
			KeyID:            k.KeyID,
			PublicKeyHex:     k.PublicKeyHex,
			Status:           k.Status,
			GraceUntilUnixMs: k.GraceUntilUnixMs,
		})
	}
	if err := chunker.VerifyManifestWithKeyring(build.ManifestCanonicalJSON, build.SignatureHex, build.Manifest.SigningKeyID, trusted, time.Now().UTC()); err != nil {
		return DownloadPlan{}, err
	}

	var hashes []string
	seen := make(map[string]bool)
	for _, f := range build.Manifest.Files {
		for _, ch := range f.Chunks {
			if !seen[ch.ChunkSHA256] {
				seen[ch.ChunkSHA256] = true
				hashes = append(hashes, ch.ChunkSHA256)
			}
		}
	}
	records, err := s.repo.FindExistingChunks(ctx, hashes)
	if err != nil {
		return DownloadPlan{}, err
	}

	downloads := make([]DownloadTarget, 0, len(hashes))
	for _, h := range hashes {
		rec, ok := records[h]
		if !ok {
			return DownloadPlan{}, domain.ErrMissingUploadedChunk
		}
		getURL, pErr := s.presigner.PresignGet(ctx, rec.ObjectKey)
		if pErr != nil {
			return DownloadPlan{}, pErr
		}
		downloads = append(downloads, DownloadTarget{
			ChunkSHA256:       rec.ChunkSHA256,
			CompressedSHA256:  rec.CompressedSHA256,
			UncompressedBytes: rec.UncompressedBytes,
			CompressedBytes:   rec.CompressedBytes,
			GetURL:            getURL,
		})
	}

	return DownloadPlan{
		Build:       build,
		TrustedKeys: keys,
		Downloads:   downloads,
	}, nil
}

func (s *Service) ListSigningKeys(ctx context.Context) ([]domain.SigningKey, error) {
	return s.repo.ListSigningKeys(ctx)
}

func (s *Service) RotateSigningKey(ctx context.Context, newKeyID, newPubHex string, graceSeconds int32, retireKeyID string) ([]domain.SigningKey, error) {
	if newKeyID == "" && retireKeyID == "" {
		return nil, domain.ErrInvalidDepotInput
	}
	return s.repo.RotateSigningKey(ctx, newKeyID, newPubHex, graceSeconds, retireKeyID)
}
