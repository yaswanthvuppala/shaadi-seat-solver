import { PlaceSearchField } from "@/components/PlaceSearchField";
import { ArrowUpDown, Building2, CloudSun, Flag, Lightbulb, MapPin, MessageSquareWarning, RotateCcw } from "lucide-react";
import {
  DEMO_LOCATIONS,
  DEMO_PRESET_PAIRS,
  ROUTE_PROFILE_META,
  ROUTE_PROFILE_ORDER,
} from "@/lib/constants";
import { formatCoord } from "@/lib/format";
import type { Coordinate, PlaceMatch, RouteDisplayKey, RouteProfileKey } from "@/types/api";

export type MapInteractionMode = "origin" | "destination" | "report";

interface RouteControlsProps {
  origin: Coordinate | null;
  destination: Coordinate | null;
  interactionMode: MapInteractionMode;
  activeProfile: RouteDisplayKey;
  cityId: string;
  searchAvailable: boolean;
  originLabel: string | null;
  destinationLabel: string | null;
  nightWalk: boolean;
  showProfiles: boolean;
  avoidPoorLighting: boolean;
  weatherAware: boolean;
  showFacilities: boolean;
  showReports: boolean;
  facilitiesCount: number;
  reportsCount: number;
  onChangeMode: (mode: MapInteractionMode) => void;
  onSelectPlace: (point: "origin" | "destination", match: PlaceMatch) => void;
  onToggleNightWalk: (checked: boolean) => void;
  onSelectPresetPair: (origin: Coordinate, destination: Coordinate) => void;
  onSelectOriginLandmark: (coord: Coordinate) => void;
  onSelectDestinationLandmark: (coord: Coordinate) => void;
  onSwapEndpoints: () => void;
  onClearEndpoints: () => void;
  onSelectProfile: (profile: RouteProfileKey) => void;
  onToggleAvoidPoorLighting: (checked: boolean) => void;
  onToggleWeatherAware: (checked: boolean) => void;
  onToggleFacilities: (checked: boolean) => void;
  onToggleReports: (checked: boolean) => void;
}

