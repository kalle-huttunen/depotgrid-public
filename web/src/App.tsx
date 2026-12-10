import { useState } from "react";
import { BrowserRouter, Link, NavLink, Route, Routes } from "react-router-dom";
import { Boxes, Library, Plus, ShoppingBag, ShoppingCart, Wallet } from "lucide-react";
import { TelemetryProvider, useTelemetry } from "./api/telemetry";
import { formatMoney } from "./api/types";
import { PlatformTelemetryBar } from "./components/telemetry/PlatformTelemetryBar";
import { StorefrontPage } from "./pages/StorefrontPage";
import { GameDetailPage } from "./pages/GameDetailPage";
import { CheckoutPage } from "./pages/CheckoutPage";
import { LibraryPage } from "./pages/LibraryPage";

const REGIONS = ["EU", "US", "GB"];

function NotFoundPage() {
  return (
    <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-8 text-center">
      <h1 className="text-xl font-bold text-white">Route Not Found</h1>
      <p className="mt-2 text-sm text-slate-400">
        The requested storefront path does not match an active catalog or depot route.
      </p>
      <Link
        to="/"
        className="mt-4 inline-flex items-center gap-1.5 rounded bg-cyan-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-cyan-400"
      >
        Return to Storefront
      </Link>
    </div>
  );
}

function AppShell() {
  const { region, setRegion, wallet, topUpWallet, cart } = useTelemetry();
  const [toppingUp, setToppingUp] = useState(false);

  async function handleTopUp() {
    setToppingUp(true);
    try {
      await topUpWallet();
    } finally {
      setToppingUp(false);
    }
  }

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100">
      <header className="border-b border-slate-800 bg-slate-950">
        <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-4 px-4 py-3">
          <div className="flex items-center gap-6">
            <Link to="/" className="flex items-center gap-2 text-lg font-bold tracking-tight text-white">
              <Boxes className="h-6 w-6 text-cyan-400" />
              DEPOTGRID
            </Link>

            <nav className="flex items-center gap-1 text-sm font-medium">
              <NavLink
                to="/"
                end
                className={({ isActive }) =>
                  `inline-flex items-center gap-1.5 rounded px-3 py-1.5 ${
                    isActive ? "bg-slate-800 text-cyan-300" : "text-slate-300 hover:text-white"
                  }`
                }
              >
                <ShoppingBag className="h-4 w-4" />
                Storefront
              </NavLink>

              <NavLink
                to="/library"
                className={({ isActive }) =>
                  `inline-flex items-center gap-1.5 rounded px-3 py-1.5 ${
                    isActive ? "bg-slate-800 text-cyan-300" : "text-slate-300 hover:text-white"
                  }`
                }
              >
                <Library className="h-4 w-4" />
                Library
              </NavLink>
            </nav>
          </div>

          <div className="flex items-center gap-3 text-xs">
            <select
              aria-label="Pricing region"
              value={region}
              onChange={(e) => setRegion(e.target.value)}
              className="rounded border border-slate-800 bg-slate-900 px-2.5 py-1.5 font-mono text-slate-200"
            >
              {REGIONS.map((r) => (
                <option key={r} value={r}>
                  Region: {r}
                </option>
              ))}
            </select>

            <div className="inline-flex items-center gap-2 rounded border border-slate-800 bg-slate-900 px-2.5 py-1 font-mono text-slate-200">
              <Wallet className="h-3.5 w-3.5 text-emerald-400" />
              <span>
                {wallet
                  ? formatMoney(wallet.balance_cents, wallet.currency_code ?? "EUR")
                  : "Wallet ···"}
              </span>
              <button
                type="button"
                data-testid="wallet-topup-button"
                disabled={toppingUp}
                onClick={() => void handleTopUp()}
                title="Credit +50.00 to demo wallet ledger"
                className="inline-flex items-center gap-0.5 rounded border border-emerald-500/40 bg-emerald-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-emerald-300 hover:bg-emerald-500/25 disabled:opacity-50"
              >
                <Plus className="h-3 w-3" />
                50
              </button>
            </div>

            <Link
              to="/checkout"
              data-testid="nav-cart-link"
              className="inline-flex items-center gap-1.5 rounded bg-cyan-500 px-3 py-1.5 font-semibold text-slate-950 hover:bg-cyan-400"
            >
              <ShoppingCart className="h-3.5 w-3.5" />
              Cart ({cart.length})
            </Link>
          </div>
        </div>
      </header>

      <PlatformTelemetryBar />

      <main className="mx-auto max-w-7xl px-4 py-6">
        <Routes>
          <Route path="/" element={<StorefrontPage />} />
          <Route path="/games/:slug" element={<GameDetailPage />} />
          <Route path="/checkout" element={<CheckoutPage />} />
          <Route path="/library" element={<LibraryPage />} />
          <Route path="*" element={<NotFoundPage />} />
        </Routes>
      </main>
    </div>
  );
}

export function App() {
  return (
    <BrowserRouter>
      <TelemetryProvider>
        <AppShell />
      </TelemetryProvider>
    </BrowserRouter>
  );
}
