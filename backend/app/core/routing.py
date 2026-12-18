"""Multi-factor pedestrian routing engine with admissible A* and reference Dijkstra.

Pure Python module with zero web-framework imports. Implements:
- Static infrastructure and request-scoped weather and report penalties
- Neutral uncertainty scoring for "unknown" OSM lighting and sidewalk tags
- Admissible & consistent A* heuristic (straight-line distance * lower-bound cost/m)
- Three route profiles: fastest, balanced, infrastructure_preferred
"""

from __future__ import annotations

import heapq
import math
from collections.abc import Callable
from dataclasses import dataclass
from typing import Literal
from uuid import UUID

from backend.app.core.dynamic import CommunityReport, DynamicRoutingContext
from backend.app.graph import Edge, PedestrianGraph, haversine_m

DEFAULT_WALKING_SPEED_MPS = 1.3

# Neutral uncertainty penalty factor for missing ("unknown") OSM tags.
# Strictly between 0.0 (confirmed present) and 1.0 (confirmed absent/unlit).
UNKNOWN_TAG_PENALTY_FACTOR = 0.35
UNKNOWN_LIT_WITH_LAMP_FACTOR = 0.15

FACILITY_NEAR_M = 50.0
FACILITY_FAR_M = 800.0
UNKNOWN_FACILITY_PENALTY_FACTOR = 0.50

ROAD_TYPE_PENALTIES: dict[str, float] = {
    "pedestrian": 0.00,
    "footway": 0.05,
    "living_street": 0.10,
    "residential": 0.20,
    "service": 0.35,
    "unclassified": 0.40,
    "steps": 0.45,
    "path": 0.45,
    "unknown": 0.45,
    "tertiary": 0.50,
    "tertiary_link": 0.50,
    "track": 0.55,
    "secondary": 0.70,
    "secondary_link": 0.70,
    "primary": 0.90,
    "primary_link": 0.90,
    "trunk": 1.00,
    "trunk_link": 1.00,
}

RouteProfileName = Literal["fastest", "balanced", "infrastructure_preferred"]
AlgorithmName = Literal["astar", "dijkstra"]
WEIGHT_NAMES = ("w_d", "w_l", "w_p", "w_w", "w_r", "w_weather", "w_reports")


class RouteNotFoundError(ValueError):
    """Raised when no pedestrian path connects origin and destination nodes."""


@dataclass(frozen=True, slots=True)
class RoutingWeights:
    """Non-negative weights for the pedestrian edge cost equation."""

    w_d: float = 1.0
    w_l: float = 0.5
    w_p: float = 0.35
    w_w: float = 0.45
    w_r: float = 0.40
    w_weather: float = 0.0
    w_reports: float = 0.0

    def __post_init__(self) -> None:
        for field_name in WEIGHT_NAMES:
            value = getattr(self, field_name)
            if not math.isfinite(value) or value < 0.0:
                raise ValueError(f"Weight {field_name} must be finite and >= 0.0, got {value!r}")


@dataclass(frozen=True, slots=True)
class RoutingPreferences:
    """User-configurable routing preferences."""

    walking_speed_mps: float = DEFAULT_WALKING_SPEED_MPS
    prefer_lit: bool = False
    prefer_sidewalk: bool = False
    prefer_facilities: bool = False
    avoid_primary_roads: bool = False
    w_d: float | None = None
    w_l: float | None = None
    w_p: float | None = None
    w_w: float | None = None
    w_r: float | None = None
    weather_aware: bool = True
    w_weather: float | None = None
    w_reports: float | None = None

    def __post_init__(self) -> None:
        if not math.isfinite(self.walking_speed_mps) or self.walking_speed_mps <= 0.0:
            raise ValueError(
                f"walking_speed_mps must be positive and finite, got {self.walking_speed_mps!r}"
            )
        for field_name in WEIGHT_NAMES:
            val = getattr(self, field_name)
            if val is not None and (not math.isfinite(val) or val < 0.0):
                raise ValueError(f"Custom weight {field_name} must be finite and >= 0.0, got {val!r}")


