"""Build the Madhapur, Hyderabad pedestrian network and facility datasets.

Usage:
    python -m data_pipeline.build_graph
"""

from __future__ import annotations

import json
import logging
import math
from pathlib import Path
from typing import Any, Literal, Mapping

import networkx as nx
import osmnx as ox
from osmnx._errors import InsufficientResponseError

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(message)s",
)
logger = logging.getLogger(__name__)

# Pilot bounding box for Madhapur, Hyderabad:
# South=17.435, West=78.375, North=17.460, East=78.405
# OSMnx 2.x expects (west, south, east, north).
MADHAPUR_BBOX: tuple[float, float, float, float] = (78.375, 17.435, 78.405, 17.460)
PLACE_QUERY = "Madhapur, Hyderabad, India"
SUPPORT_AMENITIES: list[str] = ["hospital", "clinic", "police", "pharmacy"]

DATA_DIR = Path(__file__).resolve().parent.parent / "data"

_LIT_TRUE = {"yes", "true", "24/7", "automatic", "sunset-sunrise", "dusk-dawn"}
_LIT_FALSE = {"no", "false", "disused", "none"}

_SIDEWALK_TRUE = {"both", "left", "right", "yes", "separate", "use_sidepath"}
_SIDEWALK_FALSE = {"no", "none"}

TagStatus = bool | Literal["unknown"]


def configure_osmnx() -> None:
    """Configure OSMnx to retain safety-relevant pedestrian tags."""
    extra_tags = [
        "lit",
        "sidewalk",
        "sidewalk:both",
        "sidewalk:left",
        "sidewalk:right",
        "footway",
    ]
    existing = list(ox.settings.useful_tags_way)
    for tag in extra_tags:
        if tag not in existing:
            existing.append(tag)
    ox.settings.useful_tags_way = existing
    ox.settings.timeout = 180
    ox.settings.use_cache = True


def _is_nan(value: Any) -> bool:
    return isinstance(value, float) and math.isnan(value)


def _normalize_tag_values(raw: Any) -> list[str]:
    """Convert scalar or sequence OSM tag values into clean lowercase strings."""
    if raw is None or _is_nan(raw):
        return []
    items = raw if isinstance(raw, (list, tuple, set)) else [raw]
    normalized: list[str] = []
    for item in items:
        if item is None or _is_nan(item):
            continue
        text = str(item).strip().lower()
        if text and text != "nan":
            normalized.append(text)
    return normalized


def parse_lit_tag(raw: Any) -> TagStatus:
    """Parse OSM 'lit' tag strictly: True, False, or 'unknown' when missing/ambiguous."""
    values = _normalize_tag_values(raw)
    if not values:
        return "unknown"
    if all(v in _LIT_TRUE for v in values):
        return True
    if all(v in _LIT_FALSE for v in values):
        return False
    return "unknown"


def parse_sidewalk_tag(edge_data: Mapping[str, Any]) -> TagStatus:
    """Parse OSM sidewalk tags strictly: True, False, or 'unknown' when missing."""
    has_positive = False
    has_negative = False

    for key in ("sidewalk", "sidewalk:both", "sidewalk:left", "sidewalk:right"):
        for val in _normalize_tag_values(edge_data.get(key)):
            if val in _SIDEWALK_TRUE:
                has_positive = True
            elif val in _SIDEWALK_FALSE:
                has_negative = True

    if "sidewalk" in _normalize_tag_values(edge_data.get("footway")):
        has_positive = True

    if has_positive:
        return True
    if has_negative:
        return False
    return "unknown"


def parse_road_type(raw: Any) -> str:
    """Normalize OSM 'highway' tag (scalar or list on simplified edges)."""
    values = _normalize_tag_values(raw)
    if not values:
        return "unknown"
    return ";".join(dict.fromkeys(values))


def haversine_m(lat1: float, lng1: float, lat2: float, lng2: float) -> float:
    """Compute great-circle distance between two WGS84 coordinates in meters."""
    radius_m = 6_371_000.0
    phi1, phi2 = math.radians(lat1), math.radians(lat2)
    d_phi = math.radians(lat2 - lat1)
    d_lambda = math.radians(lng2 - lng1)
    a = (
        math.sin(d_phi / 2.0) ** 2
        + math.cos(phi1) * math.cos(phi2) * math.sin(d_lambda / 2.0) ** 2
    )
    return 2.0 * radius_m * math.atan2(math.sqrt(a), math.sqrt(1.0 - a))


