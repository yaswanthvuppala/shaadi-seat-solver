"use client";

import { useCallback, useEffect, useState } from "react";
import { Compass, MessageSquarePlus } from "lucide-react";
import { DisclaimerBanner } from "@/components/DisclaimerBanner";
import { ReportModal } from "@/components/ReportModal";
import { RouteComparisonCards } from "@/components/RouteComparisonCards";
import { RouteControls, type MapInteractionMode } from "@/components/RouteControls";
import { WarmRouteMap } from "@/components/WarmRouteMap";
import { WeatherWidget } from "@/components/WeatherWidget";
import {
  ApiError,
  createReport,
  fetchCoverage,
  fetchNearbyPlaces,
  fetchNearbyReports,
  fetchRoutes,
  fetchWeather,
} from "@/lib/api";
import {
  MADHAPUR_AREA,
  PLACES_NEARBY_RADIUS_M,
  REPORTS_NEARBY_RADIUS_M,
} from "@/lib/constants";
import type {
  Coordinate,
  CoverageResponse,
  NearbyFacility,
  NearbyReport,
  PlaceMatch,
  ReportInput,
  RouteDisplayKey,
  RouteResponse,
  WeatherResponse,
} from "@/types/api";

function isNightInIndia(): boolean {
  const indiaHour = new Date(Date.now() + 330 * 60_000).getUTCHours();
  return indiaHour >= 20 || indiaHour < 6;
}