DEFAULT_PROFILE_WEIGHTS: dict[RouteProfileName, RoutingWeights] = {
    "fastest": RoutingWeights(w_d=1.0, w_l=0.0, w_p=0.0, w_w=0.0, w_r=0.0),
    "balanced": RoutingWeights(w_weather=0.55, w_reports=1.25),
    "infrastructure_preferred": RoutingWeights(
        w_l=1.5, w_p=0.80, w_w=1.5, w_r=1.20, w_weather=0.75, w_reports=2.0
    ),
}


@dataclass(frozen=True, slots=True)
class EdgePenalties:
    """Individual non-negative penalty components for a single edge."""

    distance_m: float
    lighting_penalty: float
    places_penalty: float
    sidewalk_penalty: float
    road_penalty: float
    weather_penalty: float = 0.0
    report_penalty: float = 0.0


@dataclass(frozen=True, slots=True)
class CostBreakdown:
    """Weighted contributions to the total route cost."""

    distance: float = 0.0
    lighting: float = 0.0
    support_facilities: float = 0.0
    sidewalk: float = 0.0
    road_type: float = 0.0
    weather: float = 0.0
    reports: float = 0.0


@dataclass(frozen=True, slots=True)
class RouteSummary:
    """Aggregated factual infrastructure metrics across a route."""

    lit_true_pct: float
    lit_false_pct: float
    lit_unknown_pct: float
    sidewalk_true_pct: float
    sidewalk_false_pct: float
    sidewalk_unknown_pct: float
    road_types: list[str]
    nearest_facility_m: float | None
    nearby_facilities_count: int


@dataclass(frozen=True, slots=True)
class RouteResult:
    """Complete computed route recommendation for a single profile."""

    profile: RouteProfileName
    algorithm: AlgorithmName
    coordinates: list[list[float]]
    distance_m: float
    estimated_time_min: float
    route_cost: float
    data_confidence: float
    weights: RoutingWeights
    edge_count: int
    node_ids: list[str]
    summary: RouteSummary
    reasons: list[str]
    cost_breakdown: CostBreakdown = CostBreakdown()
    active_reports: tuple[CommunityReport, ...] = ()
    edge_ids: tuple[str, ...] = ()
    path_distance_m: float = 0.0


def lighting_penalty_factor(edge: Edge) -> float:
    """Return normalized [0, 1] lighting penalty; unknown uses neutral score."""
    if edge.lit is True:
        return 0.0
    if edge.lit is False:
        return 1.0
    if edge.nearby_street_lamp:
        return UNKNOWN_LIT_WITH_LAMP_FACTOR
    return UNKNOWN_TAG_PENALTY_FACTOR


def sidewalk_penalty_factor(edge: Edge) -> float:
    """Return normalized [0, 1] sidewalk penalty; unknown uses neutral score."""
    if edge.sidewalk is True:
        return 0.0
    if edge.sidewalk is False:
        return 1.0
    return UNKNOWN_TAG_PENALTY_FACTOR


def places_penalty_factor(edge: Edge) -> float:
    """Return normalized [0, 1] support-facility isolation penalty."""
    if edge.nearest_facility_m is None:
        return UNKNOWN_FACILITY_PENALTY_FACTOR
    span = FACILITY_FAR_M - FACILITY_NEAR_M
    if span <= 0:
        return 0.0
    return min(1.0, max(0.0, (edge.nearest_facility_m - FACILITY_NEAR_M) / span))


def road_type_penalty_factor(road_type: str) -> float:
    """Return normalized [0, 1] road-type traffic exposure penalty."""
    known = ROAD_TYPE_PENALTIES.get(road_type)
    if known is not None:
        return known
    tokens = [tok.strip().lower() for tok in road_type.split(";") if tok.strip()]
    if not tokens:
        return ROAD_TYPE_PENALTIES["unknown"]
    scores = [ROAD_TYPE_PENALTIES.get(tok, ROAD_TYPE_PENALTIES["unknown"]) for tok in tokens]
    return sum(scores) / len(scores)


