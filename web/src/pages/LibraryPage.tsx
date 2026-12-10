import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { Clock, Copy, HardDriveDownload, KeyRound, Terminal } from "lucide-react";
import { fetchLibrary } from "../api/client";
import { useTelemetry } from "../api/telemetry";
import type { LibraryView } from "../api/types";
import { ProceduralCover } from "../components/catalog/ProceduralCover";

function formatBytes(bytes: number): string {
  if (bytes <= 0) return "0 KiB";
  if (bytes >= 1024 * 1024) {
    return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`;
  }
  return `${(bytes / 1024).toFixed(1)} KiB`;
}

function keyStatusBadgeClass(status: string): string {
  switch (status.toLowerCase()) {
    case "active":
      return "border-emerald-500/40 bg-emerald-500/15 text-emerald-300";
    case "grace":
      return "border-amber-500/40 bg-amber-500/15 text-amber-300";
    default:
      return "border-slate-700 bg-slate-800/80 text-slate-400";
  }
}

export function LibraryPage() {
  const { region, insidersCohort, markOwnedGames } = useTelemetry();
  const [library, setLibrary] = useState<LibraryView | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [copiedSlug, setCopiedSlug] = useState<string | null>(null);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current) {
        clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    fetchLibrary("acct-player-01", region, insidersCohort)
      .then((res) => {
        if (!cancelled) {
          setLibrary(res);
          markOwnedGames(res.items.map((it) => it.game_id));
          setError(null);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Failed loading depot library");
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [region, insidersCohort, markOwnedGames]);

  function copyCommand(slug: string, cmd: string) {
    if (navigator.clipboard) {
      void navigator.clipboard.writeText(cmd);
    }
    setCopiedSlug(slug);
    if (copyTimerRef.current) {
      clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = setTimeout(() => setCopiedSlug(null), 2000);
  }

  const items = library?.items ?? [];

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
              data-testid={`keyring-pill-${k.key_id}`}
              className={`rounded border px-2 py-0.5 ${keyStatusBadgeClass(k.status)}`}
            >
              {k.key_id} ({k.status})
            </span>
          ))}
        </div>
      </div>

      {error && (
        <div className="rounded border border-rose-500/40 bg-rose-950/30 p-4 text-sm text-rose-200">
          Depot library error: {error}
        </div>
      )}

      {!loading && !error && items.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-8 text-center text-sm text-slate-400">
          No entitled games in this account yet.{" "}
          <Link to="/" className="text-cyan-300 underline">
            Browse Storefront
          </Link>{" "}
          to purchase a title.
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-5 md:grid-cols-2">
          {items.map((item) => {
            const hasBuild = item.latest_build_version !== "" && item.latest_total_bytes > 0;
            return (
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
                  <div className="flex items-center justify-between gap-2">
                    <h2 className="text-base font-bold text-white">{item.title}</h2>
                    <span className="font-mono text-[11px] text-slate-400">
                      Order: <strong className="text-slate-200">{item.source_order_id}</strong>
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 font-mono">
                    {hasBuild ? (
                      <span className="inline-flex items-center gap-1 rounded bg-cyan-500/15 px-2 py-0.5 text-cyan-300">
                        <HardDriveDownload className="h-3.5 w-3.5" />
                        Build {item.latest_build_version} · {item.latest_chunk_count} FastCDC chunks ·{" "}
                        {formatBytes(item.latest_total_bytes)}
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-1 rounded border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 text-amber-300">
                        <Clock className="h-3.5 w-3.5" />
                        Awaiting studio build upload
                      </span>
                    )}
                  </div>

                  {hasBuild && item.depotctl_command ? (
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
                  ) : (
                    <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3 text-slate-400">
                      License entitlement is active. Binary synchronization unlocks as soon as the studio signs and publishes an initial FastCDC manifest.
                    </div>
                  )}
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