export function RouteControls({
  origin,
  destination,
  interactionMode,
  activeProfile,
  cityId,
  searchAvailable,
  originLabel,
  destinationLabel,
  nightWalk,
  showProfiles,
  avoidPoorLighting,
  weatherAware,
  showFacilities,
  showReports,
  facilitiesCount,
  reportsCount,
  onChangeMode,
  onSelectPlace,
  onToggleNightWalk,
  onSelectPresetPair,
  onSelectOriginLandmark,
  onSelectDestinationLandmark,
  onSwapEndpoints,
  onClearEndpoints,
  onSelectProfile,
  onToggleAvoidPoorLighting,
  onToggleWeatherAware,
  onToggleFacilities,
  onToggleReports,
}: RouteControlsProps) {
  const handlePresetChange = (presetId: string) => {
    const pair = DEMO_PRESET_PAIRS.find((item) => item.id === presetId);
    if (!pair) return;
    const orig = DEMO_LOCATIONS.find((loc) => loc.id === pair.originId);
    const dest = DEMO_LOCATIONS.find((loc) => loc.id === pair.destinationId);
    if (orig && dest) {
      onSelectPresetPair(orig.coord, dest.coord);
    }
  };

  return (
    <div className="space-y-4">
      {/* Click-on-map mode & Demo preset selector */}
      <section className="rounded-xl border border-slate-800 bg-slate-900/80 p-3.5">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
            Trip Points
          </h2>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={onSwapEndpoints}
              disabled={!origin || !destination}
              title="Swap origin and destination"
              className="inline-flex items-center gap-1 rounded-md border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] font-medium text-slate-200 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <ArrowUpDown className="h-3 w-3" aria-hidden="true" />
              Swap
            </button>
            <button
              type="button"
              onClick={onClearEndpoints}
              disabled={!origin && !destination}
              title="Clear route points"
              className="inline-flex items-center gap-1 rounded-md border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] font-medium text-slate-200 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <RotateCcw className="h-3 w-3" aria-hidden="true" />
              Clear
            </button>
          </div>
        </div>

        <div className="mt-2.5 grid grid-cols-3 gap-1.5" role="group" aria-label="Map click mode">
          <button
            type="button"
            aria-pressed={interactionMode === "origin"}
            onClick={() => onChangeMode("origin")}
            className={`flex items-center justify-center gap-1 rounded-lg border px-2 py-1.5 text-xs font-medium transition ${
              interactionMode === "origin"
                ? "border-emerald-400 bg-emerald-500/20 text-emerald-200"
                : "border-slate-700 bg-slate-950/70 text-slate-300 hover:border-slate-600"
            }`}
          >
            <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
            Origin
          </button>
          <button
            type="button"
            aria-pressed={interactionMode === "destination"}
            onClick={() => onChangeMode("destination")}
            className={`flex items-center justify-center gap-1 rounded-lg border px-2 py-1.5 text-xs font-medium transition ${
              interactionMode === "destination"
                ? "border-rose-400 bg-rose-500/20 text-rose-200"
                : "border-slate-700 bg-slate-950/70 text-slate-300 hover:border-slate-600"
            }`}
          >
            <Flag className="h-3.5 w-3.5" aria-hidden="true" />
            Dest
          </button>
          <button
            type="button"
            aria-pressed={interactionMode === "report"}
            onClick={() => onChangeMode("report")}
            className={`flex items-center justify-center gap-1 rounded-lg border px-2 py-1.5 text-xs font-medium transition ${
              interactionMode === "report"
                ? "border-amber-400 bg-amber-500/20 text-amber-200"
                : "border-slate-700 bg-slate-950/70 text-slate-300 hover:border-slate-600"
            }`}
          >
            <MessageSquareWarning className="h-3.5 w-3.5" aria-hidden="true" />
            Report Pin
          </button>
        </div>

        <p className="mt-2 text-[11px] text-slate-400">
          {interactionMode === "origin" && "Click the map within the coverage area to set Origin."}
          {interactionMode === "destination" &&
            "Click the map within the coverage area to set Destination."}
          {interactionMode === "report" &&
            "Click on the map where you observed a pedestrian hazard to open the report form."}
        </p>

        <div className="mt-2.5 space-y-1.5 text-xs">
          <div className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-1.5">
            <span className="font-medium text-emerald-300">A · Origin</span>
            <span className="font-mono text-[11px] text-slate-300">
              {origin ? originLabel ?? formatCoord(origin) : "Search or choose on map"}
            </span>
          </div>
          <div className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-1.5">
            <span className="font-medium text-rose-300">B · Destination</span>
            <span className="font-mono text-[11px] text-slate-300">
              {destination ? destinationLabel ?? formatCoord(destination) : "Search or choose on map"}
            </span>
          </div>
        </div>

        {searchAvailable ? (
          <div className="mt-3 space-y-2" key={cityId}>
            <PlaceSearchField cityId={cityId} label="Origin place" onSelect={(place) => onSelectPlace("origin", place)} />
            <PlaceSearchField cityId={cityId} label="Destination place" onSelect={(place) => onSelectPlace("destination", place)} />
            <a className="text-[10px] text-slate-400 underline" href="https://docs.aws.amazon.com/location/latest/developerguide/data-attribution.html" target="_blank" rel="noreferrer">Place search data attribution</a>
          </div>
        ) : (
          <p className="mt-3 text-xs text-slate-400">Online search is unavailable. Choose trip points on the map.</p>
        )}

        {cityId === "madhapur" && <div className="mt-3 space-y-2">
          <label className="block text-[11px] font-medium text-slate-400">
            Demo Route Presets
            <select
              aria-label="Demo Route Presets"
              defaultValue=""
              onChange={(e) => handlePresetChange(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-100 focus:border-teal-400 focus:outline-none"
            >
              <option value="" disabled>
                Choose a Madhapur demo trip…
              </option>
              {DEMO_PRESET_PAIRS.map((pair) => (
                <option key={pair.id} value={pair.id}>
                  {pair.label}
                </option>
              ))}
            </select>
          </label>

          <div className="grid grid-cols-2 gap-2">
            <label className="block text-[11px] text-slate-400">
              Origin Landmark
              <select
                aria-label="Origin Landmark"
                defaultValue=""
                onChange={(e) => {
                  const found = DEMO_LOCATIONS.find((item) => item.id === e.target.value);
                  if (found) onSelectOriginLandmark(found.coord);
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-slate-100 focus:border-teal-400 focus:outline-none"
              >
                <option value="" disabled>
                  Select landmark…
                </option>
                {DEMO_LOCATIONS.map((loc) => (
                  <option key={loc.id} value={loc.id}>
                    {loc.label}
                  </option>
                ))}
              </select>
            </label>
            <label className="block text-[11px] text-slate-400">
              Dest Landmark
              <select
                aria-label="Destination Landmark"
                defaultValue=""
                onChange={(e) => {
                  const found = DEMO_LOCATIONS.find((item) => item.id === e.target.value);
                  if (found) onSelectDestinationLandmark(found.coord);
                }}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-slate-100 focus:border-teal-400 focus:outline-none"
              >
                <option value="" disabled>
                  Select landmark…
                </option>
                {DEMO_LOCATIONS.map((loc) => (
                  <option key={loc.id} value={loc.id}>
                    {loc.label}
                  </option>
                ))}
              </select>
            </label>
          </div>
        </div>}
      </section>

      {/* Route Preference Profile & Dynamic Toggles */}
      <section className="rounded-xl border border-slate-800 bg-slate-900/80 p-3.5">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
          Route Preferences
        </h2>

        <label className="mt-2.5 flex items-center justify-between rounded-lg border border-slate-800 px-2.5 py-2 text-xs">
          <span className="font-medium">Night walk</span>
          <input type="checkbox" checked={nightWalk} onChange={(event) => onToggleNightWalk(event.target.checked)} className="accent-teal-400" />
        </label>

        {showProfiles && <div className="mt-2.5 grid grid-cols-3 gap-1.5" role="group" aria-label="Route profile">
          {ROUTE_PROFILE_ORDER.map((profileKey) => {
            const meta = ROUTE_PROFILE_META[profileKey];
            const selected = activeProfile === profileKey;
            return (
              <button
                key={profileKey}
                type="button"
                aria-pressed={selected}
                onClick={() => onSelectProfile(profileKey)}
                className={`rounded-lg border px-2 py-1.5 text-center text-[11px] font-medium transition ${
                  selected
                    ? `${meta.ringClass} bg-slate-800 text-white`
                    : "border-slate-700 bg-slate-950/70 text-slate-300 hover:border-slate-600"
                }`}
              >
                <span
                  className="mr-1 inline-block h-2 w-2 rounded-full"
                  style={{ backgroundColor: meta.color }}
                  aria-hidden="true"
                />
                {meta.label === "Infrastructure Preferred" ? "Infra Pref." : meta.label}
              </button>
            );
          })}
        </div>}

        <div className="mt-3 space-y-2">
          <label className="flex cursor-pointer items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 text-xs">
            <span className="flex items-center gap-2 text-slate-200">
              <Lightbulb className="h-3.5 w-3.5 text-amber-400" aria-hidden="true" />
              Avoid Poor Lighting
            </span>
            <input
              type="checkbox"
              aria-label="Avoid Poor Lighting"
              checked={avoidPoorLighting}
              onChange={(e) => onToggleAvoidPoorLighting(e.target.checked)}
              className="h-4 w-4 accent-teal-500"
            />
          </label>

          <label className="flex cursor-pointer items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 text-xs">
            <span className="flex items-center gap-2 text-slate-200">
              <CloudSun className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
              Weather Aware
            </span>
            <input
              type="checkbox"
              aria-label="Weather Aware"
              checked={weatherAware}
              onChange={(e) => onToggleWeatherAware(e.target.checked)}
              className="h-4 w-4 accent-teal-500"
            />
          </label>
        </div>
      </section>

      {/* Map Overlays */}
      <section className="rounded-xl border border-slate-800 bg-slate-900/80 p-3.5">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-slate-300">
          Map Layers
        </h2>
        <div className="mt-2.5 grid grid-cols-2 gap-2">
          <label className="flex cursor-pointer items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-2 text-xs">
            <span className="flex items-center gap-1.5 text-slate-200">
              <Building2 className="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
              <span>Facilities ({facilitiesCount})</span>
            </span>
            <input
              type="checkbox"
              aria-label="Support Facilities Layer"
              checked={showFacilities}
              onChange={(e) => onToggleFacilities(e.target.checked)}
              className="h-4 w-4 accent-emerald-500"
            />
          </label>
          <label className="flex cursor-pointer items-center justify-between rounded-lg border border-slate-800 bg-slate-950/70 px-2.5 py-2 text-xs">
            <span className="flex items-center gap-1.5 text-slate-200">
              <MessageSquareWarning className="h-3.5 w-3.5 text-rose-400" aria-hidden="true" />
              <span>Reports ({reportsCount})</span>
            </span>
            <input
              type="checkbox"
              aria-label="Community Reports Layer"
              checked={showReports}
              onChange={(e) => onToggleReports(e.target.checked)}
              className="h-4 w-4 accent-rose-500"
            />
          </label>
        </div>
      </section>
    </div>
  );
}