def _static_penalties(edge: Edge) -> tuple[float, float, float, float, float]:
    d = max(0.0, edge.distance_m)
    return (
        d,
        d * lighting_penalty_factor(edge),
        d * places_penalty_factor(edge),
        d * sidewalk_penalty_factor(edge),
        d * road_type_penalty_factor(edge.road_type),
    )


def _dynamic_penalties(
    edge: Edge, context: DynamicRoutingContext, distance_m: float
) -> tuple[float, float]:
    impact = context.edge_reports.get(edge.edge_id)
    return (
        distance_m * context.weather_exposure,
        distance_m * impact.factor if impact is not None else 0.0,
    )


def compute_edge_penalties(
    edge: Edge, context: DynamicRoutingContext | None = None
) -> EdgePenalties:
    """Compute the seven unweighted penalties for an edge."""
    static = _static_penalties(edge)
    dynamic = _dynamic_penalties(edge, context, static[0]) if context is not None else (0.0, 0.0)
    return EdgePenalties(*static, *dynamic)


def edge_cost(
    edge: Edge, weights: RoutingWeights, context: DynamicRoutingContext | None = None
) -> float:
    """Return the weighted sum of static and dynamic edge penalties."""
    distance, lighting, facilities, sidewalk, road = _static_penalties(edge)
    cost = (
        weights.w_d * distance
        + weights.w_l * lighting
        + weights.w_p * facilities
        + weights.w_w * sidewalk
        + weights.w_r * road
    )
    if context is not None:
        weather, report = _dynamic_penalties(edge, context, distance)
        cost = cost + weights.w_weather * weather + weights.w_reports * report
    if not math.isfinite(cost):
        raise ValueError("Weighted edge cost must be finite.")
    return cost


def compute_lower_bound_cost_per_m(graph: PedestrianGraph, weights: RoutingWeights) -> float:
    """Compute an admissible lower-bound cost per Haversine meter over the graph.

    Because Haversine(u, goal) - Haversine(v, goal) <= Haversine(u, v) for all
    edges (u, v), scaling straight-line distance by min_e(C(e) / Haversine(u, v))
    guarantees both admissibility and consistency for A*. A static lower bound
    applies to every dynamic snapshot because both added penalties are non-negative.
    """
    min_ratio = math.inf
    for edge in graph.edges:
        if edge.haversine_length_m > 0.0:
            ratio = edge_cost(edge, weights) / edge.haversine_length_m
            if ratio < min_ratio:
                min_ratio = ratio
    if not math.isfinite(min_ratio) or min_ratio < 0.0:
        return 0.0
    return min_ratio


def _reconstruct_path(
    came_from_edge: dict[str, Edge],
    start_id: str,
    goal_id: str,
) -> tuple[list[str], list[Edge]]:
    edges_rev: list[Edge] = []
    nodes_rev: list[str] = [goal_id]
    curr = goal_id
    while curr != start_id:
        edge = came_from_edge[curr]
        edges_rev.append(edge)
        curr = edge.source
        nodes_rev.append(curr)
    edges_rev.reverse()
    nodes_rev.reverse()
    return nodes_rev, edges_rev


