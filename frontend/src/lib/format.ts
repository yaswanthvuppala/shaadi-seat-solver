import type { Coordinate } from "@/types/api";

export function formatDistance(distanceM: number): string {
  if (!Number.isFinite(distanceM)) return "—";
  if (distanceM >= 1000) {
    return `${(distanceM / 1000).toFixed(2)} km`;
  }
  return `${Math.round(distanceM)} m`;
}

export function formatEta(minutes: number): string {
  if (!Number.isFinite(minutes)) return "—";
  if (minutes < 1) {
    return "< 1 min";
  }
  return `${Math.round(minutes)} min`;
}

export function formatCoord(coord: Coordinate): string {
  return `${coord.lat.toFixed(5)}, ${coord.lng.toFixed(5)}`;
}

export function confidenceBadgeMeta(confidence: number): {
  label: string;
  pct: number;
  className: string;
} {
  const pct = Math.round(Math.max(0, Math.min(1, confidence)) * 100);
  if (pct >= 70) {
    return {
      label: `High confidence (${pct}%)`,
      pct,
      className: "bg-emerald-500/15 text-emerald-300 border-emerald-400/35",
    };
  }
  if (pct >= 40) {
    return {
      label: `Moderate confidence (${pct}%)`,
      pct,
      className: "bg-amber-500/15 text-amber-200 border-amber-400/35",
    };
  }
  return {
    label: `Low OSM coverage (${pct}%)`,
    pct,
    className: "bg-slate-700/60 text-slate-300 border-slate-500/40",
  };
}
