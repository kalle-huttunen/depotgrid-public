import { useEffect, useState } from "react";
import { Search } from "lucide-react";
import { fetchCatalog } from "../api/client";
import { useTelemetry } from "../api/telemetry";
import type { CatalogBrowseView } from "../api/types";
import { FlashSaleBanner } from "../components/catalog/FlashSaleBanner";
import { GameCard } from "../components/catalog/GameCard";

const GENRES = ["", "Survival", "Tactical", "Simulation", "Strategy", "Exploration", "Puzzle", "Automation", "Sci-Fi"];

export function StorefrontPage() {
  const { region, insidersCohort, cart, ownedGameIds, addToCart } = useTelemetry();
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [genre, setGenre] = useState("");
  const [onSale, setOnSale] = useState(false);
  const [data, setData] = useState<CatalogBrowseView | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const timer = setTimeout(() => setDebouncedQuery(query.trim()), 150);
    return () => clearTimeout(timer);
  }, [query]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    fetchCatalog({ region, q: debouncedQuery, genre, onSale }, insidersCohort)
      .then((res) => {
        if (!cancelled) {
          setData(res);
          setError(null);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Failed loading catalog");
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [region, debouncedQuery, genre, onSale, insidersCohort]);

  const cartIds = new Set(cart.map((c) => c.id));
  const games = data?.games ?? [];

  return (
    <div className="space-y-6">
      <FlashSaleBanner
        campaignName={data?.active_campaign_banner ?? "Autumn Engine Sale"}
        bundlePreviewActive={Boolean(data?.bundle_pricing_active)}
      />

      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-slate-800 bg-slate-900/70 p-3">
        <div className="relative min-w-[240px] flex-1">
          <Search className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-500" />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search fictional indie titles or studios..."
            aria-label="Search games"
            className="w-full rounded border border-slate-700 bg-slate-950 py-1.5 pl-9 pr-3 text-sm text-slate-100 placeholder-slate-500 focus:border-cyan-500 focus:outline-none"
          />
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs">
          <select
            aria-label="Filter by genre"
            value={genre}
            onChange={(e) => setGenre(e.target.value)}
            className="rounded border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-slate-200"
          >
            {GENRES.map((g) => (
              <option key={g || "all"} value={g}>
                {g ? `Genre: ${g}` : "All Genres"}
              </option>
            ))}
          </select>

          <label className="inline-flex cursor-pointer items-center gap-1.5 rounded border border-slate-700 bg-slate-950 px-3 py-1.5 text-slate-200">
            <input
              type="checkbox"
              checked={onSale}
              onChange={(e) => setOnSale(e.target.checked)}
              className="accent-cyan-500"
            />
            On Sale Only
          </label>
        </div>
      </div>

      {error && (
        <div className="rounded border border-rose-500/40 bg-rose-950/30 p-4 text-sm text-rose-200">
          Catalog error: {error}
        </div>
      )}

      {!loading && !error && games.length === 0 ? (
        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-8 text-center">
          <p className="text-sm font-medium text-slate-200">No catalog titles matched your active filter.</p>
          <button
            type="button"
            onClick={() => {
              setQuery("");
              setDebouncedQuery("");
              setGenre("");
              setOnSale(false);
            }}
            className="mt-3 rounded border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs font-semibold text-cyan-300 hover:border-cyan-500/40"
          >
            Reset Filters
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4">
          {games.map((game) => (
            <GameCard
              key={game.id}
              game={game}
              inCart={cartIds.has(game.id)}
              isOwned={ownedGameIds.has(game.id)}
              onAddToCart={addToCart}
            />
          ))}
        </div>
      )}
    </div>
  );
}
