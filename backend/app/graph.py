"""In-memory pedestrian graph loader and Haversine spatial helpers.

Pure Python module with zero web-framework imports so routing primitives
remain portable. Supports loading dataset JSON files from either local disk
or an Amazon S3 URI via the ``DATA_SOURCE`` environment variable.
"""

from __future__ import annotations

import json
import math
import os
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Literal, Mapping, Sequence
from urllib.parse import unquote, urlparse

EARTH_RADIUS_M = 6_371_000.0
DEFAULT_DATA_DIR = Path(__file__).resolve().parent.parent.parent / "data"
DEFAULT_MAX_SNAP_DISTANCE_M = 1_000.0
STREET_LAMP_PROXIMITY_M = 35.0

TagStatus = bool | Literal["unknown"]


class OutOfBoundsError(ValueError):
    """Raised when coordinates fall outside the supported network coverage area."""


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


@dataclass(frozen=True, slots=True)
class Node:
    """Pedestrian network intersection or endpoint node."""

    node_id: str
    lat: float
    lng: float
    street_count: int | None = None


@dataclass(frozen=True, slots=True)
class Edge:
    """Directed pedestrian network segment with safety-relevant attributes."""

    edge_id: str
    source: str
    target: str
    distance_m: float
    road_type: str
    lit: TagStatus
    sidewalk: TagStatus
    geometry: tuple[tuple[float, float], ...]
    haversine_length_m: float
    nearest_facility_m: float | None = None
    nearby_street_lamp: bool = False


@dataclass(frozen=True, slots=True)
class Facility:
    """Support amenity or street-lighting point feature."""

    facility_id: str
    category: str
    name: str | None
    lat: float
    lng: float


@dataclass(frozen=True, slots=True)
class SnapResult:
    """Result of snapping a WGS84 coordinate to the nearest graph node."""

    node: Node
    distance_m: float


@dataclass(frozen=True, slots=True)
class NearbyFacility:
    """Facility paired with its Haversine distance from a query coordinate."""

    facility: Facility
    distance_m: float


def _parse_tag_status(raw: Any) -> TagStatus:
    """Normalize boolean / 'unknown' OSM tag values."""
    if isinstance(raw, bool):
        return raw
    if isinstance(raw, str):
        normalized = raw.strip().lower()
        if normalized == "true":
            return True
        if normalized == "false":
            return False
    return "unknown"


def _edge_midpoint(
    geometry: Sequence[Sequence[float]],
    source_node: Node,
    target_node: Node,
) -> tuple[float, float]:
    """Return (lat, lng) midpoint along an edge geometry or endpoint average."""
    if len(geometry) >= 2:
        mid_idx = len(geometry) // 2
        if len(geometry) % 2 == 1:
            lng, lat = geometry[mid_idx]
            return float(lat), float(lng)
        lng1, lat1 = geometry[mid_idx - 1]
        lng2, lat2 = geometry[mid_idx]
        return (float(lat1) + float(lat2)) / 2.0, (float(lng1) + float(lng2)) / 2.0
    return (
        (source_node.lat + target_node.lat) / 2.0,
        (source_node.lng + target_node.lng) / 2.0,
    )


