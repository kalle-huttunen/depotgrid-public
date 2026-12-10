import { useEffect, useState } from "react";
import { Copy, HardDriveDownload, KeyRound, Terminal } from "lucide-react";
import { fetchLibrary } from "../api/client";
import { useTelemetry } from "../api/telemetry";
import type { LibraryView } from "../api/types";
import { ProceduralCover } from "../components/catalog/ProceduralCover";

function formatBytes(bytes: number): string {
  if (bytes <= 0) return "pending publish";
  if (bytes >= 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`;
  }
  return `${(bytes / 1024).toFixed(1)} KiB`;
}

export function LibraryPage() {
  const { region, insidersCohort } = useTelemetry();
  const [library, setLibrary] = useState<LibraryView | null>(null);
  const [copiedSlug, setCopiedSlug] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    fetchLibrary("acct-player-01", region, insidersCohort)
      .then((res) => {
        if (!cancelled) setLibrary(res);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [region, insidersCohort]);

  function copyCommand(slug: string, cmd: string) {
    if (navigator.clipboard) {
      void navigator.clipboard.writeText(cmd);
    }
    setCopiedSlug(slug);
    setTimeout(() => setCopiedSlug(null), 2000);
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-slate-800 bg-slate-900/70 p-5">
        <div>
          <h1 className="text-xl font-bold text-white">
            Owned Game Depot & Off-Cluster FastCDC Sync
          </h1>
          <p className="mt-1 text-xs text-slate-400">
            Licenses arrive asynchronously from NATS JetStream (<code>commerce.order.completed.v1</code>). Binary chunks download directly from pre-signed MinIO/CDN URLs verified against Ed25519 manifests.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
          <KeyRound className="h-4 w-4 text-emerald-400" />
          <span className="text-slate-400">Depot Keyring:</span>
          {(library?.signing_keys ?? []).map((k) => (
            <span
              key={k.key_id}
              className="rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-emerald-300"
            >
              {k.key_id} ({k.status})
            </span>
          ))}
        </div>
      </div>

      <div className="grid grid-cols-1 gap-5 md:grid-cols-2">
        {(library?.items ?? []).map((item) => (
          <article
            key={item.game_id}
            data-testid={`library-card-${item.slug}`}
            className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/70"
          >
            <ProceduralCover
              seed={item.cover_seed}
              title={item.title}
              studio={item.studio_name}
              className="h-36 w-full"
            />
            <div className="space-y-3 p-5 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2 font-mono">
                <span className="text-slate-400">
                  Order: <strong className="text-slate-200">{item.source_order_id}</strong>
                </span>
                <span className="inline-flex items-center gap-1 rounded bg-cyan-500/15 px-2 py-0.5 text-cyan-300">
                  <HardDriveDownload className="h-3.5 w-3.5" />
                  Build {item.latest_build_version || "1.4.2"} ·{" "}
                  {item.latest_chunk_count || 2} FastCDC chunks ·{" "}
                  {formatBytes(item.latest_total_bytes)}
                </span>
              </div>

              <div className="rounded-lg border border-slate-800 bg-slate-950 p-3 font-mono">
                <div className="mb-1.5 flex items-center justify-between text-[11px] text-slate-400">
                  <span className="inline-flex items-center gap-1">
                    <Terminal className="h-3.5 w-3.5 text-cyan-400" />
                    Direct Pre-Signed Delta Patch Command
                  </span>
                  <button
                    type="button"
                    onClick={() => copyCommand(item.slug, item.depotctl_command)}
                    className="inline-flex items-center gap-1 rounded bg-slate-800 px-2 py-0.5 text-slate-200 hover:bg-slate-700"
                  >
                    <Copy className="h-3 w-3" />
                    {copiedSlug === item.slug ? "Copied" : "Copy"}
                  </button>
                </div>
                <code className="block break-all text-emerald-300">
                  {item.depotctl_command}
                </code>
              </div>
            </div>
          </article>
        ))}
      </div>
    </div>
  );
}
