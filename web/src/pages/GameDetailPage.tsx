import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, Check, Library, Plus, ShoppingCart, Users } from "lucide-react";
import { fetchGameDetail } from "../api/client";
import { useTelemetry } from "../api/telemetry";
import { formatMoney, type GameDetailView } from "../api/types";
import { ProceduralCover } from "../components/catalog/ProceduralCover";
import { ShedWidgetSlot } from "../components/catalog/ShedWidgetSlot";

export function GameDetailPage({
  initialView,
}: {
  initialView?: GameDetailView;
}) {
  const { slug = "" } = useParams();
  const navigate = useNavigate();
  const { region, insidersCohort, cart, ownedGameIds, addToCart } = useTelemetry();
  const [view, setView] = useState<GameDetailView | null>(initialView ?? null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (initialView || !slug) return;
    let cancelled = false;
    fetchGameDetail(slug, region, insidersCohort)
      .then((res) => {
        if (!cancelled) {
          setView(res);
          setError(null);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Failed loading game detail");
        }
      });
    return () => {
      cancelled = true;
    };
  }, [slug, region, insidersCohort, initialView]);

  if (error) {
    return (
      <div className="rounded border border-rose-500/40 bg-rose-950/30 p-4 text-sm text-rose-200">
        {error}
      </div>
    );
  }
  if (!view) {
    return <div className="text-sm text-slate-400">Loading game telemetry...</div>;
  }

  const { game } = view;
  const currency = game.price?.currency_code ?? "EUR";
  const discount = game.price?.discount_percent ?? 0;
  const baseCents = game.price?.base_price_cents ?? 0;
  const finalCents = game.price?.final_price_cents ?? baseCents;
  const inCart = cart.some((c) => c.id === game.id);
  const isOwned = ownedGameIds.has(game.id);

  return (
    <div className="space-y-6">
      <Link
        to="/"
        className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-400 hover:text-cyan-300"
      >
        <ArrowLeft className="h-3.5 w-3.5" />
        Back to Storefront
      </Link>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/70 lg:col-span-2">
          <ProceduralCover
            seed={game.cover_seed ?? game.slug}
            title={game.title}
            studio={game.studio?.display_name}
            className="h-64 w-full"
          />
          <div className="space-y-3 p-6">
            <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400">
              <span className="font-semibold text-cyan-300">
                {game.studio?.display_name ?? "Indie Studio"}
              </span>
              <span>·</span>
              <span>{(game.genres ?? []).join(" / ")}</span>
            </div>
            <h1 className="text-2xl font-bold text-white">{game.title}</h1>
            <p className="text-sm text-slate-300">{game.description || game.tagline}</p>
          </div>
        </div>

        <div className="flex flex-col justify-between rounded-xl border border-slate-800 bg-slate-900/70 p-6">
          <div className="space-y-3">
            <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-slate-300">
              Regional Price Tier · {game.price?.region_code ?? region}
            </span>
            <div className="flex flex-wrap items-baseline gap-3 font-mono">
              {discount > 0 && (
                <span className="text-sm text-slate-500 line-through">
                  {formatMoney(baseCents, currency)}
                </span>
              )}
              <span className="text-3xl font-bold text-white">
                {formatMoney(finalCents, currency)}
              </span>
              {discount > 0 && (
                <span className="rounded bg-emerald-500/20 px-2 py-0.5 text-xs font-bold text-emerald-300">
                  -{discount}% SALE
                </span>
              )}
            </div>
            <p className="text-xs text-slate-400">
              Fulfilled via NATS JetStream transactional outbox and FastCDC content-addressed binary depot.
            </p>
          </div>

          {isOwned ? (
            <div className="mt-6 space-y-2">
              <Link
                to="/library"
                className="inline-flex w-full items-center justify-center gap-2 rounded-lg border border-cyan-500/40 bg-cyan-500/15 px-4 py-3 text-sm font-bold text-cyan-200 hover:bg-cyan-500/25"
              >
                <Library className="h-4 w-4" />
                In Library · Open FastCDC Depot
              </Link>
            </div>
          ) : (
            <div className="mt-6 space-y-2">
              <button
                type="button"
                data-testid="buy-now-button"
                onClick={() => {
                  addToCart(game);
                  navigate("/checkout");
                }}
                className="inline-flex w-full items-center justify-center gap-2 rounded-lg bg-cyan-500 px-4 py-3 text-sm font-bold text-slate-950 hover:bg-cyan-400"
              >
                <ShoppingCart className="h-4 w-4" />
                Buy Now & Proceed to Ledger Checkout
              </button>

              <button
                type="button"
                disabled={inCart}
                onClick={() => addToCart(game)}
                className={`inline-flex w-full items-center justify-center gap-1.5 rounded-lg border px-4 py-2 text-xs font-semibold transition ${
                  inCart
                    ? "border-emerald-500/40 bg-emerald-500/15 text-emerald-300"
                    : "border-slate-700 bg-slate-800 text-slate-200 hover:border-cyan-500/40"
                }`}
              >
                {inCart ? (
                  <>
                    <Check className="h-3.5 w-3.5" />
                    Added to Cart
                  </>
                ) : (
                  <>
                    <Plus className="h-3.5 w-3.5" />
                    Add to Cart (Bundle Eligible)
                  </>
                )}
              </button>
            </div>
          )}
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <ShedWidgetSlot
          widgetKey="reviews"
          title="Verified Player Reviews"
          shedWidgets={view.shed_widgets}
        >
          <div className="space-y-1 text-sm">
            <p className="font-semibold text-emerald-300">
              {view.reviews?.headline ?? "Very Positive"} ({view.reviews?.positive_percent ?? 94}% positive)
            </p>
            <p className="text-xs text-slate-400">
              {view.reviews?.positive_ratings ?? 0} positive of {view.reviews?.total_ratings ?? 0} verified player ratings
            </p>
          </div>
        </ShedWidgetSlot>

        <ShedWidgetSlot
          widgetKey="player_counts"
          title="Live Depot Concurrent Players"
          shedWidgets={view.shed_widgets}
        >
          <div className="flex items-center gap-4 font-mono text-sm">
            <Users className="h-5 w-5 text-cyan-400" />
            <div>
              <span className="font-bold text-white">
                {view.player_counts?.current_players ?? 0}
              </span>{" "}
              <span className="text-xs text-slate-400">in-game now</span>
            </div>
            <div className="text-xs text-slate-400">
              24h peak:{" "}
              <strong className="text-slate-200">
                {view.player_counts?.peak_24h_players ?? 0}
              </strong>
            </div>
          </div>
        </ShedWidgetSlot>

        <ShedWidgetSlot
          widgetKey="activity_feed"
          title="Studio Patch & Depot Activity"
          shedWidgets={view.shed_widgets}
        >
          <ul className="space-y-2 text-xs text-slate-300">
            {(view.activity_feed ?? []).map((act) => (
              <li key={act.id} className="rounded border border-slate-800 bg-slate-950/60 p-2">
                <span className="mr-2 rounded bg-cyan-500/15 px-1.5 py-0.5 font-mono text-[10px] uppercase text-cyan-300">
                  {act.kind ?? "update"}
                </span>
                {act.summary}
              </li>
            ))}
          </ul>
        </ShedWidgetSlot>

        <ShedWidgetSlot
          widgetKey="recommendations"
          title="Recommended Similar Titles"
          shedWidgets={view.shed_widgets}
        >
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {(view.recommendations ?? []).map((rec) => (
              <Link
                key={rec.slug}
                to={`/games/${rec.slug}`}
                className="rounded border border-slate-800 bg-slate-950/60 p-2.5 text-xs hover:border-cyan-500/40"
              >
                <div className="font-semibold text-slate-100">{rec.title}</div>
                <div className="mt-1 font-mono text-cyan-300">
                  {formatMoney(rec.final_price_cents, rec.currency_code ?? currency)}
                </div>
              </Link>
            ))}
          </div>
        </ShedWidgetSlot>
      </div>
    </div>
  );
}
