import { Flame, Sparkles } from "lucide-react";

export function FlashSaleBanner({
  campaignName,
  bundlePreviewActive,
}: {
  campaignName: string;
  bundlePreviewActive: boolean;
}) {
  return (
    <div className="rounded-xl border border-cyan-500/30 bg-gradient-to-r from-cyan-950/70 via-slate-900 to-slate-900 p-5 shadow-lg">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="space-y-1">
          <div className="inline-flex items-center gap-1.5 rounded-full border border-amber-400/40 bg-amber-500/15 px-3 py-0.5 text-xs font-semibold uppercase tracking-wide text-amber-300">
            <Flame className="h-3.5 w-3.5" />
            {campaignName || "Seasonal Depot Spotlight"} · Flash-Sale Stampede Protection Active
          </div>
          <h1 className="text-2xl font-bold tracking-tight text-white">
            Engineered for High-Read Catalog Spikes & Off-Cluster FastCDC Patching
          </h1>
          <p className="max-w-3xl text-sm text-slate-300">
            Catalog reads coalesce via Redis singleflight, non-essential widgets shed automatically when latency breaches 120 ms, and game builds download directly from object storage via pre-signed URLs.
          </p>
        </div>

        {bundlePreviewActive && (
          <div
            data-testid="bundle-preview-banner"
            className="rounded-lg border border-fuchsia-500/40 bg-fuchsia-950/50 px-4 py-3 text-xs text-fuchsia-200"
          >
            <div className="flex items-center gap-1.5 font-semibold text-fuchsia-100">
              <Sparkles className="h-4 w-4" />
              OpenFeature Dark Launch Active
            </div>
            <p className="mt-0.5 text-fuchsia-300">
              <code>dark_launch.bundle_pricing</code>: extra 10% off 2+ cart items.
            </p>
          </div>
        )}
      </div>
    </div>
  );
}
