import type { StreamStatus } from "../../api/telemetry";
import type { TelemetrySnapshot } from "../../api/types";

export function HopInspectorDrawer({
  snapshot,
  streamStatus,
}: {
  snapshot: TelemetrySnapshot;
  streamStatus: StreamStatus;
}) {
  return (
    <div
      data-testid="hop-inspector-drawer"
      className="border-t border-slate-800 bg-slate-950/95 px-4 py-3 font-mono text-xs"
    >
      <div className="mx-auto max-w-7xl space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2 text-slate-400">
          <span>
            OTel W3C Trace ID:{" "}
            <code className="text-cyan-300">
              {snapshot.trace_id || "awaiting-first-request-span"}
            </code>
          </span>
          <span>
            SSE Telemetry Stream: <strong className="text-slate-200">{streamStatus}</strong>
            {snapshot.signing_keys && snapshot.signing_keys.length > 0 && (
              <span className="ml-3 text-emerald-300">
                Ed25519 Keys:{" "}
                {snapshot.signing_keys.map((k) => `${k.key_id}(${k.status})`).join(", ")}
              </span>
            )}
          </span>
        </div>

        <div className="overflow-x-auto rounded border border-slate-800">
          <table className="w-full text-left">
            <thead className="border-b border-slate-800 bg-slate-900/80 text-slate-400">
              <tr>
                <th className="px-3 py-1.5">Service</th>
                <th className="px-3 py-1.5">Revision</th>
                <th className="px-3 py-1.5">Track</th>
                <th className="px-3 py-1.5">Pod Identity</th>
                <th className="px-3 py-1.5">Schema Phase</th>
                <th className="px-3 py-1.5">Cache</th>
                <th className="px-3 py-1.5 text-right">Latency</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {snapshot.hops.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-3 py-2 text-slate-500">
                    Trigger any catalog, game detail, checkout, or library request to inspect live RPC hops.
                  </td>
                </tr>
              ) : (
                snapshot.hops.map((hop, idx) => (
                  <tr key={`${hop.service}-${idx}`} className="text-slate-200">
                    <td className="px-3 py-1.5 font-semibold text-cyan-300">{hop.service}</td>
                    <td className="px-3 py-1.5">{hop.version || "v1.1.0"}</td>
                    <td className="px-3 py-1.5 uppercase">{hop.track || "stable"}</td>
                    <td className="px-3 py-1.5 text-slate-400">{hop.pod || "local"}</td>
                    <td className="px-3 py-1.5">{hop.schema_phase || "expand-004"}</td>
                    <td className="px-3 py-1.5">{hop.cache || "-"}</td>
                    <td className="px-3 py-1.5 text-right text-emerald-300">
                      {hop.latency_ms.toFixed(2)} ms
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
