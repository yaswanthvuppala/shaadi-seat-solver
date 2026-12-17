"""WGS84 distance and snapping primitives."""

from __future__ import annotations

import math
from collections.abc import Iterable
from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from backend.app.graph import Node

EARTH_RADIUS_M = 6_371_000.0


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
