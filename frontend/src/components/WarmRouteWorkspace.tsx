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
  fetchNearbyPlaces,
  fetchNearbyReports,
  fetchRoutes,
  fetchWeather,
} from "@/lib/api";
import {
  MADHAPUR_CENTER,
  PLACES_NEARBY_RADIUS_M,
  REPORTS_NEARBY_RADIUS_M,
} from "@/lib/constants";
import type {
  Coordinate,
  NearbyFacility,
  NearbyReport,
  ReportInput,
  RouteProfileKey,
  RouteResponse,
  WeatherResponse,
} from "@/types/api";

export function WarmRouteWorkspace() {
  const [origin, setOrigin] = useState<Coordinate | null>(null);
  const [destination, setDestination] = useState<Coordinate | null>(null);
  const [interactionMode, setInteractionMode] = useState<MapInteractionMode>("origin");

  const [activeProfile, setActiveProfile] = useState<RouteProfileKey>("balanced");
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

  // Load current Madhapur weather on mount
  useEffect(() => {
    const controller = new AbortController();
    setWeatherLoading(true);
    fetchWeather(MADHAPUR_CENTER.lat, MADHAPUR_CENTER.lng, controller.signal)
      .then((res) => {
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
  }, []);

  // Load nearby support facilities when enabled
  useEffect(() => {
    if (!showFacilities) return;
    const controller = new AbortController();
    fetchNearbyPlaces(
      MADHAPUR_CENTER.lat,
      MADHAPUR_CENTER.lng,
      PLACES_NEARBY_RADIUS_M,
      controller.signal
    )
      .then((res) => setFacilities(res.facilities))
      .catch(() => {
        // Non-blocking overlay error
      });
    return () => controller.abort();
  }, [showFacilities]);

  const loadReports = useCallback(async (signal?: AbortSignal) => {
    try {
      const res = await fetchNearbyReports(
        MADHAPUR_CENTER.lat,
        MADHAPUR_CENTER.lng,
        REPORTS_NEARBY_RADIUS_M,
        signal
      );
      setReports(res.reports);
    } catch {
      // Non-blocking overlay error
    }
  }, []);

  // Load nearby active community reports when enabled
  useEffect(() => {
    if (!showReports) return;
    const controller = new AbortController();
    loadReports(controller.signal);
    return () => controller.abort();
  }, [showReports, loadReports]);

  // Compute routes whenever endpoints or preferences change
  useEffect(() => {
    if (!origin || !destination) {
      setRouteResponse(null);
      setRoutesError(null);
      return;
    }

    const controller = new AbortController();
    setRoutesLoading(true);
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
      },
      controller.signal
    )
      .then((res) => {
        setRouteResponse(res);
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
  }, [origin, destination, avoidPoorLighting, weatherAware, routeRevision]);

  const handleMapClick = useCallback(
    (coord: Coordinate) => {
      if (interactionMode === "report") {
        setReportCoord(coord);
        setReportError(null);
        setReportModalOpen(true);
        return;
      }

      if (interactionMode === "origin") {
        setOrigin(coord);
        if (!destination) {
          setInteractionMode("destination");
        }
        return;
      }

      setDestination(coord);
    },
    [interactionMode, destination]
  );

  const handleSelectPresetPair = useCallback((orig: Coordinate, dest: Coordinate) => {
    setOrigin(orig);
    setDestination(dest);
  }, []);

  const handleSwapEndpoints = useCallback(() => {
    if (!origin || !destination) return;
    setOrigin(destination);
    setDestination(origin);
  }, [origin, destination]);

  const handleClearEndpoints = useCallback(() => {
    setOrigin(null);
    setDestination(null);
    setRouteResponse(null);
    setRoutesError(null);
    setInteractionMode("origin");
  }, []);

  const handleOpenReportFlow = useCallback(() => {
    if (interactionMode !== "report") {
      setInteractionMode("report");
    }
    if (!reportCoord) {
      setReportCoord(origin ?? MADHAPUR_CENTER);
    }
    setReportError(null);
    setReportModalOpen(true);
  }, [interactionMode, origin, reportCoord]);

  const handleReportSubmit = useCallback(
    async (payload: ReportInput) => {
      setReportSubmitting(true);
      setReportError(null);
      try {
        await createReport(payload);
        setReportModalOpen(false);
        setInteractionMode("origin");
        if (showReports) {
          await loadReports();
        }
        if (origin && destination) {
          setRouteRevision((prev) => prev + 1);
        }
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
    [loadReports, origin, destination, showReports]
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
                Madhapur, Hyderabad · Safety-Aware Navigation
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
            avoidPoorLighting={avoidPoorLighting}
            weatherAware={weatherAware}
            showFacilities={showFacilities}
            showReports={showReports}
            facilitiesCount={facilities.length}
            reportsCount={reports.length}
            onChangeMode={setInteractionMode}
            onSelectPresetPair={handleSelectPresetPair}
            onSelectOriginLandmark={setOrigin}
            onSelectDestinationLandmark={setDestination}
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
