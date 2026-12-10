package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"depotgrid/pkg/featureflags"
	"depotgrid/pkg/idempotency"
	"depotgrid/pkg/singlecache"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/web-bff/internal/app"

	"connectrpc.com/connect"
)

// Router serves REST JSON endpoints, the SSE telemetry feed, and built React SPA assets.
type Router struct {
	svc          *app.Service
	hub          *app.SSEHub
	flags        *featureflags.Client
	webDistDir   string
	operatorCode string
}

// NewRouter constructs the web-bff HTTP route handler.
func NewRouter(svc *app.Service, hub *app.SSEHub, flags *featureflags.Client, webDistDir, operatorCode string) *Router {
	return &Router{svc: svc, hub: hub, flags: flags, webDistDir: webDistDir, operatorCode: operatorCode}
}

// Register mounts all /api/v1/* endpoints and the SPA fallback onto mux.
func (rt *Router) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/games", rt.handleListGames)
	mux.HandleFunc("GET /api/v1/games/{slug}", rt.handleGetGame)
	mux.HandleFunc("POST /api/v1/checkout", rt.handleCheckout)
	mux.HandleFunc("GET /api/v1/wallet", rt.handleGetWallet)
	mux.HandleFunc("POST /api/v1/wallet/credit", rt.handleCreditWallet)
	mux.HandleFunc("GET /api/v1/library", rt.handleLibrary)
	mux.HandleFunc("GET /api/v1/telemetry", rt.handleTelemetrySnapshot)
	mux.HandleFunc("GET /api/v1/telemetry/stream", rt.handleTelemetryStream)
	mux.HandleFunc("POST /api/v1/operator/flags", rt.handleSetOperatorFlag)
	mux.HandleFunc("/", rt.handleSPA)
}

func (rt *Router) handleListGames(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	onSale := strings.EqualFold(q.Get("on_sale"), "true") || q.Get("on_sale") == "1"
	previewGroup := r.Header.Get(telemetry.HeaderPreviewGroup)

	view, err := rt.svc.BrowseCatalog(r.Context(), q.Get("region"), q.Get("q"), q.Get("genre"), onSale, previewGroup)
	if err != nil {
		writeConnectError(w, err)
		return
	}
	setBFFHeaders(w, view.CacheOutcome, view.ShedWidgets)
	writeJSON(w, http.StatusOK, view)
}

func (rt *Router) handleGetGame(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	region := r.URL.Query().Get("region")
	previewGroup := r.Header.Get(telemetry.HeaderPreviewGroup)

	view, err := rt.svc.GetGameDetail(r.Context(), slug, region, previewGroup)
	if err != nil {
		writeConnectError(w, err)
		return
	}
	setBFFHeaders(w, view.CacheOutcome, view.ShedWidgets)
	writeJSON(w, http.StatusOK, view)
}

type checkoutHTTPRequest struct {
	AccountID      string `json:"account_id"`
	IdempotencyKey string `json:"idempotency_key"`
	RegionCode     string `json:"region_code"`
	PaymentMethod  string `json:"payment_method"`
	Items          []struct {
		GameID string `json:"game_id"`
	} `json:"items"`
}

func (rt *Router) handleCheckout(w http.ResponseWriter, r *http.Request) {
	var body checkoutHTTPRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid checkout json"})
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(body.IdempotencyKey)
	}
	if idemKey == "" {
		uid, _ := idempotency.NewUUID()
		idemKey = uid
	}
	if body.AccountID == "" {
		body.AccountID = "acct-player-01"
	}
	if body.PaymentMethod == "" {
		body.PaymentMethod = "wallet"
	}

	gameIDs := make([]string, 0, len(body.Items))
	for _, it := range body.Items {
		if it.GameID != "" {
			gameIDs = append(gameIDs, it.GameID)
		}
	}

	previewGroup := r.Header.Get(telemetry.HeaderPreviewGroup)
	receipt, hops, err := rt.svc.Checkout(r.Context(), body.AccountID, idemKey, body.RegionCode, body.PaymentMethod, gameIDs, previewGroup)
	if err != nil {
		writeConnectError(w, err)
		return
	}
	setBFFHeaders(w, singlecache.OutcomeBypass, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"receipt": receipt,
		"hops":    hops,
	})
}

