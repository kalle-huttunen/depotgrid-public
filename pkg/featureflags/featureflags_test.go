package featureflags

import (
	"context"
	"testing"
)

func TestOpenFeatureCohortTargetingAndSheddingOverrides(t *testing.T) {
	provider := NewProvider(nil)
	client, err := NewClient("depotgrid-test", provider)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	ctx := context.Background()
	if client.BundlePricingEnabled(ctx, "") {
		t.Fatalf("expected dark launch disabled by default")
	}
	if !client.BundlePricingEnabled(ctx, "insiders") {
		t.Fatalf("expected insiders preview_group to unlock dark_launch.bundle_pricing")
	}

	if client.IsWidgetShed(ctx, "activity_feed") {
		t.Fatalf("expected activity_feed unshed initially")
	}
	if err := client.SetOverride(ctx, FlagShedActivityFeed, "true"); err != nil {
		t.Fatalf("SetOverride: %v", err)
	}
	if !client.IsWidgetShed(ctx, "activity_feed") {
		t.Fatalf("expected activity_feed shed after override")
	}
}
