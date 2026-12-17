"""Verification tests for WarmRoute Phase 1 OSMnx data outputs."""

from __future__ import annotations

import json
import math
from pathlib import Path
from typing import Any

import pytest

from data_pipeline.build_graph import parse_lit_tag, parse_sidewalk_tag

DATA_DIR = Path(__file__).resolve().parent.parent / "data"
NODES_PATH = DATA_DIR / "nodes.json"
EDGES_PATH = DATA_DIR / "edges.json"
FACILITIES_PATH = DATA_DIR / "facilities.json"
GRAPHML_PATH = DATA_DIR / "pedestrian_network.graphml"

# Greater Hyderabad / Madhapur sanity bounds
HYD_LAT_MIN, HYD_LAT_MAX = 17.20, 17.60
HYD_LNG_MIN, HYD_LNG_MAX = 78.20, 78.60
VALID_FACILITY_CATEGORIES = {"hospital", "clinic", "police", "pharmacy", "street_lamp"}


def _load_json(path: Path) -> Any:
    assert path.exists(), f"Missing expected dataset file: {path}"
    assert path.stat().st_size > 0, f"Dataset file is empty: {path}"
    with path.open("r", encoding="utf-8") as f:
        return json.load(f)


def _is_bool_or_unknown(value: Any) -> bool:
    return type(value) is bool or value == "unknown"


def test_required_output_files_exist_and_non_empty() -> None:
    for path in (NODES_PATH, EDGES_PATH, FACILITIES_PATH, GRAPHML_PATH):
        assert path.exists(), f"Expected file does not exist: {path}"
        assert path.stat().st_size > 0, f"Expected file is empty: {path}"


def test_json_datasets_are_non_empty_lists() -> None:
    for path in (NODES_PATH, EDGES_PATH, FACILITIES_PATH):
        data = _load_json(path)
        assert isinstance(data, list), f"{path.name} must contain a JSON array"
        assert len(data) > 0, f"{path.name} must be non-empty"


def test_nodes_and_facilities_have_valid_hyderabad_bounds() -> None:
    nodes = _load_json(NODES_PATH)
    facilities = _load_json(FACILITIES_PATH)

    for node in nodes:
        lat, lng = node["lat"], node["lng"]
        assert HYD_LAT_MIN <= lat <= HYD_LAT_MAX, f"Node {node['node_id']} lat out of bounds: {lat}"
        assert HYD_LNG_MIN <= lng <= HYD_LNG_MAX, f"Node {node['node_id']} lng out of bounds: {lng}"

    for fac in facilities:
        lat, lng = fac["lat"], fac["lng"]
        assert HYD_LAT_MIN <= lat <= HYD_LAT_MAX, f"Facility {fac['facility_id']} lat out of bounds: {lat}"
        assert HYD_LNG_MIN <= lng <= HYD_LNG_MAX, f"Facility {fac['facility_id']} lng out of bounds: {lng}"
        assert fac["category"] in VALID_FACILITY_CATEGORIES, f"Unexpected facility category: {fac['category']}"


def test_edges_reference_existing_nodes_and_valid_geometry() -> None:
    nodes = _load_json(NODES_PATH)
    edges = _load_json(EDGES_PATH)

    node_ids = {n["node_id"] for n in nodes}
    assert len(node_ids) == len(nodes), "Duplicate node_id values found in nodes.json"

    edge_ids: set[str] = set()
    for edge in edges:
        edge_id = edge["edge_id"]
        assert edge_id not in edge_ids, f"Duplicate edge_id: {edge_id}"
        edge_ids.add(edge_id)

        assert edge["source"] in node_ids, f"Edge {edge_id} missing source node {edge['source']}"
        assert edge["target"] in node_ids, f"Edge {edge_id} missing target node {edge['target']}"

        distance_m = edge["distance_m"]
        assert isinstance(distance_m, (int, float)) and not isinstance(distance_m, bool)
        assert distance_m > 0, f"Edge {edge_id} has non-positive distance_m: {distance_m}"

        assert isinstance(edge["road_type"], str) and len(edge["road_type"]) > 0

        geom = edge["geometry"]
        assert isinstance(geom, list) and len(geom) >= 2, f"Edge {edge_id} invalid geometry"
        for coord in geom:
            assert isinstance(coord, list) and len(coord) == 2
            lng, lat = coord
            assert HYD_LNG_MIN <= lng <= HYD_LNG_MAX
            assert HYD_LAT_MIN <= lat <= HYD_LAT_MAX


def test_missing_lit_and_sidewalk_tags_are_explicitly_unknown() -> None:
    edges = _load_json(EDGES_PATH)

    for edge in edges:
        assert _is_bool_or_unknown(edge["lit"]), f"Invalid lit value on {edge['edge_id']}: {edge['lit']!r}"
        assert _is_bool_or_unknown(edge["sidewalk"]), (
            f"Invalid sidewalk value on {edge['edge_id']}: {edge['sidewalk']!r}"
        )

    # Real OSM data in Madhapur has segments without lit tags; verify they are "unknown", not False
    assert any(edge["lit"] == "unknown" for edge in edges), (
        "Expected at least some edges with missing 'lit' tag to be recorded as 'unknown'"
    )


@pytest.mark.parametrize(
    ("raw_value", "expected"),
    [
        (None, "unknown"),
        (float("nan"), "unknown"),
        ("", "unknown"),
        ("yes", True),
        ("no", False),
        (["yes", "24/7"], True),
        (["yes", "no"], "unknown"),
    ],
)
def test_parse_lit_tag_contract(raw_value: Any, expected: Any) -> None:
    result = parse_lit_tag(raw_value)
    assert result == expected
    assert type(result) is type(expected)


@pytest.mark.parametrize(
    ("edge_tags", "expected"),
    [
        ({}, "unknown"),
        ({"sidewalk": None}, "unknown"),
        ({"sidewalk": math.nan}, "unknown"),
        ({"sidewalk": "both"}, True),
        ({"sidewalk:left": "yes"}, True),
        ({"footway": "sidewalk"}, True),
        ({"sidewalk": "no"}, False),
    ],
)
def test_parse_sidewalk_tag_contract(edge_tags: dict[str, Any], expected: Any) -> None:
    result = parse_sidewalk_tag(edge_tags)
    assert result == expected
    assert type(result) is type(expected)
