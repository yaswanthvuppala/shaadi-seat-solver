import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { DISCLAIMER_TEXT } from "@/lib/constants";
import type { RouteResponse, WeatherResponse } from "@/types/api";

vi.mock("@/components/WarmRouteMap", () => ({
  WarmRouteMap: ({
    origin,
    destination,
  }: {
    origin: { lat: number; lng: number } | null;
    destination: { lat: number; lng: number } | null;
  }) => (
    <div data-testid="mock-map">
      {origin ? `O:${origin.lat},${origin.lng}` : "O:none"} |{" "}
      {destination ? `D:${destination.lat},${destination.lng}` : "D:none"}
    </div>
  ),
}));

import { WarmRouteWorkspace } from "@/components/WarmRouteWorkspace";

const MOCK_WEATHER: WeatherResponse = {
  lat: 17.448,
  lng: 78.39,
  status: "fresh",
  available: true,
  exposure_score: 0.1,
  exposure_level: "low",
  description: "Partly cloudy",
  observed_at: "2026-12-17T11:00:00Z",
  temperature_c: 30.2,
  apparent_temperature_c: 29.0,
  relative_humidity_pct: 32,
  precipitation_mm: 0.0,
  precipitation_interval_seconds: 900,
  wind_speed_kmh: 8.1,
  wind_gusts_kmh: 15.0,
  weather_code: 2,
};

function makeMockRouteResponse(): RouteResponse {
  const baseOption = {
    algorithm: "astar" as const,
    geometry: {
      type: "LineString" as const,
      coordinates: [
        [78.3922742, 17.4408895] as [number, number],
        [78.379548, 17.450236] as [number, number],
      ],
    },
    coordinates: [
      [78.3922742, 17.4408895] as [number, number],
      [78.379548, 17.450236] as [number, number],
    ],
    distance_m: 1999.0,
    estimated_time_min: 25.6,
    route_cost: 3324.3,
    data_confidence: 0.58,
    weights: {
      w_d: 1,
      w_l: 0.5,
      w_p: 0.35,
      w_w: 0.45,
      w_r: 0.4,
      w_weather: 0.55,
      w_reports: 1.25,
    },
    summary: {
      lit_true_pct: 25,
      lit_false_pct: 0,
      lit_unknown_pct: 75,
      sidewalk_true_pct: 10,
      sidewalk_false_pct: 0,
      sidewalk_unknown_pct: 90,
      road_types: ["residential"],
      nearest_facility_m: 110,
      nearby_facilities_count: 2,
    },
    reasons: ["Safety-aware test route."],
    active_reports: [],
    community_report_penalty: 0,
    weather_penalty: 0,
    cost_breakdown: {
      distance: 1999,
      lighting: 500,
      support_facilities: 200,
      sidewalk: 400,
      road_type: 225.3,
      weather: 0,
      reports: 0,
    },
  };

  return {
    origin: { lat: 17.4408895, lng: 78.3922742 },
    destination: { lat: 17.450236, lng: 78.379548 },
    snapped_origin: { node_id: "1", lat: 17.4408895, lng: 78.3922742, snap_distance_m: 4 },
    snapped_destination: { node_id: "2", lat: 17.450236, lng: 78.379548, snap_distance_m: 5 },
    routes: {
      fastest: { ...baseOption, profile: "fastest", distance_m: 1975, route_cost: 1975 },
      balanced: { ...baseOption, profile: "balanced" },
      infrastructure_preferred: {
        ...baseOption,
        profile: "infrastructure_preferred",
        distance_m: 2191,
        route_cost: 5866.8,
      },
    },
    disclaimer: DISCLAIMER_TEXT,
    weather: {
      status: "fresh",
      available: true,
      exposure_score: 0.1,
      observed_at: "2026-12-17T11:00:00Z",
    },
    reports_available: true,
  };
}

describe("WarmRouteWorkspace", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    fetchMock.mockReset();
    fetchMock.mockImplementation((input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/api/v1/weather")) {
        return Promise.resolve(new Response(JSON.stringify(MOCK_WEATHER), { status: 200 }));
      }
      if (url.includes("/api/v1/places/nearby")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({ center: { lat: 17.448, lng: 78.39 }, radius_m: 2500, count: 0, facilities: [] }),
            { status: 200 }
          )
        );
      }
      if (url.includes("/api/v1/reports/nearby")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({ center: { lat: 17.448, lng: 78.39 }, radius_m: 2000, count: 0, reports: [] }),
            { status: 200 }
          )
        );
      }
      if (url.includes("/api/v1/route")) {
        return Promise.resolve(
          new Response(JSON.stringify(makeMockRouteResponse()), { status: 200 })
        );
      }
      return Promise.resolve(new Response("{}", { status: 404 }));
    });
    vi.stubGlobal("fetch", fetchMock);
  });

  it("renders disclaimer, weather widget, and triggers route API calls with preference toggles", async () => {
    const user = userEvent.setup();
    render(<WarmRouteWorkspace />);

    expect(screen.getByText(DISCLAIMER_TEXT)).toBeInTheDocument();

    await waitFor(() => {
      expect(screen.getByText("30.2 °C")).toBeInTheDocument();
      expect(screen.getByText("8.1 km/h")).toBeInTheDocument();
      expect(screen.getByText("0.0 mm")).toBeInTheDocument();
      expect(screen.getByText("Low Exposure")).toBeInTheDocument();
    });

    // Select preset route
    const presetSelect = screen.getByLabelText("Demo Route Presets");
    await user.selectOptions(presetSelect, "vikram-to-hitec");

    await waitFor(() => {
      const routeCalls = fetchMock.mock.calls.filter(([url]) =>
        String(url).includes("/api/v1/route")
      );
      expect(routeCalls.length).toBe(1);
      const firstBody = JSON.parse(String(routeCalls[0][1]?.body));
      expect(firstBody.preferences).toEqual({
        prefer_lit: false,
        weather_aware: true,
      });
    });

    // Toggle Avoid Poor Lighting ON
    await user.click(screen.getByLabelText("Avoid Poor Lighting"));

    await waitFor(() => {
      const routeCalls = fetchMock.mock.calls.filter(([url]) =>
        String(url).includes("/api/v1/route")
      );
      expect(routeCalls.length).toBe(2);
      const secondBody = JSON.parse(String(routeCalls[1][1]?.body));
      expect(secondBody.preferences).toEqual({
        prefer_lit: true,
        weather_aware: true,
      });
    });

    // Toggle Weather Aware OFF
    await user.click(screen.getByLabelText("Weather Aware"));

    await waitFor(() => {
      const routeCalls = fetchMock.mock.calls.filter(([url]) =>
        String(url).includes("/api/v1/route")
      );
      expect(routeCalls.length).toBe(3);
      const thirdBody = JSON.parse(String(routeCalls[2][1]?.body));
      expect(thirdBody.preferences).toEqual({
        prefer_lit: true,
        weather_aware: false,
      });
    });
  });
});
