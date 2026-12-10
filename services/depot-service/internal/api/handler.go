package api

import (
	"context"
	"errors"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/chunker"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/depot-service/internal/app"
	"depotgrid/services/depot-service/internal/domain"

	"connectrpc.com/connect"
)

const depotTimeout = 5 * time.Second

// Handler exposes DepotService over Connect-RPC.
type Handler struct {
	depotgridv1connect.UnimplementedDepotServiceHandler
	svc          *app.Service
	operatorCode string
}

// NewHandler creates a Connect-RPC handler for DepotService.
func NewHandler(svc *app.Service, operatorCode string) *Handler {
	return &Handler{svc: svc, operatorCode: operatorCode}
}

func (h *Handler) requireOperator(headers interface{ Get(string) string }) error {
	if !telemetry.VerifyOperatorCode(headers.Get(telemetry.HeaderOperatorCode), h.operatorCode) {
		return connect.NewError(connect.CodePermissionDenied, domain.ErrUnauthorizedOperator)
	}
	return nil
}

func (h *Handler) ListEntitlements(ctx context.Context, req *connect.Request[depotgridv1.ListEntitlementsRequest]) (*connect.Response[depotgridv1.ListEntitlementsResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, depotTimeout)
	defer cancel()

	ents, err := h.svc.ListEntitlements(cCtx, req.Msg.GetAccountId())
	if err != nil {
		return nil, mapDepotError(err)
	}
	out := make([]*depotgridv1.Entitlement, 0, len(ents))
	for _, e := range ents {
		out = append(out, &depotgridv1.Entitlement{
			AccountId:          e.AccountID,
			GameId:             e.GameID,
			SourceOrderId:      e.SourceOrderID,
			GrantedAtUnixMs:    e.GrantedAtUnixMs,
			LatestBuildVersion: e.LatestBuildVersion,
			LatestSigningKeyId: e.LatestSigningKeyID,
			LatestTotalBytes:   e.LatestTotalBytes,
			LatestChunkCount:   e.LatestChunkCount,
		})
	}
	return connect.NewResponse(&depotgridv1.ListEntitlementsResponse{Entitlements: out}), nil
}

func (h *Handler) PrepareUpload(ctx context.Context, req *connect.Request[depotgridv1.PrepareUploadRequest]) (*connect.Response[depotgridv1.PrepareUploadResponse], error) {
	if err := h.requireOperator(req.Header()); err != nil {
		return nil, err
	}
	cCtx, cancel := context.WithTimeout(ctx, depotTimeout)
	defer cancel()

	in := make([]domain.ChunkRecord, 0, len(req.Msg.GetChunks()))
	for _, ch := range req.Msg.GetChunks() {
		in = append(in, domain.ChunkRecord{
			ChunkSHA256:       ch.GetChunkSha256(),
			CompressedSHA256:  ch.GetCompressedSha256(),
			UncompressedBytes: ch.GetUncompressedBytes(),
			CompressedBytes:   ch.GetCompressedBytes(),
		})
	}
	targets, dedupChunks, dedupBytes, err := h.svc.PrepareUpload(cCtx, req.Msg.GetGameId(), in)
	if err != nil {
		return nil, mapDepotError(err)
	}
	uploads := make([]*depotgridv1.PresignedChunkUpload, 0, len(targets))
	for _, t := range targets {
		uploads = append(uploads, &depotgridv1.PresignedChunkUpload{
			ChunkSha256:      t.ChunkSHA256,
			CompressedSha256: t.CompressedSHA256,
			PutUrl:           t.PutURL,
			ObjectKey:        t.ObjectKey,
		})
	}
	return connect.NewResponse(&depotgridv1.PrepareUploadResponse{
		RequiredUploads:    uploads,
		DeduplicatedChunks: dedupChunks,
		DeduplicatedBytes:  dedupBytes,
	}), nil
}

func (h *Handler) PublishBuild(ctx context.Context, req *connect.Request[depotgridv1.PublishBuildRequest]) (*connect.Response[depotgridv1.PublishBuildResponse], error) {
	if err := h.requireOperator(req.Header()); err != nil {
		return nil, err
	}
	cCtx, cancel := context.WithTimeout(ctx, depotTimeout)
	defer cancel()

	buildID, manifestSHA, pubAt, err := h.svc.PublishBuild(cCtx, req.Msg.GetManifestCanonicalJson(), req.Msg.GetSignatureHex())
	if err != nil {
		return nil, mapDepotError(err)
	}
	return connect.NewResponse(&depotgridv1.PublishBuildResponse{
		BuildId:           buildID,
		ManifestSha256:    manifestSHA,
		PublishedAtUnixMs: pubAt,
	}), nil
}