def _search_shortest_path(
    graph: PedestrianGraph,
    start_id: str,
    goal_id: str,
    weights: RoutingWeights,
    *,
    use_heuristic: bool,
    context: DynamicRoutingContext | None = None,
    search_penalty: Callable[[Edge], float] | None = None,
) -> tuple[list[str], list[Edge], float]:
    if start_id not in graph.nodes:
        raise ValueError(f"Unknown origin node_id: {start_id!r}")
    if goal_id not in graph.nodes:
        raise ValueError(f"Unknown destination node_id: {goal_id!r}")

    if start_id == goal_id:
        return [start_id], [], 0.0

    goal_node = graph.nodes[goal_id]
    lb_cost_per_m = weights.w_d * graph.distance_lower_bound_per_m if use_heuristic else 0.0
    if context is not None and not (
        (weights.w_weather and context.weather_exposure) or (weights.w_reports and context.edge_reports)
    ):
        context = None

    def heuristic(node_id: str) -> float:
        if not use_heuristic or lb_cost_per_m == 0.0:
            return 0.0
        node = graph.nodes[node_id]
        return haversine_m(node.lat, node.lng, goal_node.lat, goal_node.lng) * lb_cost_per_m

    best_g: dict[str, float] = {start_id: 0.0}
    came_from_edge: dict[str, Edge] = {}
    counter = 0
    heap: list[tuple[float, float, int, str]] = [(heuristic(start_id), 0.0, counter, start_id)]

    while heap:
        _, g_curr, _, u_id = heapq.heappop(heap)
        if u_id == goal_id:
            node_ids, path_edges = _reconstruct_path(came_from_edge, start_id, goal_id)
            return node_ids, path_edges, g_curr

        if g_curr > best_g.get(u_id, math.inf):
            continue

        for edge in graph.adjacency.get(u_id, ()):
            cost = edge_cost(edge, weights, context)
            if search_penalty is not None:
                cost += search_penalty(edge)
            tentative_g = g_curr + cost
            if not math.isfinite(tentative_g):
                raise ValueError("Total path cost must be finite.")
            v_id = edge.target
            if tentative_g < best_g.get(v_id, math.inf):
                best_g[v_id] = tentative_g
                came_from_edge[v_id] = edge
                counter += 1
                f_score = tentative_g + heuristic(v_id)
                heapq.heappush(heap, (f_score, tentative_g, counter, v_id))

    raise RouteNotFoundError(
        f"No pedestrian route found from node {start_id!r} to {goal_id!r}."
    )


def _assemble_coordinates(
    graph: PedestrianGraph,
    node_ids: list[str],
    path_edges: list[Edge],
) -> list[list[float]]:
    if not path_edges:
        node = graph.nodes[node_ids[0]]
        pt = [round(node.lng, 7), round(node.lat, 7)]
        return [pt, list(pt)]

    coords: list[list[float]] = []
    for edge in path_edges:
        edge_pts = [[round(pt[0], 7), round(pt[1], 7)] for pt in edge.geometry]
        if not coords:
            coords.extend(edge_pts)
        elif edge_pts[0] == coords[-1]:
            coords.extend(edge_pts[1:])
        else:
            coords.extend(edge_pts)
    return coords


def _compute_data_confidence(path_edges: list[Edge], total_distance_m: float) -> float:
    if not path_edges or total_distance_m <= 0.0:
        return 1.0
    weighted_sum = 0.0
    for edge in path_edges:
        edge_conf = (
            (0.4 if edge.lit != "unknown" else 0.0)
            + (0.4 if edge.sidewalk != "unknown" else 0.0)
            + (0.2 if edge.road_type != "unknown" else 0.0)
        )
        weighted_sum += edge.distance_m * edge_conf
    return round(min(1.0, max(0.0, weighted_sum / total_distance_m)), 3)


