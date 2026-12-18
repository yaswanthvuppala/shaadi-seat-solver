"use client";

import { useEffect, useRef, useState } from "react";
import maplibregl from "maplibre-gl";
import {
  FACILITY_CATEGORY_META,
  HAZARD_CATEGORY_LABELS,
  MADHAPUR_CENTER,
  MAP_ROUTE_META,
  MAP_ROUTE_ORDER,
  ROUTE_PROFILE_ORDER,
} from "@/lib/constants";
import { formatDistance } from "@/lib/format";
import type {
  CityArea,
  Coordinate,
  NearbyFacility,
  NearbyReport,
  RouteDisplayKey,
  RouteResponse,
} from "@/types/api";
import type { MapInteractionMode } from "@/components/RouteControls";

interface WarmRouteMapProps {
  city: CityArea;
  origin: Coordinate | null;
  destination: Coordinate | null;
  interactionMode: MapInteractionMode;
  routeResponse: RouteResponse | null;
  activeProfile: RouteDisplayKey;
  facilities: NearbyFacility[];
  reports: NearbyReport[];
  showFacilities: boolean;
  showReports: boolean;
  onMapClick: (coord: Coordinate) => void;
  onSelectProfile: (profile: RouteDisplayKey) => void;
}

const OPENFREEMAP_STYLE_URL = "https://tiles.openfreemap.org/styles/liberty";

function emptyFeatureCollection(): GeoJSON.FeatureCollection {
  return { type: "FeatureCollection", features: [] };
}

function createPinElement(label: string, bgHex: string, ringClass: string): HTMLDivElement {
  const el = document.createElement("div");
  el.className = `flex h-7 w-7 items-center justify-center rounded-full border-2 border-white text-xs font-bold text-white shadow-lg ${ringClass}`;
  el.style.backgroundColor = bgHex;
  el.textContent = label;
  return el;
}

function buildFacilityPopupNode(facility: NearbyFacility): HTMLDivElement {
  const meta = FACILITY_CATEGORY_META[facility.category] ?? {
    label: facility.category,
    color: "#64748b",
    shortCode: "F",
  };
  const wrapper = document.createElement("div");
  wrapper.className = "space-y-1 text-xs text-slate-900";

  const title = document.createElement("p");
  title.className = "font-semibold";
  title.textContent = facility.name ?? meta.label;

  const details = document.createElement("p");
  details.className = "text-slate-600";
  details.textContent = `${meta.label} · ${formatDistance(facility.distance_m)} from center`;

  wrapper.append(title, details);
  return wrapper;
}

function buildReportPopupNode(report: NearbyReport): HTMLDivElement {
  const wrapper = document.createElement("div");
  wrapper.className = "max-w-[220px] space-y-1 text-xs text-slate-900";

  const title = document.createElement("p");
  title.className = "font-semibold text-rose-700";
  title.textContent = `${HAZARD_CATEGORY_LABELS[report.category] ?? report.category} (Severity ${report.severity}/5)`;

  const desc = document.createElement("p");
  desc.className = "text-slate-800";
  desc.textContent = report.description;

  const meta = document.createElement("p");
  meta.className = "text-[11px] text-slate-500";
  const expiresLabel = new Date(report.expires_at).toLocaleDateString();
  meta.textContent = `Unverified report · Expires ${expiresLabel}`;

  wrapper.append(title, desc, meta);
  return wrapper;
}

