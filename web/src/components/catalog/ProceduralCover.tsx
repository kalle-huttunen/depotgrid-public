import { useId } from "react";

function hashSeed(seed: string): number {
  let h = 2166136261;
  for (let i = 0; i < seed.length; i++) {
    h ^= seed.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

const PALETTES: { bgA: string; bgB: string; accent: string; ring: string }[] = [
  { bgA: "#042f2e", bgB: "#0f172a", accent: "#2dd4bf", ring: "#38bdf8" },
  { bgA: "#3b1508", bgB: "#111827", accent: "#f59e0b", ring: "#fb7185" },
  { bgA: "#0c1e4a", bgB: "#090d16", accent: "#60a5fa", ring: "#a78bfa" },
  { bgA: "#083344", bgB: "#0f172a", accent: "#22d3ee", ring: "#818cf8" },
  { bgA: "#064e3b", bgB: "#091318", accent: "#34d399", ring: "#2dd4bf" },
  { bgA: "#431407", bgB: "#18181b", accent: "#fb923c", ring: "#facc15" },
  { bgA: "#1e1b4b", bgB: "#090d16", accent: "#818cf8", ring: "#38bdf8" },
  { bgA: "#1e293b", bgB: "#020617", accent: "#94a3b8", ring: "#22d3ee" },
];

export function ProceduralCover({
  seed,
  title,
  studio,
  className = "h-44 w-full",
}: {
  seed: string;
  title: string;
  studio?: string;
  className?: string;
}) {
  const uid = useId().replace(/:/g, "");
  const h = hashSeed(seed || title);
  const pal = PALETTES[h % PALETTES.length] ?? PALETTES[0]!;
  const gradId = `grad-${uid}-${h.toString(16)}`;
  const orbitR = 38 + (h % 34);
  const ridgeY = 112 + ((h >> 4) % 28);
  const barX = 24 + ((h >> 8) % 90);
  const depotTag = `DEPOT // ${(seed || "FASTCDC").toUpperCase()}`;

  return (
    <svg
      viewBox="0 0 360 180"
      role="img"
      aria-label={`${title} procedural artwork`}
      className={`select-none overflow-hidden rounded-t-lg ${className}`}
    >
      <defs>
        <linearGradient id={gradId} x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" stopColor={pal.bgA} />
          <stop offset="100%" stopColor={pal.bgB} />
        </linearGradient>
      </defs>

      <rect width="360" height="180" fill={`url(#${gradId})`} />

      <g stroke={pal.ring} strokeOpacity="0.22" strokeWidth="1">
        <line x1="0" y1="45" x2="360" y2="45" />
        <line x1="0" y1="90" x2="360" y2="90" />
        <line x1="0" y1="135" x2="360" y2="135" />
        <line x1="90" y1="0" x2="90" y2="180" />
        <line x1="180" y1="0" x2="180" y2="180" />
        <line x1="270" y1="0" x2="270" y2="180" />
      </g>

      <circle
        cx="275"
        cy="74"
        r={orbitR}
        fill="none"
        stroke={pal.accent}
        strokeOpacity="0.55"
        strokeWidth="2"
      />
      <circle
        cx="275"
        cy="74"
        r={Math.max(12, orbitR - 18)}
        fill="none"
        stroke={pal.ring}
        strokeDasharray="6 4"
        strokeOpacity="0.65"
        strokeWidth="1.5"
      />

      <polygon
        points={`0,180 0,${ridgeY} ${barX},${ridgeY - 26} 210,${ridgeY + 10} 360,${ridgeY - 18} 360,180`}
        fill="#020617"
        fillOpacity="0.58"
      />

      <rect x="18" y="18" width="68" height="4" rx="2" fill={pal.accent} />
      <text
        x="18"
        y="38"
        fill="#cbd5e1"
        fontSize="10"
        fontFamily="monospace"
        letterSpacing="1.4"
      >
        {(studio ?? "DEPOTGRID STUDIO").toUpperCase()}
      </text>
      <text
        x="18"
        y="160"
        fill={pal.accent}
        fillOpacity="0.88"
        fontSize="10.5"
        fontFamily="monospace"
        letterSpacing="1.6"
      >
        {depotTag}
      </text>
    </svg>
  );
}