export function WarmRouteWorkspace() {
  const [coverage, setCoverage] = useState<CoverageResponse | null>(null);
  const [cityId, setCityId] = useState(MADHAPUR_AREA.id);
  const city = coverage?.cities.find((area) => area.id === cityId) ?? MADHAPUR_AREA;
  const [originLabel, setOriginLabel] = useState<string | null>(null);
  const [destinationLabel, setDestinationLabel] = useState<string | null>(null);
  const [nightWalk, setNightWalk] = useState(isNightInIndia);
  const [origin, setOrigin] = useState<Coordinate | null>(null);
  const [destination, setDestination] = useState<Coordinate | null>(null);
  const [interactionMode, setInteractionMode] = useState<MapInteractionMode>("origin");

  const [activeProfile, setActiveProfile] = useState<RouteDisplayKey>("balanced");
  const [avoidPoorLighting, setAvoidPoorLighting] = useState<boolean>(false);
  const [weatherAware, setWeatherAware] = useState<boolean>(true);

  const [routeResponse, setRouteResponse] = useState<RouteResponse | null>(null);
  const [routesLoading, setRoutesLoading] = useState<boolean>(false);
  const [routesError, setRoutesError] = useState<string | null>(null);

  const [weather, setWeather] = useState<WeatherResponse | null>(null);
  const [weatherLoading, setWeatherLoading] = useState<boolean>(true);
  const [weatherError, setWeatherError] = useState<string | null>(null);

  const [showFacilities, setShowFacilities] = useState<boolean>(true);
  const [facilities, setFacilities] = useState<NearbyFacility[]>([]);

  const [showReports, setShowReports] = useState<boolean>(true);
  const [reports, setReports] = useState<NearbyReport[]>([]);

  const [reportModalOpen, setReportModalOpen] = useState<boolean>(false);
  const [reportCoord, setReportCoord] = useState<Coordinate | null>(null);
  const [reportSubmitting, setReportSubmitting] = useState<boolean>(false);
  const [reportError, setReportError] = useState<string | null>(null);

  const [routeRevision, setRouteRevision] = useState<number>(0);

  const center = origin && destination
    ? { lat: (origin.lat + destination.lat) / 2, lng: (origin.lng + destination.lng) / 2 }
    : origin ?? destination ?? city.center;
  const { lat: centerLat, lng: centerLng } = center;

  useEffect(() => {
    const controller = new AbortController();
    fetchCoverage(controller.signal)
      .then((data) => {
        if (!controller.signal.aborted) setCoverage(data);
      })
      .catch(() => {
        // The bundled demo remains usable if coverage lookup is unavailable.
      });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    setWeatherLoading(true);
    setWeather(null);
    setWeatherError(null);
    fetchWeather(centerLat, centerLng, controller.signal)
      .then((res) => {
        if (controller.signal.aborted) return;
        setWeather(res);
        setWeatherError(null);
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        setWeatherError(
          err instanceof Error ? err.message : "Unable to load area weather."
        );
      })
      .finally(() => {
        if (!controller.signal.aborted) setWeatherLoading(false);
      });

    return () => controller.abort();
  }, [centerLat, centerLng]);

  // Load nearby support facilities when enabled
  useEffect(() => {
    setFacilities([]);
    if (!showFacilities) return;
    const controller = new AbortController();
    fetchNearbyPlaces(centerLat, centerLng, PLACES_NEARBY_RADIUS_M, controller.signal, city.id)
      .then((res) => {
        if (!controller.signal.aborted) setFacilities(res.facilities);
      })
      .catch(() => {
        // Non-blocking overlay error
      });
    return () => controller.abort();
  }, [centerLat, centerLng, city.id, showFacilities]);

  useEffect(() => {
    setReports([]);
    if (!showReports) return;
    const controller = new AbortController();
    fetchNearbyReports(centerLat, centerLng, REPORTS_NEARBY_RADIUS_M, controller.signal)
      .then((res) => {
        if (!controller.signal.aborted) setReports(res.reports);
      })
      .catch(() => {
        // Reports are an optional map overlay.
      });
    return () => controller.abort();
  }, [centerLat, centerLng, showReports, routeRevision]);

  // Compute routes whenever endpoints or preferences change
  useEffect(() => {
    if (!origin || !destination) {
      setRouteResponse(null);
      setRoutesError(null);
      setRoutesLoading(false);
      return;
    }

    const controller = new AbortController();
    setRoutesLoading(true);
    setRouteResponse(null);
    setRoutesError(null);

    fetchRoutes(
      {
        origin,
        destination,
        preferences: {
          prefer_lit: avoidPoorLighting,
          weather_aware: weatherAware,
        },
        algorithm: "astar",
        city_id: city.id,
        night_walk: nightWalk,
      },
      controller.signal
    )
      .then((res) => {
        if (controller.signal.aborted) return;
        setRouteResponse(res);
        if (res.ranked_routes?.length) setActiveProfile(res.ranked_routes[0].route_id);
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        const msg =
          err instanceof ApiError
            ? err.detail
            : err instanceof Error
              ? err.message
              : "Failed to calculate pedestrian routes.";
        setRoutesError(msg);
      })
      .finally(() => {
        if (!controller.signal.aborted) setRoutesLoading(false);
      });

    return () => controller.abort();
  }, [origin, destination, avoidPoorLighting, weatherAware, city.id, nightWalk, routeRevision]);

  const selectEndpoint = useCallback((point: "origin" | "destination", coord: Coordinate, label: string | null = null) => {
    if (point === "origin") {
      setOrigin(coord);
      setOriginLabel(label);
      if (!destination) setInteractionMode("destination");
    } else {
      setDestination(coord);
      setDestinationLabel(label);
    }
  }, [destination]);

  const handleSelectPlace = useCallback((point: "origin" | "destination", place: PlaceMatch) => {
    selectEndpoint(point, { lat: place.lat, lng: place.lng }, place.name);
  }, [selectEndpoint]);

  const handleMapClick = useCallback(
    (coord: Coordinate) => {
      if (interactionMode === "report") {
        setReportCoord(coord);
        setReportError(null);
        setReportModalOpen(true);
        return;
      }

      selectEndpoint(interactionMode, coord);
    },
    [interactionMode, selectEndpoint]
  );

  const handleSelectPresetPair = useCallback((orig: Coordinate, dest: Coordinate) => {
    setOrigin(orig);
    setDestination(dest);
    setOriginLabel(null);
    setDestinationLabel(null);
  }, []);

  const handleSwapEndpoints = useCallback(() => {
    if (!origin || !destination) return;
    setOrigin(destination);
    setDestination(origin);
    setOriginLabel(destinationLabel);
    setDestinationLabel(originLabel);
  }, [origin, destination, originLabel, destinationLabel]);

  const handleClearEndpoints = useCallback(() => {
    setOrigin(null);
    setDestination(null);
    setOriginLabel(null);
    setDestinationLabel(null);
    setRouteResponse(null);
    setRoutesError(null);
    setInteractionMode("origin");
  }, []);

  function handleCityChange(nextCityId: string) {
    setCityId(nextCityId);
    handleClearEndpoints();
    setReportModalOpen(false);
    setReportCoord(null);
  }

  const handleOpenReportFlow = useCallback(() => {
    if (interactionMode !== "report") {
      setInteractionMode("report");
    }
    if (!reportCoord) {
      setReportCoord(origin ?? city.center);
    }
    setReportError(null);
    setReportModalOpen(true);
  }, [city.center, interactionMode, origin, reportCoord]);

  const handleReportSubmit = useCallback(
    async (payload: ReportInput) => {
      setReportSubmitting(true);
      setReportError(null);
      try {
        await createReport({ ...payload, city_id: city.id });
        setReportModalOpen(false);
        setInteractionMode("origin");
        setRouteRevision((previous) => previous + 1);
      } catch (err: unknown) {
        const msg =
          err instanceof ApiError
            ? err.detail
            : err instanceof Error
              ? err.message
              : "Unable to submit community report.";
        setReportError(msg);
      } finally {
        setReportSubmitting(false);
      }
    },
    [city.id]
  );

  return (
    <div className="flex h-dvh w-screen flex-col overflow-hidden bg-slate-950 text-slate-100 md:flex-row">
      {/* Side Panel */}
      <aside className="flex h-[52dvh] w-full shrink-0 flex-col border-b border-slate-800 bg-slate-950 md:h-full md:w-[430px] md:border-b-0 md:border-r">
        <header className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-teal-500/15 text-teal-300 ring-1 ring-teal-500/30">
              <Compass className="h-4 w-4" aria-hidden="true" />
            </div>
            <div>
              <h1 className="text-base font-semibold tracking-tight text-white">
                WarmRoute
              </h1>
              <p className="text-[11px] text-slate-400">
                {city.name} · Safety-aware walking
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={handleOpenReportFlow}
            className="inline-flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-2.5 py-1.5 text-xs font-medium text-amber-200 transition hover:bg-amber-500/25"
          >
            <MessageSquarePlus className="h-3.5 w-3.5" aria-hidden="true" />
            Report Hazard
          </button>
        </header>

        <div className="flex-1 space-y-4 overflow-y-auto p-4">
          <DisclaimerBanner
            reportsAvailable={routeResponse?.reports_available ?? true}
            weatherAvailable={weather?.available ?? true}
            weatherStatus={weather?.status}
          />

          <label className="block space-y-1 text-xs text-slate-300">
            <span>Walking area</span>
            <select
              value={city.id}
              onChange={(event) => handleCityChange(event.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-2 text-slate-100"
            >
              {(coverage?.cities ?? [MADHAPUR_AREA]).map((area) => (
                <option key={area.id} value={area.id}>{area.name}</option>
              ))}
            </select>
          </label>

          <WeatherWidget
            weather={weather}
            loading={weatherLoading}
            error={weatherError}
          />

          <RouteControls
            origin={origin}
            destination={destination}
            interactionMode={interactionMode}
            activeProfile={activeProfile}
            cityId={city.id}
            searchAvailable={coverage?.search_available ?? false}
            originLabel={originLabel}
            destinationLabel={destinationLabel}
            nightWalk={nightWalk}
            showProfiles={!routeResponse?.ranked_routes}
            avoidPoorLighting={avoidPoorLighting}
            weatherAware={weatherAware}
            showFacilities={showFacilities}
            showReports={showReports}
            facilitiesCount={facilities.length}
            reportsCount={reports.length}
            onChangeMode={setInteractionMode}
            onSelectPlace={handleSelectPlace}
            onToggleNightWalk={setNightWalk}
            onSelectPresetPair={handleSelectPresetPair}
            onSelectOriginLandmark={(coord) => selectEndpoint("origin", coord)}
            onSelectDestinationLandmark={(coord) => selectEndpoint("destination", coord)}
            onSwapEndpoints={handleSwapEndpoints}
            onClearEndpoints={handleClearEndpoints}
            onSelectProfile={setActiveProfile}
            onToggleAvoidPoorLighting={setAvoidPoorLighting}
            onToggleWeatherAware={setWeatherAware}
            onToggleFacilities={setShowFacilities}
            onToggleReports={setShowReports}
          />

          <RouteComparisonCards
            routes={routeResponse?.routes ?? null}
            ranked={routeResponse?.ranked_routes}
            crimeStatus={routeResponse?.crime_status}
            crimeSource={routeResponse?.crime_source}
            crimeAsOf={routeResponse?.crime_as_of}
            activeProfile={activeProfile}
            loading={routesLoading}
            error={routesError}
            onSelectProfile={setActiveProfile}
          />
        </div>
      </aside>

      {/* Interactive Full-Screen Map Canvas */}
      <main className="relative flex-1">
        <WarmRouteMap
          city={city}
          origin={origin}
          destination={destination}
          interactionMode={interactionMode}
          routeResponse={routeResponse}
          activeProfile={activeProfile}
          facilities={facilities}
          reports={reports}
          showFacilities={showFacilities}
          showReports={showReports}
          onMapClick={handleMapClick}
          onSelectProfile={setActiveProfile}
        />
      </main>

      <ReportModal
        isOpen={reportModalOpen}
        coordinate={reportCoord}
        submitting={reportSubmitting}
        serverError={reportError}
        onClose={() => setReportModalOpen(false)}
        onSubmit={handleReportSubmit}
      />
    </div>
  );
}
