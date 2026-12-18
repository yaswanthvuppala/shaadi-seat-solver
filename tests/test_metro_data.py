"""City registry and actual OSM PBF ingestion regression tests."""

import json

import pytest

from backend.app.graph import load_graph
from backend.app.metros import CityArea
from data_pipeline.build_graph import configure_osmnx
from data_pipeline.build_metros import build_city, load_areas


def test_registry_covers_all_19_metros_and_has_smoke_points():
    entries = load_areas()
    assert len({CityArea.from_payload(entry).id for entry in entries}) == len(entries) == 19
    assert all(len(entry["smoke_places"]) == 3 for entry in entries)
    hyderabad = next(CityArea.from_payload(entry) for entry in entries if entry["id"] == "hyderabad")
    assert hyderabad.contains(17.44, 78.39)
    assert hyderabad.contains(17.36, 78.47)


def test_city_pbf_preserves_lighting_and_builds_lamp_overlay(tmp_path):
    osmium = pytest.importorskip("osmium")
    source = tmp_path / "city.osm.pbf"
    with osmium.SimpleWriter(source) as writer:
        for node_id in range(1, 26):
            writer.add_node(osmium.osm.mutable.Node(
                id=node_id, location=(77.20 + node_id * 0.0001, 28.61),
                tags={"highway": "street_lamp"} if node_id == 10 else {},
            ))
        writer.add_way(osmium.osm.mutable.Way(
            id=1, nodes=list(range(1, 15)), tags={"highway": "footway", "lit": "yes", "sidewalk": "both"},
        ))
        writer.add_way(osmium.osm.mutable.Way(
            id=2, nodes=list(range(14, 26)), tags={"highway": "residential"},
        ))

    configure_osmnx()
    area = CityArea("delhi", "Delhi", (28.61, 77.21), (77.0, 28.5, 77.5, 28.8))
    output = tmp_path / "delhi"
    assert not build_city(source, output, area, None)
    graph = load_graph(output)
    assert len(graph.nodes) == 25
    assert {edge.lit for edge in graph.edges} == {True, "unknown"}
    assert any(edge.sidewalk is True for edge in graph.edges)
    assert graph.facilities[0].category == "street_lamp"
    assert any(edge.nearby_street_lamp for edge in graph.edges)
    assert json.loads((output / "facilities.json").read_text())[0]["facility_id"] == "node_10"
