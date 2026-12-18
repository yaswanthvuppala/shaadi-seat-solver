"""WGS84 distance and snapping primitives."""

from __future__ import annotations

import math
from collections import defaultdict
from collections.abc import Iterable, Iterator
from typing import TYPE_CHECKING, Protocol

if TYPE_CHECKING:
    from backend.app.graph import Node

EARTH_RADIUS_M = 6_371_000.0


class Located(Protocol):
    @property
    def lat(self) -> float: ...

    @property
    def lng(self) -> float: ...


class PointIndex[T: Located]:
    """Narrow geographic radius queries before exact Haversine distance checks."""

    cell_size = 0.005

    def __init__(self, points: Iterable[T]) -> None:
        self.points = tuple(points)
        self.cells: dict[tuple[int, int], list[T]] = defaultdict(list)
        for point in self.points:
            self.cells[self.cell(point.lat), self.cell(point.lng)].append(point)

    def cell(self, value: float) -> int:
        return math.floor(value / self.cell_size)

    def within(self, lat: float, lng: float, radius_m: float) -> Iterator[tuple[T, float]]:
        angular = radius_m / EARTH_RADIUS_M
        lat_delta = math.degrees(angular)
        lng_delta = 180.0
        if abs(lat) + lat_delta < 90:
            lng_delta = math.degrees(math.asin(min(1.0, math.sin(angular) / math.cos(math.radians(lat)))))
        south, north = self.cell(lat - lat_delta), self.cell(lat + lat_delta)
        west, east = self.cell(lng - lng_delta), self.cell(lng + lng_delta)
        cells_to_check = (north - south + 1) * (east - west + 1)
        if abs(lng) + lng_delta >= 180 or cells_to_check > len(self.points):
            points = iter(self.points)
        else:
            points = (
                point
                for row in range(south, north + 1)
                for column in range(west, east + 1)
                for point in self.cells.get((row, column), ())
            )
        for point in points:
            distance = haversine_m(lat, lng, point.lat, point.lng)
            if distance <= radius_m:
                yield point, distance


def haversine_m(lat1: float, lng1: float, lat2: float, lng2: float) -> float:
    """Compute great-circle distance between two WGS84 coordinates in meters."""
    phi1 = math.radians(lat1)
    phi2 = math.radians(lat2)
    d_phi = math.radians(lat2 - lat1)
    d_lambda = math.radians(lng2 - lng1)
    a = (
        math.sin(d_phi / 2.0) ** 2
        + math.cos(phi1) * math.cos(phi2) * math.sin(d_lambda / 2.0) ** 2
    )
    a = min(1.0, max(0.0, a))
    return 2.0 * EARTH_RADIUS_M * math.atan2(math.sqrt(a), math.sqrt(1.0 - a))


def nearest_node(
    lat: float, lng: float, nodes: Iterable[Node]
) -> tuple[Node, float]:
    """Choose the first closest node and return its distance in meters."""
    best_node = None
    best_distance = math.inf
    for node in nodes:
        distance = haversine_m(lat, lng, node.lat, node.lng)
        if distance < best_distance:
            best_node, best_distance = node, distance
    if best_node is None:
        raise ValueError("Graph contains no nodes for snapping.")
    return best_node, best_distance