def _extract_edge_geometry(
    edge_data: Mapping[str, Any],
    u_node: Mapping[str, Any],
    v_node: Mapping[str, Any],
) -> list[list[float]]:
    """Extract [lng, lat] coordinate list for an edge."""
    geom = edge_data.get("geometry")
    if geom is not None and hasattr(geom, "coords"):
        coords = [[round(float(x), 7), round(float(y), 7)] for x, y in geom.coords]
        if len(coords) >= 2:
            return coords
    return [
        [round(float(u_node["x"]), 7), round(float(u_node["y"]), 7)],
        [round(float(v_node["x"]), 7), round(float(v_node["y"]), 7)],
    ]


def download_pedestrian_network(
    place_query: str = PLACE_QUERY,
    bbox: tuple[float, float, float, float] = MADHAPUR_BBOX,
) -> nx.MultiDiGraph:
    """Download simplified walk network via place query with bounding-box fallback."""
    try:
        logger.info("Attempting OSMnx place query: %s", place_query)
        graph = ox.graph_from_place(place_query, network_type="walk", simplify=True)
        if graph.number_of_nodes() >= 20 and graph.number_of_edges() >= 20:
            logger.info(
                "Downloaded place graph: %d nodes, %d edges",
                graph.number_of_nodes(),
                graph.number_of_edges(),
            )
            return graph
        logger.warning(
            "Place query returned too few elements (%d nodes); falling back to bbox %s",
            graph.number_of_nodes(),
            bbox,
        )
    except Exception as exc:
        logger.warning(
            "Place query failed (%s); falling back to Madhapur bbox %s",
            exc,
            bbox,
        )

    graph = ox.graph_from_bbox(bbox=bbox, network_type="walk", simplify=True)
    logger.info(
        "Downloaded bbox graph: %d nodes, %d edges",
        graph.number_of_nodes(),
        graph.number_of_edges(),
    )
    return graph


def _graph_bbox(graph: nx.MultiDiGraph) -> tuple[float, float, float, float]:
    """Return (west, south, east, north) bounding box covering all graph nodes."""
    xs = [float(data["x"]) for _, data in graph.nodes(data=True)]
    ys = [float(data["y"]) for _, data in graph.nodes(data=True)]
    return (min(xs), min(ys), max(xs), max(ys))


def _extract_feature_records(
    gdf: Any,
    category_col: str | None,
    fixed_category: str | None,
) -> list[dict[str, Any]]:
    """Convert an OSMnx features GeoDataFrame into clean JSON-serializable dicts."""
    records: list[dict[str, Any]] = []
    if gdf is None or gdf.empty:
        return records

    for idx, row in gdf.iterrows():
        geom = row.get("geometry")
        if geom is None or geom.is_empty:
            continue
        point = geom if geom.geom_type == "Point" else geom.representative_point()
        lat = round(float(point.y), 7)
        lng = round(float(point.x), 7)

        if fixed_category is not None:
            category = fixed_category
        else:
            raw_cat = row.get(category_col) if category_col else None
            cats = _normalize_tag_values(raw_cat)
            category = cats[0] if cats else "unknown"

        raw_name = row.get("name")
        name = None if (raw_name is None or _is_nan(raw_name) or not str(raw_name).strip()) else str(raw_name).strip()

        if isinstance(idx, tuple) and len(idx) >= 2:
            facility_id = f"{idx[0]}_{idx[1]}"
        else:
            facility_id = str(idx)

        records.append(
            {
                "facility_id": facility_id,
                "category": category,
                "name": name,
                "lat": lat,
                "lng": lng,
            }
        )
    return records


