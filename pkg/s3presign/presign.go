package s3presign

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const defaultRegion = "us-east-1"

// Presigner manages S3/MinIO bucket readiness on internalEndpoint while signing
// SigV4 PUT/GET URLs bound to publicEndpoint so external CLI clients avoid Host mismatch.
type Presigner struct {
	internalClient *minio.Client
	publicSigner   *minio.Client
	bucket         string
	ttl            time.Duration
}

// Config defines internal cluster and external client S3 endpoints.
type Config struct {
	InternalEndpoint string
	PublicURL        string
	AccessKey        string
	SecretKey        string
	Bucket           string
	UseSSLInternal   bool
	TTL              time.Duration
}

// New constructs dual internal and offline-signing MinIO clients.
func New(cfg Config) (*Presigner, error) {
	if cfg.Bucket == "" {
		cfg.Bucket = "depot-chunks"
	}
	if cfg.TTL <= 0 {
		cfg.TTL = 5 * time.Minute
	}
	internalCli, err := minio.New(cfg.InternalEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSLInternal,
		Region: defaultRegion,
	})
	if err != nil {
		return nil, fmt.Errorf("init internal minio client: %w", err)
	}

	pubHost := cfg.InternalEndpoint
	pubSecure := cfg.UseSSLInternal
	if cfg.PublicURL != "" {
		parsed, parseErr := url.Parse(cfg.PublicURL)
		if parseErr != nil {
			return nil, fmt.Errorf("parse public minio url %q: %w", cfg.PublicURL, parseErr)
		}
		if parsed.Host != "" {
			pubHost = parsed.Host
			pubSecure = strings.EqualFold(parsed.Scheme, "https")
		}
	}

	// Passing Region explicitly avoids network bucket-location probes during offline URL signing.
	pubCli, err := minio.New(pubHost, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: pubSecure,
		Region: defaultRegion,
	})
	if err != nil {
		return nil, fmt.Errorf("init public presign client: %w", err)
	}

	return &Presigner{
		internalClient: internalCli,
		publicSigner:   pubCli,
		bucket:         cfg.Bucket,
		ttl:            cfg.TTL,
	}, nil
}

// EnsureBucket creates the depot chunks bucket if it does not yet exist.
func (p *Presigner) EnsureBucket(ctx context.Context) error {
	exists, err := p.internalClient.BucketExists(ctx, p.bucket)
	if err != nil {
		return fmt.Errorf("check bucket %s: %w", p.bucket, err)
	}
	if exists {
		return nil
	}
	if err := p.internalClient.MakeBucket(ctx, p.bucket, minio.MakeBucketOptions{Region: defaultRegion}); err != nil {
		return fmt.Errorf("create bucket %s: %w", p.bucket, err)
	}
	return nil
}

// PresignPut mints a short-lived SigV4 PUT URL for objectKey on the public endpoint.
func (p *Presigner) PresignPut(ctx context.Context, objectKey string) (string, error) {
	u, err := p.publicSigner.PresignedPutObject(ctx, p.bucket, objectKey, p.ttl)
	if err != nil {
		return "", fmt.Errorf("presign put %s: %w", objectKey, err)
	}
	return u.String(), nil
}

// PresignGet mints a short-lived SigV4 GET URL for objectKey on the public endpoint.
func (p *Presigner) PresignGet(ctx context.Context, objectKey string) (string, error) {
	u, err := p.publicSigner.PresignedGetObject(ctx, p.bucket, objectKey, p.ttl, nil)
	if err != nil {
		return "", fmt.Errorf("presign get %s: %w", objectKey, err)
	}
	return u.String(), nil
}

// StatChunk verifies objectKey exists in object storage via HeadObject and returns its byte size.
func (p *Presigner) StatChunk(ctx context.Context, objectKey string) (int64, error) {
	info, err := p.internalClient.StatObject(ctx, p.bucket, objectKey, minio.StatObjectOptions{})
	if err != nil {
		return 0, fmt.Errorf("stat object %s: %w", objectKey, err)
	}
	return info.Size, nil
}
