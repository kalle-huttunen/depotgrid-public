import React from "react";
import { ShieldAlert } from "lucide-react";

export function ShedWidgetSlot({
  widgetKey,
  title,
  shedWidgets,
  children,
}: {
  widgetKey: string;
  title: string;
  shedWidgets: string[];
  children: React.ReactNode;
}) {
  const isShed = shedWidgets.includes(widgetKey);

  return (
    <section
      data-testid={`widget-slot-${widgetKey}`}
      className="rounded-lg border border-slate-800 bg-slate-900/60 p-4"
    >
      <div className="mb-3 flex items-center justify-between">
        <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-300">
          {title}
        </h2>
        <span
          className={`rounded px-2 py-0.5 font-mono text-[11px] ${
            isShed
              ? "border border-amber-500/40 bg-amber-500/15 text-amber-300"
              : "border border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
          }`}
        >
          {isShed ? "CIRCUIT OPEN · SHED" : "SLO HEALTHY"}
        </span>
      </div>

      {isShed ? (
        <div
          data-testid={`shed-placeholder-${widgetKey}`}
          className="flex items-start gap-2.5 rounded border border-amber-500/30 bg-amber-950/25 p-3 text-xs text-amber-200"
        >
          <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />
          <div>
            <p className="font-semibold">Temporarily paused during high sale traffic</p>
            <p className="mt-0.5 text-amber-300/80">
              <code>shed.{widgetKey}</code> tripped to keep catalog pricing, checkout ledger commits, and pre-signed binary downloads within SLO.
            </p>
          </div>
        </div>
      ) : (
        children
      )}
    </section>
  );
}