def fetch_facilities(bbox: tuple[float, float, float, float]) -> list[dict[str, Any]]:
    """Fetch support amenities and street lamps within bbox via osmnx.features_from_bbox."""
    facilities: list[dict[str, Any]] = []

    try:
        logger.info("Fetching support amenities %s in bbox %s", SUPPORT_AMENITIES, bbox)
        amenities_gdf = ox.features_from_bbox(
            bbox=bbox,
            tags={"amenity": SUPPORT_AMENITIES},
        )
        facilities.extend(
            _extract_feature_records(
                amenities_gdf,
                category_col="amenity",
                fixed_category=None,
            )
        )
    except InsufficientResponseError:
        logger.warning("No support amenities found in bbox %s", bbox)

    try:
        logger.info("Fetching highway=street_lamp features in bbox %s", bbox)
        lamps_gdf = ox.features_from_bbox(
            bbox=bbox,
            tags={"highway": "street_lamp"},
        )
        facilities.extend(
            _extract_feature_records(
                lamps_gdf,
                category_col=None,
                fixed_category="street_lamp",
            )
        )
    except InsufficientResponseError:
        logger.warning("No highway=street_lamp features found in bbox %s", bbox)

    # Deduplicate by facility_id while preserving order
    deduped: dict[str, dict[str, Any]] = {}
    for item in facilities:
        deduped.setdefault(item["facility_id"], item)
    result = list(deduped.values())
    logger.info("Extracted %d facilities/street lamps", len(result))
    return result


def serialize_graph_data(
    graph: nx.MultiDiGraph,
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """Convert NetworkX pedestrian graph into portable node and edge dictionaries."""
    nodes: list[dict[str, Any]] = []
    for node_id, data in graph.nodes(data=True):
        street_count = data.get("street_count")
        nodes.append(
            {
                "node_id": str(node_id),
                "lat": round(float(data["y"]), 7),
                "lng": round(float(data["x"]), 7),
                "street_count": int(street_count) if street_count is not None and not _is_nan(street_count) else None,
            }
        )

    edges: list[dict[str, Any]] = []
    skipped_zero_length = 0
    for u, v, key, data in graph.edges(keys=True, data=True):
        u_node = graph.nodes[u]
        v_node = graph.nodes[v]
        geometry = _extract_edge_geometry(data, u_node, v_node)

        raw_length = data.get("length")
        if raw_length is not None and not _is_nan(raw_length) and float(raw_length) > 0:
            distance_m = round(float(raw_length), 3)
        else:
            # Compute length along geometry coordinates as fallback
            total_m = sum(
                haversine_m(geometry[i][1], geometry[i][0], geometry[i + 1][1], geometry[i + 1][0])
                for i in range(len(geometry) - 1)
            )
            distance_m = round(total_m, 3)

        if distance_m <= 0:
            skipped_zero_length += 1
            continue

        edges.append(
            {
                "edge_id": f"{u}_{v}_{key}",
                "source": str(u),
                "target": str(v),
                "distance_m": distance_m,
                "road_type": parse_road_type(data.get("highway")),
                "lit": parse_lit_tag(data.get("lit")),
                "sidewalk": parse_sidewalk_tag(data),
                "geometry": geometry,
            }
        )

    if skipped_zero_length:
        logger.warning("Skipped %d degenerate zero-length edges", skipped_zero_length)

    return nodes, edges


def write_json(path: Path, payload: Any) -> None:
    """Write strictly valid JSON (forbidding NaN/Infinity)."""
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", encoding="utf-8") as f:
        json.dump(payload, f, indent=2, ensure_ascii=False, allow_nan=False)


def build_pipeline(output_dir: Path = DATA_DIR) -> None:
    """Run the full Phase 1 ingestion pipeline and save outputs to output_dir."""
    configure_osmnx()
    output_dir.mkdir(parents=True, exist_ok=True)

    graph = download_pedestrian_network()
    active_bbox = _graph_bbox(graph)
    facilities = fetch_facilities(active_bbox)
    nodes, edges = serialize_graph_data(graph)

    write_json(output_dir / "nodes.json", nodes)
    write_json(output_dir / "edges.json", edges)
    write_json(output_dir / "facilities.json", facilities)
    ox.save_graphml(graph, filepath=output_dir / "pedestrian_network.graphml")

    logger.info(
        "Saved Phase 1 outputs to %s (nodes=%d, edges=%d, facilities=%d)",
        output_dir,
        len(nodes),
        len(edges),
        len(facilities),
    )


if __name__ == "__main__":
    build_pipeline()
