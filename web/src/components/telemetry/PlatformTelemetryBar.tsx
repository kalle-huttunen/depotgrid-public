import { useState } from "react";
import { Activity, ChevronDown, ChevronUp, Layers, ShieldCheck, Sparkles } from "lucide-react";
import { useTelemetry } from "../../api/telemetry";
import { HopInspectorDrawer } from "./HopInspectorDrawer";

const BREAKER_SLOTS: { key: string; label: string }[] = [
  { key: "recommendations", label: "recs" },
  { key: "reviews", label: "reviews" },
  { key: "activity_feed", label: "activity" },
  { key: "player_counts", label: "players" },
];

function trackBadgeClass(track: string): string {
  switch (track.toLowerCase()) {
    case "green":
      return "bg-emerald-500/20 text-emerald-300 border-emerald-500/40";
    case "canary":
      return "bg-amber-500/20 text-amber-300 border-amber-500/40";
    case "blue":
      return "bg-sky-500/20 text-sky-300 border-sky-500/40";
    default:
      return "bg-slate-700/50 text-slate-200 border-slate-600";
  }
}

export function PlatformTelemetryBar() {
  const { snapshot, streamStatus, insidersCohort, setInsidersCohort } = useTelemetry();
  const [hopsOpen, setHopsOpen] = useState(false);

  const shedSet = new Set(snapshot.shed_widgets);

  return (
    <section
      aria-label="Platform rollout and load-shedding telemetry"
      className="border-b border-slate-800 bg-slate-900/95 text-xs"
    >
      <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-2 px-4 py-2">
        <div className="flex flex-wrap items-center gap-2 font-mono">
          <span
            data-testid="telemetry-track-badge"
            className={`inline-flex items-center gap-1.5 rounded border px-2 py-0.5 font-semibold uppercase ${trackBadgeClass(snapshot.track)}`}
          >
            <Layers className="h-3.5 w-3.5" />
            TRACK: {snapshot.track}
          </span>

          <span className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 text-slate-300">
            {snapshot.revision} · {snapshot.pod}
          </span>

          <span className="inline-flex items-center gap-1 rounded border border-slate-800 bg-slate-950 px-2 py-0.5 text-cyan-300">
            <ShieldCheck className="h-3.5 w-3.5" />
            SCHEMA: {snapshot.schema_phase}
          </span>

          <span className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 text-slate-400">
            CACHE: <strong className="text-slate-200">{snapshot.cache_outcome}</strong>
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-1 font-mono" aria-label="Load shedding circuit breakers">
            <span className="mr-1 text-slate-400">SHEDDING:</span>
            {BREAKER_SLOTS.map((slot) => {
              const tripped =
                shedSet.has(slot.key) || Boolean(snapshot.breaker_states[slot.key]);
              return (
                <span
                  key={slot.key}
                  data-testid={`breaker-pill-${slot.key}`}
                  className={`rounded border px-1.5 py-0.5 ${
                    tripped
                      ? "border-amber-500/50 bg-amber-500/20 text-amber-200 font-semibold"
                      : "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                  }`}
                >
                  {tripped ? `TRIPPED ${slot.label}` : `OK ${slot.label}`}
                </span>
              );
            })}
          </div>

          <button
            type="button"
            onClick={() => setInsidersCohort(!insidersCohort)}
            aria-pressed={insidersCohort}
            className={`inline-flex items-center gap-1 rounded border px-2 py-0.5 font-medium transition ${
              insidersCohort
                ? "border-fuchsia-500/50 bg-fuchsia-500/20 text-fuchsia-200"
                : "border-slate-700 bg-slate-800 text-slate-300 hover:border-slate-600"
            }`}
          >
            <Sparkles className="h-3.5 w-3.5" />
            OpenFeature Insiders: {insidersCohort ? "ON" : "OFF"}
          </button>

          <button
            type="button"
            onClick={() => setHopsOpen((v) => !v)}
            aria-expanded={hopsOpen}
            data-testid="toggle-hops-button"
            className="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 py-0.5 font-mono text-slate-200 hover:border-cyan-500/50"
          >
            <Activity className="h-3.5 w-3.5 text-cyan-400" />
            Hops ({snapshot.hops.length}) · {streamStatus}
            {hopsOpen ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
          </button>
        </div>
      </div>

      {hopsOpen && <HopInspectorDrawer snapshot={snapshot} streamStatus={streamStatus} />}
    </section>
  );
}