class PedestrianGraph:
    """In-memory directed pedestrian graph and facility index."""

    def __init__(
        self,
        nodes_data: Sequence[Mapping[str, Any]],
        edges_data: Sequence[Mapping[str, Any]],
        facilities_data: Sequence[Mapping[str, Any]],
    ) -> None:
        self.nodes: dict[str, Node] = {}
        for item in nodes_data:
            node = Node(
                node_id=str(item["node_id"]),
                lat=float(item["lat"]),
                lng=float(item["lng"]),
                street_count=(
                    int(item["street_count"])
                    if item.get("street_count") is not None
                    else None
                ),
            )
            self.nodes[node.node_id] = node

        if not self.nodes:
            raise ValueError("Cannot construct PedestrianGraph from empty nodes dataset.")

        lats = [n.lat for n in self.nodes.values()]
        lngs = [n.lng for n in self.nodes.values()]
        self.bounds: tuple[float, float, float, float] = (
            min(lats),
            min(lngs),
            max(lats),
            max(lngs),
        )

        self.facilities: list[Facility] = [
            Facility(
                facility_id=str(item["facility_id"]),
                category=str(item.get("category") or "unknown").strip().lower(),
                name=str(item["name"]).strip() if item.get("name") else None,
                lat=float(item["lat"]),
                lng=float(item["lng"]),
            )
            for item in facilities_data
        ]

        support_facilities = [f for f in self.facilities if f.category != "street_lamp"]
        street_lamps = [f for f in self.facilities if f.category == "street_lamp"]

        self.edges: list[Edge] = []
        self.edges_by_id: dict[str, Edge] = {}
        self.adjacency: dict[str, list[Edge]] = {node_id: [] for node_id in self.nodes}

        for item in edges_data:
            source_id = str(item["source"])
            target_id = str(item["target"])
            if source_id not in self.nodes or target_id not in self.nodes:
                continue

            source_node = self.nodes[source_id]
            target_node = self.nodes[target_id]

            raw_geom = item.get("geometry") or [
                [source_node.lng, source_node.lat],
                [target_node.lng, target_node.lat],
            ]
            geometry = tuple((float(pt[0]), float(pt[1])) for pt in raw_geom)

            mid_lat, mid_lng = _edge_midpoint(geometry, source_node, target_node)
            nearest_facility_m: float | None = None
            if support_facilities:
                nearest_facility_m = min(
                    haversine_m(mid_lat, mid_lng, fac.lat, fac.lng)
                    for fac in support_facilities
                )

            nearby_lamp = any(
                haversine_m(mid_lat, mid_lng, lamp.lat, lamp.lng)
                <= STREET_LAMP_PROXIMITY_M
                for lamp in street_lamps
            )

            hav_len = haversine_m(
                source_node.lat,
                source_node.lng,
                target_node.lat,
                target_node.lng,
            )

            edge = Edge(
                edge_id=str(item["edge_id"]),
                source=source_id,
                target=target_id,
                distance_m=float(item["distance_m"]),
                road_type=str(item.get("road_type") or "unknown").strip().lower(),
                lit=_parse_tag_status(item.get("lit")),
                sidewalk=_parse_tag_status(item.get("sidewalk")),
                geometry=geometry,
                haversine_length_m=hav_len,
                nearest_facility_m=nearest_facility_m,
                nearby_street_lamp=nearby_lamp,
            )
            self.edges.append(edge)
            self.edges_by_id[edge.edge_id] = edge
            self.adjacency[source_id].append(edge)

    def nearest_node(
        self,
        lat: float,
        lng: float,
        max_distance_m: float | None = DEFAULT_MAX_SNAP_DISTANCE_M,
    ) -> SnapResult:
        """Snap (lat, lng) to the closest graph node using Haversine distance."""
        best_node: Node | None = None
        best_distance = math.inf

        for node in self.nodes.values():
            dist = haversine_m(lat, lng, node.lat, node.lng)
            if dist < best_distance:
                best_distance = dist
                best_node = node

        if best_node is None:
            raise ValueError("Graph contains no nodes for snapping.")

        if max_distance_m is not None and best_distance > max_distance_m:
            raise OutOfBoundsError(
                f"Coordinate ({lat:.6f}, {lng:.6f}) is outside the network coverage area "
                f"(nearest node is {best_distance:.1f} m away; max allowed is {max_distance_m:.1f} m)."
            )

        return SnapResult(node=best_node, distance_m=best_distance)

    def snap_to_nearest_node(
        self,
        lat: float,
        lng: float,
        max_distance_m: float | None = DEFAULT_MAX_SNAP_DISTANCE_M,
    ) -> tuple[Node, float]:
        """Compatibility helper returning ``(node, distance_m)``."""
        snap = self.nearest_node(lat, lng, max_distance_m=max_distance_m)
        return snap.node, snap.distance_m

    def nearby_facilities(
        self,
        lat: float,
        lng: float,
        radius_m: float = 500.0,
        category: str | None = None,
    ) -> list[NearbyFacility]:
        """Return facilities within ``radius_m`` sorted by ascending distance."""
        normalized_cat = category.strip().lower() if category else None
        matches: list[NearbyFacility] = []

        for fac in self.facilities:
            if normalized_cat and fac.category != normalized_cat:
                continue
            dist = haversine_m(lat, lng, fac.lat, fac.lng)
            if dist <= radius_m:
                matches.append(NearbyFacility(facility=fac, distance_m=dist))

        matches.sort(key=lambda item: (item.distance_m, item.facility.facility_id))
        return matches


