import { AlertCircle, CheckCircle2, Info } from "lucide-react";
import { MAP_ROUTE_META, ROUTE_PROFILE_ORDER } from "@/lib/constants";
import { confidenceBadgeMeta, formatDistance, formatEta } from "@/lib/format";
import type { CrimeStatus, RankedRoute, RouteDisplayKey, RouteOption, RouteProfiles } from "@/types/api";

interface RouteComparisonCardsProps {
  routes: RouteProfiles | null;
  activeProfile: RouteDisplayKey;
  ranked?: RankedRoute[];
  crimeStatus?: CrimeStatus;
  crimeSource?: string | null;
  crimeAsOf?: string | null;
  loading: boolean;
  error: string | null;
  onSelectProfile: (profile: RouteDisplayKey) => void;
}

function SingleRouteCard({
  route,
  ranked,
  rank,
  isActive,
  onSelect,
}: {
  route: RouteOption;
  ranked?: RankedRoute;
  rank?: number;
  isActive: boolean;
  onSelect: () => void;
}) {
  const routeId = ranked?.route_id ?? route.profile;
  const meta = MAP_ROUTE_META[routeId];
  const confidence = confidenceBadgeMeta(route.data_confidence);

  return (
    <article
      data-testid={`route-card-${routeId}`}
      className={`rounded-xl border transition ${
        isActive
          ? `${meta.ringClass} bg-slate-900`
          : "border-slate-800 bg-slate-900/65 hover:border-slate-700"
      }`}
    >
      <button
        type="button"
        aria-pressed={isActive}
        onClick={onSelect}
        className="w-full p-3.5 text-left"
      >
        <div className="flex items-start justify-between gap-2">
          <div className="flex items-center gap-2">
            <span
              className="h-3 w-3 shrink-0 rounded-full"
              style={{ backgroundColor: meta.color }}
              aria-hidden="true"
            />
            <div>
              <h3 className="text-sm font-semibold text-white">{rank ? `${rank}. ` : ""}{ranked && routeId === "fastest" ? "Shortest" : meta.label}</h3>
              <p className="text-[11px] text-slate-400">
                {ranked && ranked.extra_distance_m > 0
                  ? `+${formatDistance(ranked.extra_distance_m)} · +${formatEta(ranked.extra_time_min)} · ${ranked.detour_pct}% longer`
                  : meta.shortDesc}
              </p>
            </div>
          </div>
          {isActive && (
            <span
              className={`inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-semibold ${meta.badgeClass}`}
            >
              <CheckCircle2 className="h-3 w-3" aria-hidden="true" />
              Active
            </span>
          )}
        </div>

        <div className="mt-3 grid grid-cols-3 gap-2 rounded-lg border border-slate-800 bg-slate-950/70 p-2 text-xs">
          <div>
            <span className="block text-[10px] uppercase tracking-wide text-slate-400">
              Distance
            </span>
            <span className="font-semibold text-white">
              {formatDistance(route.distance_m)}
            </span>
          </div>
          <div>
            <span className="block text-[10px] uppercase tracking-wide text-slate-400">
              ETA
            </span>
            <span className="font-semibold text-white">
              {formatEta(route.estimated_time_min)}
            </span>
          </div>
          <div>
            <span className="block text-[10px] uppercase tracking-wide text-slate-400">
              {ranked ? "Safety Index" : "Cost Score"}
            </span>
            <span className="font-semibold text-white">
              {ranked ? (ranked.safety_index === null ? "Limited data" : `${ranked.safety_index}/100`) : route.route_cost.toFixed(1)}
            </span>
          </div>
        </div>

        {ranked?.detour_reason && (
          <p className="mt-2 text-xs text-amber-200">Nighttime detour · {ranked.detour_reason}</p>
        )}

        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
          <span
            className={`rounded-full border px-2 py-0.5 text-[11px] font-medium ${confidence.className}`}
          >
            {ranked ? `Lighting and sidewalk evidence ${Math.round(ranked.evidence_coverage * 100)}%` : confidence.label}
          </span>
          <span className="rounded-full border border-slate-700 bg-slate-950/70 px-2 py-0.5 text-[11px] text-slate-300">
            Lit {Math.round(route.summary.lit_true_pct)}%{ranked ? ` · Unknown ${Math.round(route.summary.lit_unknown_pct)}%` : ""}
          </span>
          <span className="rounded-full border border-slate-700 bg-slate-950/70 px-2 py-0.5 text-[11px] text-slate-300">
            Sidewalk {Math.round(route.summary.sidewalk_true_pct)}%
          </span>
          {route.active_reports.length > 0 && (
            <span className="rounded-full border border-rose-500/40 bg-rose-500/15 px-2 py-0.5 text-[11px] text-rose-200">
              {route.active_reports.length} report{route.active_reports.length === 1 ? "" : "s"}
            </span>
          )}
        </div>

        {!ranked && route.reasons.length > 0 && (
          <ul className="mt-2.5 space-y-1 border-t border-slate-800/80 pt-2 text-[11px] leading-relaxed text-slate-300">
            {route.reasons.map((reason, idx) => (
              <li key={idx} className="flex items-start gap-1.5">
                <Info className="mt-0.5 h-3 w-3 shrink-0 text-slate-400" aria-hidden="true" />
                <span>{reason}</span>
              </li>
            ))}
          </ul>
        )}
      </button>
    </article>
  );
}

