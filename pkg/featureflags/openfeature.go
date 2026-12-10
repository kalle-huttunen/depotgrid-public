package featureflags

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/redis/go-redis/v9"
)

const (
	FlagBundlePricing       = "dark_launch.bundle_pricing"
	FlagShedRecommendations = "shed.recommendations"
	FlagShedReviews         = "shed.reviews"
	FlagShedActivityFeed    = "shed.activity_feed"
	FlagShedPlayerCounts    = "shed.player_counts"
	FlagEnrichmentLatencyMs = "fault.enrichment_latency_ms"

	redisFlagsHashKey = "openfeature:flags"
)

// Provider implements openfeature.FeatureProvider backed by local memory and optional Redis hash overrides.
type Provider struct {
	rdb       *redis.Client
	mu        sync.RWMutex
	overrides map[string]string
	lastSync  time.Time
}

// NewProvider creates an OpenFeature provider with optional Redis sync.
func NewProvider(rdb *redis.Client) *Provider {
	return &Provider{
		rdb:       rdb,
		overrides: make(map[string]string),
	}
}

func (p *Provider) Metadata() openfeature.Metadata {
	return openfeature.Metadata{Name: "depotgrid-redis-provider"}
}

func (p *Provider) Hooks() []openfeature.Hook {
	return nil
}

// SetOverride writes a flag override to local memory and Redis when connected.
func (p *Provider) SetOverride(ctx context.Context, key, value string) error {
	p.mu.Lock()
	p.overrides[key] = value
	p.mu.Unlock()
	if p.rdb != nil {
		return p.rdb.HSet(ctx, redisFlagsHashKey, key, value).Err()
	}
	return nil
}

func (p *Provider) refreshFromRedis(ctx context.Context) {
	if p.rdb == nil {
		return
	}
	p.mu.RLock()
	fresh := time.Since(p.lastSync) < 500*time.Millisecond
	p.mu.RUnlock()
	if fresh {
		return
	}
	rCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	vals, err := p.rdb.HGetAll(rCtx, redisFlagsHashKey).Result()
	if err != nil {
		return
	}
	p.mu.Lock()
	for k, v := range vals {
		p.overrides[k] = v
	}
	p.lastSync = time.Now()
	p.mu.Unlock()
}

func (p *Provider) lookupRaw(ctx context.Context, flag string) (string, bool) {
	p.refreshFromRedis(ctx)
	p.mu.RLock()
	defer p.mu.RUnlock()
	val, ok := p.overrides[flag]
	return val, ok
}

func (p *Provider) BooleanEvaluation(ctx context.Context, flag string, defaultValue bool, evalCtx openfeature.FlattenedContext) openfeature.BoolResolutionDetail {
	if raw, ok := p.lookupRaw(ctx, flag); ok {
		parsed := strings.EqualFold(raw, "true") || raw == "1"
		return openfeature.BoolResolutionDetail{
			Value: parsed,
			ProviderResolutionDetail: openfeature.ProviderResolutionDetail{
				Variant: "override",
				Reason:  openfeature.TargetingMatchReason,
			},
		}
	}
	if flag == FlagBundlePricing {
		if group, ok := evalCtx["preview_group"].(string); ok && strings.EqualFold(group, "insiders") {
			return openfeature.BoolResolutionDetail{
				Value: true,
				ProviderResolutionDetail: openfeature.ProviderResolutionDetail{
					Variant: "insiders-cohort",
					Reason:  openfeature.TargetingMatchReason,
				},
			}
		}
	}
	return openfeature.BoolResolutionDetail{
		Value: defaultValue,
		ProviderResolutionDetail: openfeature.ProviderResolutionDetail{
			Variant: "default",
			Reason:  openfeature.DefaultReason,
		},
	}
}

func (p *Provider) StringEvaluation(_ context.Context, _ string, defaultValue string, _ openfeature.FlattenedContext) openfeature.StringResolutionDetail {
	return openfeature.StringResolutionDetail{Value: defaultValue}
}

func (p *Provider) FloatEvaluation(_ context.Context, _ string, defaultValue float64, _ openfeature.FlattenedContext) openfeature.FloatResolutionDetail {
	return openfeature.FloatResolutionDetail{Value: defaultValue}
}

func (p *Provider) IntEvaluation(ctx context.Context, flag string, defaultValue int64, _ openfeature.FlattenedContext) openfeature.IntResolutionDetail {
	if raw, ok := p.lookupRaw(ctx, flag); ok {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return openfeature.IntResolutionDetail{
				Value: n,
				ProviderResolutionDetail: openfeature.ProviderResolutionDetail{
					Variant: "override",
					Reason:  openfeature.TargetingMatchReason,
				},
			}
		}
	}
	return openfeature.IntResolutionDetail{Value: defaultValue}
}

func (p *Provider) ObjectEvaluation(_ context.Context, _ string, defaultValue any, _ openfeature.FlattenedContext) openfeature.InterfaceResolutionDetail {
	return openfeature.InterfaceResolutionDetail{Value: defaultValue}
}

// Client provides strongly typed DepotGrid feature evaluations atop the OpenFeature Go SDK.
type Client struct {
	provider *Provider
	ofClient *openfeature.Client
}

// NewClient registers provider on a named OpenFeature domain and returns a typed wrapper.
func NewClient(domain string, provider *Provider) (*Client, error) {
	if err := openfeature.SetNamedProviderAndWait(domain, provider); err != nil {
		return nil, err
	}
	return &Client{
		provider: provider,
		ofClient: openfeature.NewClient(domain),
	}, nil
}

// BundlePricingEnabled evaluates header-targeted dark launch state.
func (c *Client) BundlePricingEnabled(ctx context.Context, previewGroup string) bool {
	evalCtx := openfeature.NewEvaluationContext("", map[string]any{"preview_group": previewGroup})
	val, err := c.ofClient.BooleanValue(ctx, FlagBundlePricing, false, evalCtx)
	if err != nil {
		return false
	}
	return val
}

// IsWidgetShed reports whether OpenFeature explicitly forced a widget circuit open.
func (c *Client) IsWidgetShed(ctx context.Context, widget string) bool {
	val, err := c.ofClient.BooleanValue(ctx, "shed."+widget, false, openfeature.EvaluationContext{})
	if err != nil {
		return false
	}
	return val
}

// EnrichmentFaultLatencyMs returns synthetic enrichment delay configured for flash-sale drills.
func (c *Client) EnrichmentFaultLatencyMs(ctx context.Context) int64 {
	val, err := c.ofClient.IntValue(ctx, FlagEnrichmentLatencyMs, 0, openfeature.EvaluationContext{})
	if err != nil {
		return 0
	}
	return val
}

// SetOverride updates a flag value dynamically at runtime.
func (c *Client) SetOverride(ctx context.Context, key, value string) error {
	return c.provider.SetOverride(ctx, key, value)
}