func (rt *Router) handleGetWallet(w http.ResponseWriter, r *http.Request) {
	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		accountID = "acct-player-01"
	}
	resp, hops, err := rt.svc.GetWallet(r.Context(), accountID)
	if err != nil {
		writeConnectError(w, err)
		return
	}
	setBFFHeaders(w, singlecache.OutcomeBypass, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"wallet": resp,
		"hops":   hops,
	})
}

func (rt *Router) handleCreditWallet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccountID      string `json:"account_id"`
		IdempotencyKey string `json:"idempotency_key"`
		AmountCents    int64  `json:"amount_cents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.AccountID == "" {
		body.AccountID = "acct-player-01"
	}
	if body.IdempotencyKey == "" {
		body.IdempotencyKey, _ = idempotency.NewUUID()
	}
	resp, hops, err := rt.svc.CreditWallet(r.Context(), body.AccountID, body.IdempotencyKey, body.AmountCents)
	if err != nil {
		writeConnectError(w, err)
		return
	}
	setBFFHeaders(w, singlecache.OutcomeBypass, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"wallet": resp,
		"hops":   hops,
	})
}

func (rt *Router) handleLibrary(w http.ResponseWriter, r *http.Request) {
	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		accountID = "acct-player-01"
	}
	region := r.URL.Query().Get("region")
	view, err := rt.svc.GetLibrary(r.Context(), accountID, region)
	if err != nil {
		writeConnectError(w, err)
		return
	}
	setBFFHeaders(w, singlecache.OutcomeBypass, nil)
	writeJSON(w, http.StatusOK, view)
}

func (rt *Router) handleTelemetrySnapshot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rt.svc.CurrentSnapshot(r.Context()))
}

func (rt *Router) handleTelemetryStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := rt.hub.Subscribe()
	defer unsub()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case payload, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: telemetry\ndata: %s\n\n", payload)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = w.Write([]byte(": keepalive\n\n"))
			flusher.Flush()
		}
	}
}

func (rt *Router) handleSetOperatorFlag(w http.ResponseWriter, r *http.Request) {
	if !telemetry.VerifyOperatorCode(r.Header.Get(telemetry.HeaderOperatorCode), rt.operatorCode) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "operator authorization code missing or invalid"})
		return
	}
	if rt.flags == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "featureflags unavailable"})
		return
	}
	var body struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "key and value required"})
		return
	}
	if err := rt.flags.SetOverride(r.Context(), body.Key, body.Value); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	rt.svc.BroadcastRefreshedTelemetry(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"key": body.Key, "value": body.Value})
}

func (rt *Router) handleSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	if rt.webDistDir == "" {
		writeJSON(w, http.StatusOK, map[string]string{"service": "depotgrid-web-bff", "status": "ok"})
		return
	}
	baseDir, err := filepath.Abs(rt.webDistDir)
	if err != nil {
		http.Error(w, "invalid static directory", http.StatusInternalServerError)
		return
	}
	cleanRel := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if cleanRel != "." && cleanRel != "" {
		candidate := filepath.Join(baseDir, cleanRel)
		relCheck, relErr := filepath.Rel(baseDir, candidate)
		if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			http.Error(w, "forbidden path", http.StatusForbidden)
			return
		}
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			if strings.HasPrefix(filepath.ToSlash(relCheck), "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.ServeFile(w, r, candidate)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(baseDir, "index.html"))
}

func setBFFHeaders(w http.ResponseWriter, cacheOutcome string, shed []string) {
	if cacheOutcome != "" {
		w.Header().Set(telemetry.HeaderCache, cacheOutcome)
	}
	if len(shed) == 0 {
		w.Header().Set(telemetry.HeaderShedFlags, "none")
	} else {
		w.Header().Set(telemetry.HeaderShedFlags, strings.Join(shed, ","))
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeConnectError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var cErr *connect.Error
	if errors.As(err, &cErr) {
		switch cErr.Code() {
		case connect.CodeNotFound:
			status = http.StatusNotFound
		case connect.CodeInvalidArgument:
			status = http.StatusBadRequest
		case connect.CodeFailedPrecondition:
			status = http.StatusUnprocessableEntity
		case connect.CodeAlreadyExists, connect.CodeAborted:
			status = http.StatusConflict
		case connect.CodePermissionDenied:
			status = http.StatusForbidden
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded:
			status = http.StatusBadGateway
		}
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
