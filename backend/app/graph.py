"""In-memory pedestrian graph loader and Haversine spatial helpers.

Pure Python module with zero web-framework imports so routing primitives
remain portable. Supports loading dataset JSON files from either local disk
or an Amazon S3 URI via the ``DATA_SOURCE`` environment variable.
"""

from __future__ import annotations

import json
import math
import os
from collections.abc import Iterable, Iterator
from contextlib import closing
from dataclasses import dataclass
from functools import cached_property
from pathlib import Path
from typing import Any, Literal, Mapping, Sequence
from urllib.parse import unquote, urlparse

from backend.app.core.geo import EARTH_RADIUS_M as EARTH_RADIUS_M
from backend.app.core.geo import haversine_m as haversine_m
from backend.app.core.geo import PointIndex, nearest_node

DEFAULT_DATA_DIR = Path(__file__).resolve().parent.parent.parent / "data"
DEFAULT_MAX_SNAP_DISTANCE_M = 1_000.0
STREET_LAMP_PROXIMITY_M = 35.0

TagStatus = bool | Literal["unknown"]


class OutOfBoundsError(ValueError):
    """Raised when coordinates fall outside the supported network coverage area."""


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
        nodes_data: Iterable[Mapping[str, Any]],
        edges_data: Iterable[Mapping[str, Any]],
        facilities_data: Iterable[Mapping[str, Any]],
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
        self._node_index = PointIndex(self.nodes.values())
        self._node_order = {node_id: index for index, node_id in enumerate(self.nodes)}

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

        self._facility_index = PointIndex(self.facilities)
        self._support_index = PointIndex(f for f in self.facilities if f.category != "street_lamp")
        lamp_index = PointIndex(f for f in self.facilities if f.category == "street_lamp")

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
            nearest_facility_m = self._nearest_support_distance(mid_lat, mid_lng)
            nearby_lamp = next(lamp_index.within(mid_lat, mid_lng, STREET_LAMP_PROXIMITY_M), None) is not None

            hav_len = haversine_m(
                source_node.lat,
                source_node.lng,
                target_node.lat,
                target_node.lng,
            )

            distance_m = float(item["distance_m"])
            if not math.isfinite(distance_m) or distance_m < 0:
                raise ValueError(f"Invalid length for edge {item['edge_id']!r}.")

            edge = Edge(
                edge_id=str(item["edge_id"]),
                source=source_id,
                target=target_id,
                distance_m=distance_m,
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

        self.distance_lower_bound_per_m = min(
            (edge.distance_m / edge.haversine_length_m for edge in self.edges if edge.haversine_length_m > 0),
            default=0.0,
        )

    def _nearest_support_distance(self, lat: float, lng: float) -> float | None:
        if not self._support_index.points:
            return None
        for radius in (800.0, 2_400.0, 7_200.0):
            best = min(
                (distance for _, distance in self._support_index.within(lat, lng, radius)),
                default=None,
            )
            if best is not None:
                return best
        return min(haversine_m(lat, lng, facility.lat, facility.lng) for facility in self._support_index.points)

    def nearby_support_ids(self, lat: float, lng: float, radius_m: float) -> set[str]:
        return {facility.facility_id for facility, _ in self._support_index.within(lat, lng, radius_m)}

    def nearest_node(
        self,
        lat: float,
        lng: float,
        max_distance_m: float | None = DEFAULT_MAX_SNAP_DISTANCE_M,
    ) -> SnapResult:
        """Snap (lat, lng) to the closest graph node using Haversine distance."""
        if max_distance_m is not None:
            candidate = min(
                self._node_index.within(lat, lng, max_distance_m),
                key=lambda match: (match[1], self._node_order[match[0].node_id]),
                default=None,
            )
            if candidate is not None:
                return SnapResult(*candidate)

        best_node, best_distance = nearest_node(lat, lng, self.nodes.values())

        if max_distance_m is not None and best_distance > max_distance_m:
            raise OutOfBoundsError(
                f"Coordinate ({lat:.6f}, {lng:.6f}) is outside the network coverage area "
                f"(nearest node is {best_distance:.1f} m away; max allowed is {max_distance_m:.1f} m)."
            )

        return SnapResult(node=best_node, distance_m=best_distance)

    @cached_property
    def _walking_components(self) -> dict[str, str]:
        """Group nodes connected by pedestrian segments in either direction."""
        parents = {node_id: node_id for node_id in self.nodes}
        counts = dict.fromkeys(self.nodes, 1)

        def root(node_id: str) -> str:
            while parents[node_id] != node_id:
                parents[node_id] = parents[parents[node_id]]
                node_id = parents[node_id]
            return node_id

        for edge in self.edges:
            source, target = root(edge.source), root(edge.target)
            if source == target:
                continue
            if counts[source] < counts[target]:
                source, target = target, source
            parents[target] = source
            counts[source] += counts[target]
        return {node_id: root(node_id) for node_id in self.nodes}

    def connected_snap_pair(
        self,
        origin: tuple[float, float],
        destination: tuple[float, float],
        max_distance_m: float,
        extra_distance_m: float,
    ) -> tuple[SnapResult, SnapResult]:
        """Try nearby points on a shared walking component when the first snaps are isolated."""
        first = self.nearest_node(*origin, max_distance_m=max_distance_m)
        last = self.nearest_node(*destination, max_distance_m=max_distance_m)
        components = self._walking_components
        if components[first.node.node_id] == components[last.node.node_id]:
            return first, last

        def nearest_by_component(coordinate: tuple[float, float], initial: SnapResult) -> dict[str, SnapResult]:
            radius = min(max_distance_m, initial.distance_m + extra_distance_m)
            matches = sorted(
                self._node_index.within(*coordinate, radius),
                key=lambda item: (item[1], self._node_order[item[0].node_id]),
            )
            result: dict[str, SnapResult] = {}
            for node, distance in matches:
                result.setdefault(components[node.node_id], SnapResult(node, distance))
            return result

        starts = nearest_by_component(origin, first)
        ends = nearest_by_component(destination, last)
        pairs = [
            (start, ends[component])
            for component, start in starts.items()
            if component in ends and start.node.node_id != ends[component].node.node_id
        ]
        return min(pairs, key=lambda pair: pair[0].distance_m + pair[1].distance_m, default=(first, last))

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

        for fac, dist in self._facility_index.within(lat, lng, radius_m):
            if normalized_cat and fac.category != normalized_cat:
                continue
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


def _stream_graph_rows(directory: str | Path, filename: str, s3_client: Any | None = None) -> Iterator[Mapping[str, Any]]:
    import ijson

    if isinstance(directory, str):
        bucket, prefix = _parse_s3_uri(directory)
        key = f"{prefix}/{filename}" if prefix else filename
        with closing(s3_client.get_object(Bucket=bucket, Key=key)["Body"]) as body:
            yield from ijson.items(body, "item", use_float=True)
    else:
        with (directory / filename).open("rb") as handle:
            yield from ijson.items(handle, "item", use_float=True)


def load_graph(
    data_source: str | Path | None = None,
    *,
    s3_client: Any | None = None,
    stream: bool = False,
) -> PedestrianGraph:
    """Load nodes, edges, and facilities from local disk or an S3 URI into memory."""
    resolved = resolve_data_source(data_source)

    if resolved.startswith("s3://"):
        if stream:
            if s3_client is None:
                import boto3

                with closing(boto3.client("s3")) as client:
                    return load_graph(resolved, s3_client=client, stream=True)
            return PedestrianGraph(
                _stream_graph_rows(resolved, "nodes.json", s3_client),
                _stream_graph_rows(resolved, "edges.json", s3_client),
                _stream_graph_rows(resolved, "facilities.json", s3_client),
            )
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

    if stream:
        return PedestrianGraph(
            _stream_graph_rows(local_dir, "nodes.json"),
            _stream_graph_rows(local_dir, "edges.json"),
            _stream_graph_rows(local_dir, "facilities.json"),
        )

    nodes_data = _load_json_local(local_dir, "nodes.json")
    edges_data = _load_json_local(local_dir, "edges.json")
    facilities_data = _load_json_local(local_dir, "facilities.json")
    return PedestrianGraph(nodes_data, edges_data, facilities_data)