export function RouteComparisonCards({
  routes,
  ranked,
  crimeStatus,
  crimeSource,
  crimeAsOf,
  activeProfile,
  loading,
  error,
  onSelectProfile,
}: RouteComparisonCardsProps) {
  return (
    <section aria-label="Route comparison" className="space-y-2.5">
      <div className="flex items-center justify-between">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
          Route Comparison
        </h2>
        {loading && <span className="text-xs text-teal-300">Calculating routes…</span>}
      </div>

      {error && (
        <div
          role="alert"
          className="flex items-start gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-200"
        >
          <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
          <span>{error}</span>
        </div>
      )}

      {!routes && !loading && !error && (
        <div className="rounded-xl border border-dashed border-slate-700 bg-slate-900/50 p-4 text-xs text-slate-400">
          Select an Origin and Destination on the map (or choose a Demo Route Preset) to compare{" "}
          <strong className="text-slate-200">Balanced</strong>,{" "}
          <strong className="text-slate-200">Fastest</strong>, and{" "}
          <strong className="text-slate-200">Infrastructure Preferred</strong> pedestrian routes.
        </div>
      )}

      {ranked && (
        <div className="space-y-2.5">
          {crimeStatus === "unavailable" && <p className="text-xs text-slate-400">Night crime data unavailable</p>}
          {crimeStatus === "limited" && <p className="text-xs text-slate-400">Limited night crime coverage for this trip</p>}
          {crimeSource && crimeAsOf && (
            <p className="text-xs text-slate-400">{crimeSource} · Reported incidents through {crimeAsOf}</p>
          )}
          {ranked.filter((item) => item.safety_index !== null).length < 2 && (
            <p className="text-xs text-slate-400">Ordered by distance · Limited safety data for comparison</p>
          )}
          {ranked.map((item, index) => (
            <SingleRouteCard
              key={item.route_id}
              route={item.route}
              ranked={item}
              rank={index + 1}
              isActive={activeProfile === item.route_id}
              onSelect={() => onSelectProfile(item.route_id)}
            />
          ))}
        </div>
      )}
      {routes && !ranked && (
        <div className="space-y-2.5">
          {ROUTE_PROFILE_ORDER.map((key) => (
            <SingleRouteCard
              key={key}
              route={routes[key]}
              isActive={activeProfile === key}
              onSelect={() => onSelectProfile(key)}
            />
          ))}
        </div>
      )}
    </section>
  );
}
