import { Link } from "react-router-dom";
import { Check, Library, ShoppingCart } from "lucide-react";
import { formatMoney, type GameSummary } from "../../api/types";
import { ProceduralCover } from "./ProceduralCover";

export function GameCard({
  game,
  inCart,
  isOwned = false,
  onAddToCart,
}: {
  game: GameSummary;
  inCart: boolean;
  isOwned?: boolean;
  onAddToCart: (game: GameSummary) => void;
}) {
  const discount = game.price?.discount_percent ?? 0;
  const currency = game.price?.currency_code ?? "EUR";
  const baseCents = game.price?.base_price_cents ?? 0;
  const finalCents = game.price?.final_price_cents ?? baseCents;

  return (
    <article className="flex flex-col justify-between overflow-hidden rounded-lg border border-slate-800 bg-slate-900/70 transition hover:border-cyan-500/40">
      <div>
        <Link to={`/games/${game.slug}`} className="block">
          <ProceduralCover
            seed={game.cover_seed ?? game.slug}
            title={game.title}
            studio={game.studio?.display_name}
          />
        </Link>

        <div className="space-y-2 p-4">
          <div className="flex flex-wrap gap-1.5">
            {(game.genres ?? []).map((genre) => (
              <span
                key={genre}
                className="rounded bg-slate-800 px-2 py-0.5 text-[11px] font-medium text-slate-300"
              >
                {genre}
              </span>
            ))}
          </div>

          <Link
            to={`/games/${game.slug}`}
            className="block text-base font-semibold text-slate-100 hover:text-cyan-300"
          >
            {game.title}
          </Link>
          <p className="line-clamp-2 text-xs text-slate-400">{game.tagline}</p>
        </div>
      </div>

      <div className="flex items-center justify-between border-t border-slate-800/80 bg-slate-950/50 px-4 py-3">
        <div className="flex items-center gap-2 font-mono">
          {discount > 0 && (
            <span className="rounded bg-emerald-500/20 px-1.5 py-0.5 text-xs font-bold text-emerald-300">
              -{discount}%
            </span>
          )}
          <div className="flex flex-col">
            {discount > 0 && (
              <span className="text-[11px] text-slate-500 line-through">
                {formatMoney(baseCents, currency)}
              </span>
            )}
            <span className="text-sm font-semibold text-white">
              {formatMoney(finalCents, currency)}
            </span>
          </div>
        </div>

        {isOwned ? (
          <Link
            to="/library"
            className="inline-flex items-center gap-1.5 rounded border border-cyan-500/40 bg-cyan-500/15 px-3 py-1.5 text-xs font-semibold text-cyan-200 hover:bg-cyan-500/25"
          >
            <Library className="h-3.5 w-3.5" />
            In Library
          </Link>
        ) : (
          <button
            type="button"
            onClick={() => onAddToCart(game)}
            disabled={inCart}
            className={`inline-flex items-center gap-1.5 rounded px-3 py-1.5 text-xs font-semibold transition ${
              inCart
                ? "border border-emerald-500/40 bg-emerald-500/15 text-emerald-300"
                : "bg-cyan-500 text-slate-950 hover:bg-cyan-400"
            }`}
          >
            {inCart ? (
              <>
                <Check className="h-3.5 w-3.5" />
                In Cart
              </>
            ) : (
              <>
                <ShoppingCart className="h-3.5 w-3.5" />
                Add
              </>
            )}
          </button>
        )}
      </div>
    </article>
  );
}
