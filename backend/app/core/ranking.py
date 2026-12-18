"""Rank short pedestrian candidates by available lighting and sidewalk evidence."""

from __future__ import annotations

from dataclasses import dataclass

from backend.app.core.night_crime import MIN_COMPARABLE_COVERAGE, CrimeExposure, CrimeGrid
from backend.app.core.routing import RouteResult
from backend.app.graph import PedestrianGraph

STANDARD_DETOUR = 30
NIGHT_DETOUR = 40
MIN_SCORE_COVERAGE = 0.30
NIGHT_DETOUR_REASON = "Uses less distance in areas with higher reported nighttime crime."


@dataclass(frozen=True, slots=True)
class RankedRoute:
    route_id: str
    route: RouteResult
    safety_index: float | None
    evidence_coverage: float
    crime_coverage: float | None
    crime_used: bool
    extra_distance_m: float
    extra_time_min: float
    detour_pct: float
    detour_reason: str | None


def _infrastructure(
    graph: PedestrianGraph, route: RouteResult, night_walk: bool
) -> tuple[float, float]:
    light_weight = 0.65 if night_walk else 0.35
    sidewalk_weight = 1 - light_weight
    score = evidence = distance = 0.0
    for edge_id in route.edge_ids:
        edge = graph.edges_by_id[edge_id]
        distance += edge.distance_m
        light = 0.5 if edge.lit == "unknown" else float(edge.lit)
        light_evidence = float(edge.lit != "unknown")
        if edge.lit == "unknown" and edge.nearby_street_lamp:
            light, light_evidence = 0.75, 0.5
        sidewalk = 0.5 if edge.sidewalk == "unknown" else float(edge.sidewalk)
        score += edge.distance_m * (light_weight * light + sidewalk_weight * sidewalk)
        evidence += edge.distance_m * (light_weight * light_evidence + sidewalk_weight * (edge.sidewalk != "unknown"))
    return (score / distance, evidence / distance) if distance else (0.0, 0.0)


def rank_routes(
    graph: PedestrianGraph,
    candidates: dict[str, RouteResult],
    *,
    night_walk: bool,
    crime: CrimeGrid | None,
) -> list[RankedRoute]:
    fastest = candidates["fastest"]
    baseline_m = fastest.path_distance_m
    usable_crime = crime if night_walk and crime and crime.is_current() else None
    baseline_exposure = usable_crime.exposure(fastest.coordinates) if usable_crime else None
    seen: set[tuple[tuple[float, ...], ...]] = set()
    eligible: list[tuple[str, RouteResult, float, float, CrimeExposure | None, str | None]] = []

    for route_id, route in candidates.items():
        geometry = tuple(map(tuple, route.coordinates))
        if geometry in seen:
            continue
        seen.add(geometry)
        distance = route.path_distance_m
        if distance > baseline_m * (100 + NIGHT_DETOUR) / 100 + 1e-8:
            continue

        exposure = usable_crime.exposure(route.coordinates) if usable_crime else None
        reason = None
        if distance > baseline_m * (100 + STANDARD_DETOUR) / 100 + 1e-8:
            if not _qualifies_for_night_detour(baseline_exposure, exposure):
                continue
            reason = NIGHT_DETOUR_REASON

        score, coverage = _infrastructure(graph, route, night_walk)
        eligible.append((route_id, route, score, coverage, exposure, reason))

    # Crime scores are comparable only when the same feed covers the candidates.
    use_crime = bool(eligible) and all(
        exposure is not None and exposure.covered_fraction + 1e-8 >= MIN_COMPARABLE_COVERAGE
        for _, _, _, _, exposure, _ in eligible
    )
    ranked = []
    for route_id, route, score, coverage, exposure, reason in eligible:
        index = 100 * score
        if use_crime and exposure:
            index *= 1 - 0.25 * exposure.burden
        extra_m = max(0.0, route.path_distance_m - baseline_m)
        ranked.append(RankedRoute(
            route_id=route_id,
            route=route,
            safety_index=round(index, 1) if coverage >= MIN_SCORE_COVERAGE else None,
            evidence_coverage=round(coverage, 3),
            crime_coverage=round(exposure.covered_fraction, 3) if exposure else None,
            crime_used=use_crime,
            extra_distance_m=round(extra_m, 2),
            extra_time_min=round(max(0.0, route.estimated_time_min - fastest.estimated_time_min), 2),
            detour_pct=round(100 * extra_m / baseline_m, 1) if baseline_m else 0.0,
            detour_reason=reason,
        ))

    can_rank = sum(item.safety_index is not None for item in ranked) >= 2
    ranked.sort(key=lambda item: (
        -(item.safety_index if item.safety_index is not None else -1) if can_rank else 0,
        item.route.path_distance_m,
        item.route_id != "fastest",
        item.route_id,
    ))
    return ranked[:3]


def _qualifies_for_night_detour(
    shortest: CrimeExposure | None, alternative: CrimeExposure | None
) -> bool:
    return bool(
        shortest and alternative
        and min(shortest.covered_fraction, alternative.covered_fraction) + 1e-8 >= MIN_COMPARABLE_COVERAGE
        and shortest.high_incidence_m >= 100
        and alternative.high_incidence_m <= 0.5 * shortest.high_incidence_m
    )
