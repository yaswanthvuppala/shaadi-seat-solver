"""Build one routing snapshot from application-owned weather and report services."""

from __future__ import annotations

import logging
import math
from dataclasses import dataclass
from functools import cache

from backend.app.core.dynamic import DynamicRoutingContext, EdgeReportIndex
from backend.app.core.geo import EARTH_RADIUS_M
from backend.app.core.night_crime import CrimeGrid
from backend.app.core.ranking import RankedRoute, rank_routes
from backend.app.core.routing import (
    AlgorithmName, RouteProfileName, RouteResult, RoutingPreferences, compute_route_profiles, route_single_profile,
)
from backend.app.graph import DEFAULT_MAX_SNAP_DISTANCE_M, Edge, Node, SnapResult
from backend.app.metros import METRO_SNAP_DISTANCE_M, PILOT_ID, CityArea, CityNetwork
from backend.app.reports import ReportStorageError, ReportsService
from backend.app.weather import WeatherResult, WeatherService

LOGGER = logging.getLogger(__name__)


@dataclass(frozen=True, slots=True)
class RouteSnapshot:
    context: DynamicRoutingContext
    weather: WeatherResult | None
    reports_available: bool


@dataclass(frozen=True, slots=True)
class PlannedRoutes:
    origin: SnapResult
    destination: SnapResult
    snapshot: RouteSnapshot
    profiles: dict[RouteProfileName, RouteResult]
    ranked: list[RankedRoute]
    crime: CrimeGrid | None


class RoutingEnvironment:
    def __init__(
        self,
        report_index: EdgeReportIndex,
        weather: WeatherService,
        reports: ReportsService,
        report_radius_m: float,
    ) -> None:
        self.weather = weather
        self.reports = reports
        self._edge_index = report_index
        self._report_radius_m = report_radius_m

    def plan(
        self,
        area: CityArea,
        network: CityNetwork,
        origin: tuple[float, float],
        destination: tuple[float, float],
        *,
        preferences: RoutingPreferences,
        algorithm: AlgorithmName,
        night_walk: bool,
    ) -> PlannedRoutes:
        graph = network.graph
        if area.id == PILOT_ID:
            start = graph.nearest_node(*origin, max_distance_m=DEFAULT_MAX_SNAP_DISTANCE_M)
            finish = graph.nearest_node(*destination, max_distance_m=DEFAULT_MAX_SNAP_DISTANCE_M)
        else:
            start, finish = graph.connected_snap_pair(origin, destination, METRO_SNAP_DISTANCE_M, 50.0)
        snapshot = self.snapshot(
            start.node, finish.node, weather_aware=preferences.weather_aware, network=network
        )
        profiles = compute_route_profiles(
            graph, start.node.node_id, finish.node.node_id,
            preferences=preferences, algorithm=algorithm, context=snapshot.context,
        )
        shortest = profiles["fastest"]
        candidates: dict[str, RouteResult] = dict(profiles)
        crime = network.crime if night_walk and network.crime and network.crime.is_current() else None
        if shortest.edge_ids:
            overlap = {graph.edges_by_id[edge_id].geometry for edge_id in shortest.edge_ids}

            @cache
            def penalty(edge: Edge) -> float:
                overlap_penalty = 0.5 if edge.geometry in overlap else 0.0
                crime_penalty = 0.0
                if crime:
                    exposure = crime.exposure([list(point) for point in edge.geometry])
                    crime_penalty = exposure.burden * exposure.covered_fraction
                return edge.distance_m * (overlap_penalty + crime_penalty)

            candidates["alternative"] = route_single_profile(
                graph, start.node.node_id, finish.node.node_id, profiles["balanced"].weights,
                profile="balanced", algorithm=algorithm, walking_speed_mps=preferences.walking_speed_mps,
                baseline_distance_m=shortest.distance_m, context=snapshot.context, search_penalty=penalty,
            )

        ranked = rank_routes(graph, candidates, night_walk=night_walk, crime=crime)
        return PlannedRoutes(start, finish, snapshot, profiles, ranked, crime)

    def snapshot(
        self, origin: Node, destination: Node, *, weather_aware: bool,
        network: CityNetwork | None = None,
    ) -> RouteSnapshot:
        weather = None
        if weather_aware:
            weather = self.weather.get(
                (origin.lat + destination.lat) / 2.0, (origin.lng + destination.lng) / 2.0
            )
        try:
            reports = self.reports.active()
        except ReportStorageError:
            LOGGER.warning("Community report storage unavailable for routing", exc_info=True)
            reports_available = False
            reports = []
        else:
            reports_available = True

        if reports and network is not None:
            south, west, north, east = network.graph.bounds
            lat_margin = math.degrees(self._report_radius_m / EARTH_RADIUS_M)
            lng_margin = lat_margin / math.cos(math.radians(max(abs(south), abs(north))))
            reports = [
                report for report in reports
                if south - lat_margin <= report.lat <= north + lat_margin
                and west - lng_margin <= report.lng <= east + lng_margin
            ]
        matches = {}
        if reports:
            index = network.report_index if network is not None else self._edge_index
            matches = index.match(reports, self._report_radius_m, self.reports.clock())
        return RouteSnapshot(
            context=DynamicRoutingContext(weather.exposure_score if weather else 0.0, matches),
            weather=weather,
            reports_available=reports_available,
        )