def _summarize_path(
    graph: PedestrianGraph,
    path_edges: list[Edge],
    total_distance_m: float,
) -> RouteSummary:
    if not path_edges or total_distance_m <= 0.0:
        return RouteSummary(
            lit_true_pct=0.0,
            lit_false_pct=0.0,
            lit_unknown_pct=0.0,
            sidewalk_true_pct=0.0,
            sidewalk_false_pct=0.0,
            sidewalk_unknown_pct=0.0,
            road_types=[],
            nearest_facility_m=None,
            nearby_facilities_count=0,
        )

    lit_true_m = sum(e.distance_m for e in path_edges if e.lit is True)
    lit_false_m = sum(e.distance_m for e in path_edges if e.lit is False)
    lit_unknown_m = sum(e.distance_m for e in path_edges if e.lit == "unknown")

    sw_true_m = sum(e.distance_m for e in path_edges if e.sidewalk is True)
    sw_false_m = sum(e.distance_m for e in path_edges if e.sidewalk is False)
    sw_unknown_m = sum(e.distance_m for e in path_edges if e.sidewalk == "unknown")

    road_dist: dict[str, float] = {}
    for edge in path_edges:
        road_dist[edge.road_type] = road_dist.get(edge.road_type, 0.0) + edge.distance_m
    sorted_roads = [rt for rt, _ in sorted(road_dist.items(), key=lambda kv: -kv[1])]

    fac_dists = [e.nearest_facility_m for e in path_edges if e.nearest_facility_m is not None]
    nearest_fac = round(min(fac_dists), 1) if fac_dists else None

    nearby_ids: set[str] = set()
    seen_nodes = {path_edges[0].source, *(edge.target for edge in path_edges)}
    for node_id in seen_nodes:
        node = graph.nodes[node_id]
        nearby_ids.update(graph.nearby_support_ids(node.lat, node.lng, 300.0))

    def pct(part: float) -> float:
        return round((part / total_distance_m) * 100.0, 1)

    return RouteSummary(
        lit_true_pct=pct(lit_true_m),
        lit_false_pct=pct(lit_false_m),
        lit_unknown_pct=pct(lit_unknown_m),
        sidewalk_true_pct=pct(sw_true_m),
        sidewalk_false_pct=pct(sw_false_m),
        sidewalk_unknown_pct=pct(sw_unknown_m),
        road_types=sorted_roads,
        nearest_facility_m=nearest_fac,
        nearby_facilities_count=len(nearby_ids),
    )


def _build_reasons(
    profile: RouteProfileName,
    distance_m: float,
    estimated_time_min: float,
    walking_speed_mps: float,
    data_confidence: float,
    summary: RouteSummary,
    baseline_distance_m: float | None,
) -> list[str]:
    if distance_m <= 0.0:
        return [
            "Origin and destination snap to the same pedestrian intersection; no walking segment is required."
        ]

    reasons: list[str] = []
    if profile == "fastest":
        reasons.append(
            f"Fastest walking path ({distance_m:.0f} m, ~{estimated_time_min:.1f} min at {walking_speed_mps:.1f} m/s) minimizing total distance."
        )
    else:
        label = "Balanced safety-aware route" if profile == "balanced" else "Infrastructure-preferred route"
        if baseline_distance_m is not None and baseline_distance_m > 0.0:
            detour_m = distance_m - baseline_distance_m
            detour_pct = (detour_m / baseline_distance_m) * 100.0
            if detour_m > 1.0:
                reasons.append(
                    f"{label} ({distance_m:.0f} m, ~{estimated_time_min:.1f} min) adds {detour_m:.0f} m (+{detour_pct:.1f}%) over the fastest path under the active multi-factor weights."
                )
            else:
                reasons.append(
                    f"{label} ({distance_m:.0f} m, ~{estimated_time_min:.1f} min) has a similar walking distance to the fastest path under the active multi-factor weights."
                )
        else:
            reasons.append(
                f"{label} ({distance_m:.0f} m, ~{estimated_time_min:.1f} min) chosen by multi-factor edge scoring."
            )

    top_roads = ", ".join(summary.road_types[:3]) if summary.road_types else "unknown"
    reasons.append(
        f"Uses {top_roads} segments; lighting tags are {summary.lit_true_pct:.0f}% lit, "
        f"{summary.lit_false_pct:.0f}% unlit, {summary.lit_unknown_pct:.0f}% unknown, and "
        f"{summary.sidewalk_true_pct:.0f}% confirmed sidewalk."
    )

    if summary.nearest_facility_m is not None:
        reasons.append(
            f"Passes within {summary.nearest_facility_m:.0f} m of the nearest support facility "
            f"({summary.nearby_facilities_count} hospital/clinic/police/pharmacy locations within 300 m)."
        )

    if data_confidence < 0.5:
        reasons.append(
            f"OSM tag confidence is {data_confidence:.2f}. Unknown lighting and sidewalk tags receive a neutral uncertainty score."
        )

    return reasons