func (h *Handler) GetDownloadPlan(ctx context.Context, req *connect.Request[depotgridv1.GetDownloadPlanRequest]) (*connect.Response[depotgridv1.GetDownloadPlanResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, depotTimeout)
	defer cancel()

	plan, err := h.svc.GetDownloadPlan(cCtx, req.Msg.GetAccountId(), req.Msg.GetGameId(), req.Msg.GetChannel())
	if err != nil {
		return nil, mapDepotError(err)
	}

	downloads := make([]*depotgridv1.PresignedChunkDownload, 0, len(plan.Downloads))
	for _, d := range plan.Downloads {
		downloads = append(downloads, &depotgridv1.PresignedChunkDownload{
			ChunkSha256:       d.ChunkSHA256,
			CompressedSha256:  d.CompressedSHA256,
			UncompressedBytes: d.UncompressedBytes,
			CompressedBytes:   d.CompressedBytes,
			GetUrl:            d.GetURL,
		})
	}

	return connect.NewResponse(&depotgridv1.GetDownloadPlanResponse{
		Manifest:              toProtoManifest(plan.Build.Manifest),
		ManifestCanonicalJson: plan.Build.ManifestCanonicalJSON,
		SignatureHex:          plan.Build.SignatureHex,
		TrustedKeys:           toProtoKeys(plan.TrustedKeys),
		ChunkDownloads:        downloads,
	}), nil
}

func (h *Handler) ListSigningKeys(ctx context.Context, _ *connect.Request[depotgridv1.ListSigningKeysRequest]) (*connect.Response[depotgridv1.ListSigningKeysResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, depotTimeout)
	defer cancel()

	keys, err := h.svc.ListSigningKeys(cCtx)
	if err != nil {
		return nil, mapDepotError(err)
	}
	return connect.NewResponse(&depotgridv1.ListSigningKeysResponse{Keys: toProtoKeys(keys)}), nil
}

func (h *Handler) RotateSigningKey(ctx context.Context, req *connect.Request[depotgridv1.RotateSigningKeyRequest]) (*connect.Response[depotgridv1.RotateSigningKeyResponse], error) {
	if err := h.requireOperator(req.Header()); err != nil {
		return nil, err
	}
	cCtx, cancel := context.WithTimeout(ctx, depotTimeout)
	defer cancel()

	keys, err := h.svc.RotateSigningKey(cCtx, req.Msg.GetNewKeyId(), req.Msg.GetNewPublicKeyHex(), req.Msg.GetGraceSeconds(), req.Msg.GetRetireKeyId())
	if err != nil {
		return nil, mapDepotError(err)
	}
	return connect.NewResponse(&depotgridv1.RotateSigningKeyResponse{Keys: toProtoKeys(keys)}), nil
}

func toProtoKeys(keys []domain.SigningKey) []*depotgridv1.SigningKeyInfo {
	out := make([]*depotgridv1.SigningKeyInfo, 0, len(keys))
	for _, k := range keys {
		out = append(out, &depotgridv1.SigningKeyInfo{
			KeyId:             k.KeyID,
			PublicKeyHex:      k.PublicKeyHex,
			Status:            k.Status,
			ActivatedAtUnixMs: k.ActivatedAtUnixMs,
			GraceUntilUnixMs:  k.GraceUntilUnixMs,
			RetiredAtUnixMs:   k.RetiredAtUnixMs,
		})
	}
	return out
}

func toProtoManifest(m chunker.Manifest) *depotgridv1.BuildManifest {
	files := make([]*depotgridv1.ManifestFileEntry, 0, len(m.Files))
	for _, f := range m.Files {
		chunks := make([]*depotgridv1.ManifestFileChunk, 0, len(f.Chunks))
		for _, ch := range f.Chunks {
			chunks = append(chunks, &depotgridv1.ManifestFileChunk{
				ChunkSha256:       ch.ChunkSHA256,
				CompressedSha256:  ch.CompressedSHA256,
				OffsetBytes:       ch.OffsetBytes,
				UncompressedBytes: ch.UncompressedBytes,
				CompressedBytes:   ch.CompressedBytes,
			})
		}
		files = append(files, &depotgridv1.ManifestFileEntry{
			RelativePath: f.RelativePath,
			SizeBytes:    f.SizeBytes,
			FileSha256:   f.FileSHA256,
			Mode:         f.Mode,
			Chunks:       chunks,
		})
	}
	return &depotgridv1.BuildManifest{
		GameId:          m.GameID,
		Channel:         m.Channel,
		BuildVersion:    m.BuildVersion,
		SigningKeyId:    m.SigningKeyID,
		TotalBytes:      m.TotalBytes,
		ChunkCount:      int32(m.ChunkCount),
		CreatedAtUnixMs: m.CreatedAtUnixMs,
		Files:           files,
	}
}

func mapDepotError(err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidDepotInput), errors.Is(err, chunker.ErrUnsafeManifestPath):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, domain.ErrNotEntitled), errors.Is(err, domain.ErrUnauthorizedOperator):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, domain.ErrBuildNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, domain.ErrMissingUploadedChunk):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, chunker.ErrUntrustedSigningKey), errors.Is(err, chunker.ErrInvalidSignature):
		return connect.NewError(connect.CodePermissionDenied, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
