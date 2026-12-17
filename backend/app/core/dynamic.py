"""Request-scoped routing inputs and metric report-to-edge matching."""

from __future__ import annotations

import math
from collections import defaultdict
from collections.abc import Iterable, Mapping
from dataclasses import dataclass, field
from datetime import datetime
from types import MappingProxyType
from typing import Literal
from uuid import UUID

from backend.app.core.geo import EARTH_RADIUS_M
from backend.app.graph import PedestrianGraph

HazardCategory = Literal[
    "streetlight_not_working",
    "broken_pavement",
    "waterlogging",
    "obstructed_footpath",
    "isolated_path",
]


@dataclass(frozen=True, slots=True)
class CommunityReport:
    report_id: UUID
    category: HazardCategory
    severity: int
    lat: float
    lng: float
    description: str
    reported_at: datetime
    expires_at: datetime


@dataclass(frozen=True, slots=True)
class ReportImpact:
    report: CommunityReport
    factor: float

    def __post_init__(self) -> None:
        if not 0 <= self.factor <= 1:
            raise ValueError("Report impact must be between 0 and 1.")


@dataclass(frozen=True, slots=True)
class DynamicRoutingContext:
    weather_exposure: float = 0.0
    edge_reports: Mapping[str, ReportImpact] = field(default_factory=dict)

    def __post_init__(self) -> None:
        if not 0 <= self.weather_exposure <= 1:
            raise ValueError("Weather exposure must be between 0 and 1.")
        object.__setattr__(self, "edge_reports", MappingProxyType(dict(self.edge_reports)))


Point = tuple[float, float]


@dataclass(frozen=True, slots=True)
class _Segment:
    edge_id: str
    start: Point
    end: Point

    def distance_to(self, x: float, y: float) -> float:
        start_x, start_y = self.start
        dx, dy = self.end[0] - start_x, self.end[1] - start_y
        offset_x, offset_y = x - start_x, y - start_y
        length_squared = dx * dx + dy * dy
        fraction = (offset_x * dx + offset_y * dy) / length_squared if length_squared else 0.0
        fraction = min(1.0, max(0.0, fraction))
        return math.hypot(offset_x - fraction * dx, offset_y - fraction * dy)


class EdgeReportIndex:
    """Index every polyline segment on a local metric grid for the pilot area."""

    def __init__(self, graph: PedestrianGraph, cell_size_m: float = 100.0) -> None:
        south, west, north, east = graph.bounds
        self._lat0 = (south + north) / 2.0
        self._lng0 = (west + east) / 2.0
        self._lat_scale = math.radians(1) * EARTH_RADIUS_M
        self._lng_scale = self._lat_scale * math.cos(math.radians(self._lat0))
        self._cell_size = cell_size_m
        cells: dict[tuple[int, int], list[_Segment]] = defaultdict(list)
        for edge in graph.edges:
            points = [self._project(lat, lng) for lng, lat in edge.geometry]
            if len(points) < 2:
                points = [
                    self._project(graph.nodes[node_id].lat, graph.nodes[node_id].lng)
                    for node_id in (edge.source, edge.target)
                ]
            for start, end in zip(points, points[1:]):
                # Canonical orientation gives exact ties for reversed geometry.
                first, second = sorted((start, end))
                segment = _Segment(edge.edge_id, first, second)
                for key in self._cells_between(
                    first[0], min(first[1], second[1]), second[0], max(first[1], second[1])
                ):
                    cells[key].append(segment)
        self._segments = {key: tuple(segments) for key, segments in cells.items()}

    def _project(self, lat: float, lng: float) -> Point:
        return (lng - self._lng0) * self._lng_scale, (lat - self._lat0) * self._lat_scale

    def _cells_between(
        self, min_x: float, min_y: float, max_x: float, max_y: float
    ) -> Iterable[tuple[int, int]]:
        size = self._cell_size
        for x in range(math.floor(min_x / size), math.floor(max_x / size) + 1):
            for y in range(math.floor(min_y / size), math.floor(max_y / size) + 1):
                yield (x, y)

    def match(
        self, reports: Iterable[CommunityReport], radius_m: float, now: datetime
    ) -> dict[str, ReportImpact]:
        """Keep the strongest active observation per edge, including distance decay."""
        if not math.isfinite(radius_m) or radius_m <= 0:
            raise ValueError("Report influence radius must be positive and finite.")
        impacts: dict[str, ReportImpact] = {}
        for report in reports:
            if report.expires_at <= now:
                continue
            x, y = self._project(report.lat, report.lng)
            cells = self._cells_between(x - radius_m, y - radius_m, x + radius_m, y + radius_m)
            candidates = {segment for cell in cells for segment in self._segments.get(cell, ())}
            for segment in candidates:
                distance = segment.distance_to(x, y)
                if distance >= radius_m:
                    continue
                factor = (report.severity / 5.0) * (1.0 - distance / radius_m)
                current = impacts.get(segment.edge_id)
                if current is None or (factor, -report.report_id.int) > (
                    current.factor, -current.report.report_id.int
                ):
                    impacts[segment.edge_id] = ReportImpact(report, factor)
        return impacts
