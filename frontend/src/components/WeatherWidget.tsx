import { CloudRain, Thermometer, Wind } from "lucide-react";
import type { ExposureLevel, WeatherResponse } from "@/types/api";

interface WeatherWidgetProps {
  weather: WeatherResponse | null;
  loading: boolean;
  error: string | null;
}

const EXPOSURE_BADGE: Record<ExposureLevel, { label: string; className: string }> = {
  low: {
    label: "Low Exposure",
    className: "bg-emerald-500/15 text-emerald-300 border-emerald-400/35",
  },
  moderate: {
    label: "Moderate Exposure",
    className: "bg-amber-500/15 text-amber-200 border-amber-400/35",
  },
  high: {
    label: "High Exposure",
    className: "bg-rose-500/15 text-rose-200 border-rose-400/35",
  },
  unknown: {
    label: "Exposure Unknown",
    className: "bg-slate-700/60 text-slate-300 border-slate-500/40",
  },
};

export function WeatherWidget({ weather, loading, error }: WeatherWidgetProps) {
  if (loading && !weather) {
    return (
      <section
        aria-label="Current weather"
        className="rounded-xl border border-slate-800 bg-slate-900/80 p-3.5"
      >
        <p className="text-xs font-medium text-slate-400">Loading Madhapur weather…</p>
      </section>
    );
  }

  if (error && !weather) {
    return (
      <section
        aria-label="Current weather"
        className="rounded-xl border border-slate-800 bg-slate-900/80 p-3.5"
      >
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
            Area Weather
          </h2>
          <span className="rounded-full border border-slate-600/50 bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300">
            Unavailable
          </span>
        </div>
        <p className="mt-1.5 text-xs text-slate-400">{error}</p>
      </section>
    );
  }

  const level: ExposureLevel = weather?.exposure_level ?? "unknown";
  const badge = EXPOSURE_BADGE[level];

  return (
    <section
      aria-label="Current weather"
      className="rounded-xl border border-slate-800 bg-slate-900/80 p-3.5"
    >
      <div className="flex items-center justify-between gap-2">
        <div>
          <h2 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
            Area Weather
          </h2>
          <p className="text-xs text-slate-400">
            {weather?.description ?? "Weather data unavailable"}
            {weather?.status ? ` · ${weather.status}` : ""}
          </p>
        </div>
        <span
          className={`rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${badge.className}`}
        >
          {badge.label}
        </span>
      </div>

      {weather?.available ? (
        <div className="mt-3 grid grid-cols-3 gap-2 text-xs">
          <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-2">
            <div className="flex items-center gap-1 text-slate-400">
              <Thermometer className="h-3.5 w-3.5 text-amber-400" aria-hidden="true" />
              <span>Temp</span>
            </div>
            <p className="mt-1 font-semibold text-white">
              {weather.temperature_c != null ? `${weather.temperature_c.toFixed(1)} °C` : "—"}
            </p>
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-2">
            <div className="flex items-center gap-1 text-slate-400">
              <Wind className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
              <span>Wind</span>
            </div>
            <p className="mt-1 font-semibold text-white">
              {weather.wind_speed_kmh != null
                ? `${weather.wind_speed_kmh.toFixed(1)} km/h`
                : "—"}
            </p>
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-950/70 p-2">
            <div className="flex items-center gap-1 text-slate-400">
              <CloudRain className="h-3.5 w-3.5 text-teal-400" aria-hidden="true" />
              <span>Rain</span>
            </div>
            <p className="mt-1 font-semibold text-white">
              {weather.precipitation_mm != null
                ? `${weather.precipitation_mm.toFixed(1)} mm`
                : "—"}
            </p>
          </div>
        </div>
      ) : (
        <p className="mt-2 text-xs text-slate-400">
          Live weather measurements are currently unavailable. Routing uses neutral weather cost.
        </p>
      )}
    </section>
  );
}