def route_single_profile(
    graph: PedestrianGraph,
    start_id: str,
    goal_id: str,
    weights: RoutingWeights,
    *,
    profile: RouteProfileName = "balanced",
    algorithm: AlgorithmName = "astar",
    walking_speed_mps: float = DEFAULT_WALKING_SPEED_MPS,
    baseline_distance_m: float | None = None,
    context: DynamicRoutingContext | None = None,
    search_penalty: Callable[[Edge], float] | None = None,
) -> RouteResult:
    """Compute a single pedestrian route using either A* or Dijkstra."""
    if algorithm not in ("astar", "dijkstra"):
        raise ValueError(f"Unsupported routing algorithm: {algorithm!r}")
    if not math.isfinite(walking_speed_mps) or walking_speed_mps <= 0.0:
        raise ValueError(f"walking_speed_mps must be positive and finite, got {walking_speed_mps!r}")

    node_ids, path_edges, total_cost = _search_shortest_path(
        graph,
        start_id,
        goal_id,
        weights,
        use_heuristic=(algorithm == "astar"),
        context=context,
        search_penalty=search_penalty,
    )

    raw_distance_m = sum(e.distance_m for e in path_edges)
    distance_m = round(raw_distance_m, 2)
    estimated_time_min = round((raw_distance_m / walking_speed_mps) / 60.0, 2)
    if search_penalty is not None:
        total_cost = sum(edge_cost(edge, weights, context) for edge in path_edges)
    route_cost = round(total_cost, 3)
    coordinates = _assemble_coordinates(graph, node_ids, path_edges)
    data_confidence = _compute_data_confidence(path_edges, raw_distance_m)
    summary = _summarize_path(graph, path_edges, raw_distance_m)
    reasons = _build_reasons(
        profile=profile,
        distance_m=distance_m,
        estimated_time_min=estimated_time_min,
        walking_speed_mps=walking_speed_mps,
        data_confidence=data_confidence,
        summary=summary,
        baseline_distance_m=baseline_distance_m,
    )
    components = [compute_edge_penalties(edge, context) for edge in path_edges]
    breakdown = CostBreakdown(
        distance=sum(p.distance_m * weights.w_d for p in components),
        lighting=sum(p.lighting_penalty * weights.w_l for p in components),
        support_facilities=sum(p.places_penalty * weights.w_p for p in components),
        sidewalk=sum(p.sidewalk_penalty * weights.w_w for p in components),
        road_type=sum(p.road_penalty * weights.w_r for p in components),
        weather=sum(p.weather_penalty * weights.w_weather for p in components),
        reports=sum(p.report_penalty * weights.w_reports for p in components),
    )
    active_reports: dict[UUID, CommunityReport] = {}
    if context is not None:
        for edge in path_edges:
            impact = context.edge_reports.get(edge.edge_id)
            if impact is not None:
                active_reports[impact.report.report_id] = impact.report

    return RouteResult(
        profile=profile,
        algorithm=algorithm,
        coordinates=coordinates,
        distance_m=distance_m,
        estimated_time_min=estimated_time_min,
        route_cost=route_cost,
        data_confidence=data_confidence,
        weights=weights,
        edge_count=len(path_edges),
        node_ids=node_ids,
        summary=summary,
        reasons=reasons,
        cost_breakdown=breakdown,
        active_reports=tuple(active_reports.values()),
        edge_ids=tuple(edge.edge_id for edge in path_edges),
        path_distance_m=raw_distance_m,
    )


