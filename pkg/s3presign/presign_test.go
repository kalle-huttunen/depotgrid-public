package s3presign

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestOfflinePresignSignsPublicHostWithoutNetworkCall(t *testing.T) {
	p, err := New(Config{
		InternalEndpoint: "minio.depotgrid.svc:9000",
		PublicURL:        "http://127.0.0.1:8510",
		AccessKey:        "depotgrid_local",
		SecretKey:        "local_compose_only",
		Bucket:           "depot-chunks",
		TTL:              2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	putURL, err := p.PresignPut(context.Background(), "chunks/ab/abcdef1234.zst")
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if !strings.HasPrefix(putURL, "http://127.0.0.1:8510/depot-chunks/chunks/ab/abcdef1234.zst?") {
		t.Fatalf("expected public host prefix in presigned PUT URL, got %s", putURL)
	}

	getURL, err := p.PresignGet(context.Background(), "chunks/ab/abcdef1234.zst")
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	if !strings.Contains(getURL, "X-Amz-Signature=") {
		t.Fatalf("expected SigV4 query signature in GET URL, got %s", getURL)
	}
}