def _load_json_local(directory: Path, filename: str) -> Any:
    path = directory / filename
    if not path.exists():
        raise FileNotFoundError(f"Required graph dataset file not found: {path}")
    with path.open("r", encoding="utf-8") as handle:
        return json.load(handle)


def _parse_s3_uri(uri: str) -> tuple[str, str]:
    parsed = urlparse(uri)
    if parsed.scheme != "s3" or not parsed.netloc:
        raise ValueError(f"Invalid S3 DATA_SOURCE URI: {uri!r}")
    bucket = parsed.netloc
    prefix = parsed.path.strip("/")
    return bucket, prefix


def _load_json_s3(uri: str, filename: str, s3_client: Any | None = None) -> Any:
    bucket, prefix = _parse_s3_uri(uri)
    key = f"{prefix}/{filename}" if prefix else filename

    if s3_client is None:
        try:
            import boto3  # type: ignore[import-not-found]
        except ImportError as exc:
            raise RuntimeError(
                "boto3 must be installed to load graph datasets from an S3 DATA_SOURCE."
            ) from exc
        s3_client = boto3.client("s3")

    response = s3_client.get_object(Bucket=bucket, Key=key)
    raw_bytes = response["Body"].read()
    return json.loads(raw_bytes.decode("utf-8"))


def resolve_data_source(data_source: str | Path | None = None) -> str:
    """Resolve the active data source from explicit argument or DATA_SOURCE env var."""
    if data_source is not None:
        value = str(data_source).strip()
        if value:
            return value
    env_value = os.getenv("DATA_SOURCE", "").strip()
    if env_value:
        return env_value
    return str(DEFAULT_DATA_DIR)


def load_graph(
    data_source: str | Path | None = None,
    *,
    s3_client: Any | None = None,
) -> PedestrianGraph:
    """Load nodes, edges, and facilities from local disk or an S3 URI into memory."""
    resolved = resolve_data_source(data_source)

    if resolved.startswith("s3://"):
        nodes_data = _load_json_s3(resolved, "nodes.json", s3_client=s3_client)
        edges_data = _load_json_s3(resolved, "edges.json", s3_client=s3_client)
        facilities_data = _load_json_s3(resolved, "facilities.json", s3_client=s3_client)
        return PedestrianGraph(nodes_data, edges_data, facilities_data)

    if resolved.startswith("file://"):
        parsed = urlparse(resolved)
        path_str = unquote(parsed.path)
        if os.name == "nt" and path_str.startswith("/") and len(path_str) > 2 and path_str[2] == ":":
            path_str = path_str[1:]
        local_dir = Path(path_str)
    else:
        local_dir = Path(resolved)

    nodes_data = _load_json_local(local_dir, "nodes.json")
    edges_data = _load_json_local(local_dir, "edges.json")
    facilities_data = _load_json_local(local_dir, "facilities.json")
    return PedestrianGraph(nodes_data, edges_data, facilities_data)