export function WarmRouteMap({
  city,
  origin,
  destination,
  interactionMode,
  routeResponse,
  activeProfile,
  facilities,
  reports,
  showFacilities,
  showReports,
  onMapClick,
  onSelectProfile,
}: WarmRouteMapProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const mapRef = useRef<maplibregl.Map | null>(null);
  const [mapReady, setMapReady] = useState(false);

  const onMapClickRef = useRef(onMapClick);
  const onSelectProfileRef = useRef(onSelectProfile);
  onMapClickRef.current = onMapClick;
  onSelectProfileRef.current = onSelectProfile;

  const originMarkerRef = useRef<maplibregl.Marker | null>(null);
  const destMarkerRef = useRef<maplibregl.Marker | null>(null);
  const facilityMarkersRef = useRef<maplibregl.Marker[]>([]);
  const reportMarkersRef = useRef<maplibregl.Marker[]>([]);

  // Initialize MapLibre instance centered on Madhapur, Hyderabad
  useEffect(() => {
    if (!containerRef.current || mapRef.current) return;

    const map = new maplibregl.Map({
      container: containerRef.current,
      style: OPENFREEMAP_STYLE_URL,
      center: [MADHAPUR_CENTER.lng, MADHAPUR_CENTER.lat],
      zoom: 14.5,
      minZoom: 2,
      maxZoom: 19,
    });

    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");

    map.on("load", () => {
      map.addSource("walking-coverage", { type: "geojson", data: emptyFeatureCollection() });
      map.addLayer({
        id: "walking-coverage-outline",
        type: "line",
        source: "walking-coverage",
        paint: { "line-color": "#14b8a6", "line-width": 2, "line-dasharray": [2, 2] },
      });
      for (const profile of MAP_ROUTE_ORDER) {
        const sourceId = `route-source-${profile}`;
        const casingId = `route-casing-${profile}`;
        const lineId = `route-line-${profile}`;
        const color = MAP_ROUTE_META[profile].color;

        map.addSource(sourceId, {
          type: "geojson",
          data: emptyFeatureCollection(),
        });

        map.addLayer({
          id: casingId,
          type: "line",
          source: sourceId,
          layout: {
            "line-join": "round",
            "line-cap": "round",
          },
          paint: {
            "line-color": "#020617",
            "line-width": 10,
            "line-opacity": 0,
          },
        });

        map.addLayer({
          id: lineId,
          type: "line",
          source: sourceId,
          layout: {
            "line-join": "round",
            "line-cap": "round",
          },
          paint: {
            "line-color": color,
            "line-width": 5,
            "line-opacity": 0.5,
          },
        });

        map.on("mouseenter", lineId, () => {
          map.getCanvas().style.cursor = "pointer";
        });
        map.on("mouseleave", lineId, () => {
          map.getCanvas().style.cursor = "crosshair";
        });
      }

      setMapReady(true);
    });

    map.on("click", (event) => {
      const routeLayerIds = MAP_ROUTE_ORDER.map((profile) => `route-line-${profile}`).filter(
        (id) => Boolean(map.getLayer(id))
      );
      if (routeLayerIds.length > 0) {
        const hits = map.queryRenderedFeatures(event.point, { layers: routeLayerIds });
        if (hits.length > 0) {
          const hitProfile = hits[0]?.properties?.profile as RouteDisplayKey | undefined;
          if (hitProfile && MAP_ROUTE_ORDER.includes(hitProfile)) {
            onSelectProfileRef.current(hitProfile);
            return;
          }
        }
      }

      onMapClickRef.current({
        lat: Number(event.lngLat.lat.toFixed(6)),
        lng: Number(event.lngLat.lng.toFixed(6)),
      });
    });

    mapRef.current = map;

    return () => {
      setMapReady(false);
      map.remove();
      mapRef.current = null;
    };
  }, []);

  // Keep cursor synchronized with active map click mode
  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    map.getCanvas().style.cursor = interactionMode === "report" ? "cell" : "crosshair";
  }, [interactionMode, mapReady]);

  // Sync Origin & Destination markers
  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;

    if (originMarkerRef.current) {
      originMarkerRef.current.remove();
      originMarkerRef.current = null;
    }
    if (origin) {
      const el = createPinElement("A", "#059669", "cursor-default");
      originMarkerRef.current = new maplibregl.Marker({ element: el })
        .setLngLat([origin.lng, origin.lat])
        .addTo(map);
    }

    if (destMarkerRef.current) {
      destMarkerRef.current.remove();
      destMarkerRef.current = null;
    }
    if (destination) {
      const el = createPinElement("B", "#e11d48", "cursor-default");
      destMarkerRef.current = new maplibregl.Marker({ element: el })
        .setLngLat([destination.lng, destination.lat])
        .addTo(map);
    }
  }, [origin, destination, mapReady]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapReady) return;

    const [west, south, east, north] = city.bounds;
    const source = map.getSource("walking-coverage") as maplibregl.GeoJSONSource;
    source.setData({
      type: "Feature",
      properties: {},
      geometry: {
        type: "LineString",
        coordinates: [[west, south], [east, south], [east, north], [west, north], [west, south]],
      },
    });
    map.fitBounds([[west, south], [east, north]], { padding: 45, maxZoom: 14.5, duration: 500 });
  }, [city, mapReady]);

  // Render ranked polylines and highlight the selected route.
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapReady) return;

    const allCoords: [number, number][] = [];

    for (const profile of MAP_ROUTE_ORDER) {
      const source = map.getSource(`route-source-${profile}`) as
        | maplibregl.GeoJSONSource
        | undefined;
      if (!source) continue;

      const option = routeResponse?.ranked_routes
        ? routeResponse.ranked_routes.find((item) => item.route_id === profile)?.route
        : profile === "alternative" ? undefined : routeResponse?.routes[profile];
      if (!option || option.geometry.coordinates.length < 2) {
        source.setData(emptyFeatureCollection());
        continue;
      }

      source.setData({
        type: "FeatureCollection",
        features: [
          {
            type: "Feature",
            properties: { profile },
            geometry: option.geometry,
          },
        ],
      });

      for (const coord of option.geometry.coordinates) {
        allCoords.push(coord);
      }
    }

    if (allCoords.length >= 2) {
      const bounds = allCoords.reduce(
        (acc, coord) => acc.extend(coord),
        new maplibregl.LngLatBounds(allCoords[0], allCoords[0])
      );
      map.fitBounds(bounds, {
        padding: { top: 70, bottom: 70, left: 70, right: 70 },
        maxZoom: 16.5,
        duration: 500,
      });
    }
  }, [routeResponse, mapReady]);

  // Update active route styling & layer z-order
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !mapReady) return;

    const ordered = [
      ...MAP_ROUTE_ORDER.filter((profile) => profile !== activeProfile),
      activeProfile,
    ];

    for (const profile of ordered) {
      const casingId = `route-casing-${profile}`;
      const lineId = `route-line-${profile}`;
      if (!map.getLayer(casingId) || !map.getLayer(lineId)) continue;

      const isActive = profile === activeProfile;
      map.moveLayer(casingId);
      map.moveLayer(lineId);

      map.setPaintProperty(casingId, "line-opacity", isActive ? 0.8 : 0);
      map.setPaintProperty(lineId, "line-width", isActive ? 6.5 : 3.5);
      map.setPaintProperty(lineId, "line-opacity", isActive ? 0.98 : 0.45);
    }
  }, [activeProfile, routeResponse, mapReady]);

  // Sync Support Facilities markers
  useEffect(() => {
    const map = mapRef.current;
    for (const marker of facilityMarkersRef.current) marker.remove();
    facilityMarkersRef.current = [];

    if (!map || !mapReady || !showFacilities) return;

    facilityMarkersRef.current = facilities.map((facility) => {
      const meta = FACILITY_CATEGORY_META[facility.category] ?? {
        label: facility.category,
        color: "#64748b",
        shortCode: "F",
      };
      const el = document.createElement("button");
      el.type = "button";
      el.ariaLabel = `${facility.name ?? meta.label} (${meta.label})`;
      el.className =
        "flex h-6 w-6 items-center justify-center rounded-full border border-white text-[10px] font-bold text-white shadow transition hover:scale-110";
      el.style.backgroundColor = meta.color;
      el.textContent = meta.shortCode;

      const popup = new maplibregl.Popup({ offset: 14 }).setDOMContent(
        buildFacilityPopupNode(facility)
      );

      return new maplibregl.Marker({ element: el })
        .setLngLat([facility.lng, facility.lat])
        .setPopup(popup)
        .addTo(map);
    });
  }, [facilities, showFacilities, mapReady]);

  // Sync Community Reports markers
  useEffect(() => {
    const map = mapRef.current;
    for (const marker of reportMarkersRef.current) marker.remove();
    reportMarkersRef.current = [];

    if (!map || !mapReady || !showReports) return;

    reportMarkersRef.current = reports.map((report) => {
      const el = document.createElement("button");
      el.type = "button";
      el.ariaLabel = `Community report severity ${report.severity}`;
      el.className =
        "flex h-6 w-6 items-center justify-center rounded-md border border-amber-200 bg-rose-600 text-[11px] font-bold text-white shadow-md transition hover:scale-110";
      el.textContent = `!${report.severity}`;

      const popup = new maplibregl.Popup({ offset: 14 }).setDOMContent(
        buildReportPopupNode(report)
      );

      return new maplibregl.Marker({ element: el })
        .setLngLat([report.lng, report.lat])
        .setPopup(popup)
        .addTo(map);
    });
  }, [reports, showReports, mapReady]);

  return (
    <div className="relative h-full w-full">
      <div
        ref={containerRef}
        aria-label={`${city.name} interactive pedestrian map`}
        className="h-full w-full"
      />

      {/* Map Legend */}
      <div className="pointer-events-auto absolute bottom-4 right-4 z-10 hidden rounded-xl border border-slate-700/80 bg-slate-950/90 px-3 py-2 text-[11px] text-slate-200 shadow-lg backdrop-blur sm:block">
        <p className="mb-1.5 font-semibold uppercase tracking-wider text-slate-400">
          Map Legend
        </p>
        <div className="space-y-1">
          <div className="text-teal-300">Dashed line · Walking coverage</div>
          {(routeResponse?.ranked_routes?.map((item) => item.route_id) ?? ROUTE_PROFILE_ORDER).map((profile) => {
            const meta = MAP_ROUTE_META[profile];
            return (
              <div key={profile} className="flex items-center gap-2">
                <span
                  className="inline-block h-1.5 w-4 rounded-full"
                  style={{ backgroundColor: meta.color }}
                />
                <span className={activeProfile === profile ? "font-semibold text-white" : ""}>
                  {meta.label}
                </span>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
