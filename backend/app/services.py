"""Build one routing snapshot from application-owned weather and report services."""

from __future__ import annotations

import logging
from dataclasses import dataclass

from backend.app.core.dynamic import DynamicRoutingContext, EdgeReportIndex
from backend.app.graph import Node, PedestrianGraph
from backend.app.reports import ReportStorageError, ReportsService
from backend.app.weather import WeatherResult, WeatherService

LOGGER = logging.getLogger(__name__)


@dataclass(frozen=True, slots=True)
class RouteSnapshot:
    context: DynamicRoutingContext
    weather: WeatherResult | None
    reports_available: bool


class RoutingEnvironment:
    def __init__(
        self,
        graph: PedestrianGraph,
        weather: WeatherService,
        reports: ReportsService,
        report_radius_m: float,
    ) -> None:
        self.weather = weather
        self.reports = reports
        self._edge_index = EdgeReportIndex(graph)
        self._report_radius_m = report_radius_m

    def snapshot(self, origin: Node, destination: Node, *, weather_aware: bool) -> RouteSnapshot:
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

        matches = self._edge_index.match(reports, self._report_radius_m, self.reports.clock())
        return RouteSnapshot(
            context=DynamicRoutingContext(weather.exposure_score if weather else 0.0, matches),
            weather=weather,
            reports_available=reports_available,
        )