def resolve_profile_weights(
    preferences: RoutingPreferences | None = None,
) -> dict[RouteProfileName, RoutingWeights]:
    """Build profile weights incorporating optional user preferences."""
    if preferences is None:
        return dict(DEFAULT_PROFILE_WEIGHTS)

    base_fastest = DEFAULT_PROFILE_WEIGHTS["fastest"]
    base_balanced = DEFAULT_PROFILE_WEIGHTS["balanced"]
    base_infra = DEFAULT_PROFILE_WEIGHTS["infrastructure_preferred"]

    lit_mult = 1.5 if preferences.prefer_lit else 1.0
    sw_mult = 1.5 if preferences.prefer_sidewalk else 1.0
    fac_mult = 1.5 if preferences.prefer_facilities else 1.0
    road_mult = 1.5 if preferences.avoid_primary_roads else 1.0
    weather_override = preferences.w_weather
    reports_override = preferences.w_reports

    balanced = RoutingWeights(
        w_d=preferences.w_d if preferences.w_d is not None else base_balanced.w_d,
        w_l=(preferences.w_l if preferences.w_l is not None else base_balanced.w_l) * lit_mult,
        w_p=(preferences.w_p if preferences.w_p is not None else base_balanced.w_p) * fac_mult,
        w_w=(preferences.w_w if preferences.w_w is not None else base_balanced.w_w) * sw_mult,
        w_r=(preferences.w_r if preferences.w_r is not None else base_balanced.w_r) * road_mult,
        w_weather=(
            (weather_override if weather_override is not None else base_balanced.w_weather)
            if preferences.weather_aware
            else 0.0
        ),
        w_reports=reports_override if reports_override is not None else base_balanced.w_reports,
    )

    infra = RoutingWeights(
        w_d=preferences.w_d if preferences.w_d is not None else base_infra.w_d,
        w_l=max(base_infra.w_l * lit_mult, balanced.w_l * 1.5),
        w_p=max(base_infra.w_p * fac_mult, balanced.w_p * 1.5),
        w_w=max(base_infra.w_w * sw_mult, balanced.w_w * 1.5),
        w_r=max(base_infra.w_r * road_mult, balanced.w_r * 1.5),
        w_weather=(
            (weather_override * 1.5 if weather_override is not None else base_infra.w_weather)
            if preferences.weather_aware
            else 0.0
        ),
        w_reports=reports_override * 1.5 if reports_override is not None else base_infra.w_reports,
    )

    return {
        "fastest": base_fastest,
        "balanced": balanced,
        "infrastructure_preferred": infra,
    }


def compute_route_profiles(
    graph: PedestrianGraph,
    start_id: str,
    goal_id: str,
    *,
    preferences: RoutingPreferences | None = None,
    algorithm: AlgorithmName = "astar",
    context: DynamicRoutingContext | None = None,
) -> dict[RouteProfileName, RouteResult]:
    """Compute all three recommended route profiles (fastest, balanced, infrastructure_preferred)."""
    prefs = preferences or RoutingPreferences()
    profile_weights = resolve_profile_weights(prefs)

    fastest = route_single_profile(
        graph,
        start_id,
        goal_id,
        profile_weights["fastest"],
        profile="fastest",
        algorithm=algorithm,
        walking_speed_mps=prefs.walking_speed_mps,
        context=context,
    )
    balanced = route_single_profile(
        graph,
        start_id,
        goal_id,
        profile_weights["balanced"],
        profile="balanced",
        algorithm=algorithm,
        walking_speed_mps=prefs.walking_speed_mps,
        baseline_distance_m=fastest.distance_m,
        context=context,
    )
    infrastructure_preferred = route_single_profile(
        graph,
        start_id,
        goal_id,
        profile_weights["infrastructure_preferred"],
        profile="infrastructure_preferred",
        algorithm=algorithm,
        walking_speed_mps=prefs.walking_speed_mps,
        baseline_distance_m=fastest.distance_m,
        context=context,
    )

    return {
        "fastest": fastest,
        "balanced": balanced,
        "infrastructure_preferred": infrastructure_preferred,
    }
