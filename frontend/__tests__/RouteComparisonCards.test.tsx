import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { RouteComparisonCards } from "@/components/RouteComparisonCards";
import type { RouteOption, RouteProfiles } from "@/types/api";

function makeRoute(
  profile: RouteOption["profile"],
  overrides: Partial<RouteOption> = {}
): RouteOption {
  return {
    profile,
    algorithm: "astar",
    geometry: {
      type: "LineString",
      coordinates: [
        [78.3922, 17.4408],
        [78.3795, 17.4502],
      ],
    },
    coordinates: [
      [78.3922, 17.4408],
      [78.3795, 17.4502],
    ],
    distance_m: 1980,
    estimated_time_min: 25.4,
    route_cost: 3324.4,
    data_confidence: 0.65,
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
      lit_true_pct: 42,
      lit_false_pct: 5,
      lit_unknown_pct: 53,
      sidewalk_true_pct: 30,
      sidewalk_false_pct: 10,
      sidewalk_unknown_pct: 60,
      road_types: ["residential", "tertiary"],
      nearest_facility_m: 120,
      nearby_facilities_count: 3,
    },
    reasons: [
      "Balanced route uses lit residential streets near hospitals.",
      "Unknown lighting tags receive a neutral uncertainty score.",
    ],
    active_reports: [],
    community_report_penalty: 0,
    weather_penalty: 0,
    cost_breakdown: {
      distance: 1980,
      lighting: 600,
      support_facilities: 250,
      sidewalk: 350,
      road_type: 144.4,
      weather: 0,
      reports: 0,
    },
    ...overrides,
  };
}

const SAMPLE_ROUTES: RouteProfiles = {
  balanced: makeRoute("balanced", {
    distance_m: 1980,
    estimated_time_min: 25.4,
    route_cost: 3324.4,
    data_confidence: 0.65,
    reasons: ["Balanced route favors lit Madhapur avenues."],
  }),
  fastest: makeRoute("fastest", {
    distance_m: 840,
    estimated_time_min: 11.1,
    route_cost: 840.0,
    data_confidence: 0.25,
    reasons: ["Fastest baseline minimizes walking distance."],
  }),
  infrastructure_preferred: makeRoute("infrastructure_preferred", {
    distance_m: 2150,
    estimated_time_min: 27.6,
    route_cost: 5866.8,
    data_confidence: 0.78,
    reasons: ["Prioritizes sidewalks and proximity to hospitals and police."],
  }),
};

describe("RouteComparisonCards", () => {
  it("renders distance, ETA, cost score, confidence badge, and reasons for all profiles", () => {
    const onSelect = vi.fn();

    render(
      <RouteComparisonCards
        routes={SAMPLE_ROUTES}
        activeProfile="balanced"
        loading={false}
        error={null}
        onSelectProfile={onSelect}
      />
    );

    const balancedCard = screen.getByTestId("route-card-balanced");
    expect(within(balancedCard).getByText("1.98 km")).toBeInTheDocument();
    expect(within(balancedCard).getByText("25 min")).toBeInTheDocument();
    expect(within(balancedCard).getByText("3324.4")).toBeInTheDocument();
    expect(within(balancedCard).getByText("Moderate confidence (65%)")).toBeInTheDocument();
    expect(
      within(balancedCard).getByText("Balanced route favors lit Madhapur avenues.")
    ).toBeInTheDocument();
    expect(within(balancedCard).getByText("Active")).toBeInTheDocument();

    const fastestCard = screen.getByTestId("route-card-fastest");
    expect(within(fastestCard).getByText("840 m")).toBeInTheDocument();
    expect(within(fastestCard).getByText("11 min")).toBeInTheDocument();
    expect(within(fastestCard).getByText("Low OSM coverage (25%)")).toBeInTheDocument();
    expect(
      within(fastestCard).getByText("Fastest baseline minimizes walking distance.")
    ).toBeInTheDocument();

    const infraCard = screen.getByTestId("route-card-infrastructure_preferred");
    expect(within(infraCard).getByText("2.15 km")).toBeInTheDocument();
    expect(within(infraCard).getByText("28 min")).toBeInTheDocument();
    expect(within(infraCard).getByText("High confidence (78%)")).toBeInTheDocument();
  });

  it("switches active profile when another route card is clicked", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();

    render(
      <RouteComparisonCards
        routes={SAMPLE_ROUTES}
        activeProfile="balanced"
        loading={false}
        error={null}
        onSelectProfile={onSelect}
      />
    );

    const fastestButton = within(screen.getByTestId("route-card-fastest")).getByRole(
      "button"
    );
    await user.click(fastestButton);
    expect(onSelect).toHaveBeenCalledWith("fastest");
  });
});
