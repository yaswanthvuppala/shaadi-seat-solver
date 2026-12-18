"""Metro data, search, and crime-informed routing contracts."""

import json
from dataclasses import replace
from datetime import datetime, timedelta

import pytest
from botocore.exceptions import EndpointConnectionError
from fastapi.testclient import TestClient

from backend.app.core.night_crime import INDIA_TIME, CrimeGrid, night_walk_now
from backend.app.core.ranking import rank_routes
from backend.app.graph import PedestrianGraph
from backend.app.main import create_app
from backend.app.metros import CityCatalog, CityCatalogProvider
from backend.app.places import PlaceSearch
from backend.app.reports import InMemoryReportsRepository, ReportsService
from backend.app.routing import DEFAULT_PROFILE_WEIGHTS, route_single_profile



def _line_data(lat, lng):
    return {
        "nodes.json": [
            {"node_id": "a", "lat": lat, "lng": lng},
            {"node_id": "b", "lat": lat, "lng": lng + 0.001},
        ],
        "edges.json": [
            {"edge_id": "a-b", "source": "a", "target": "b", "distance_m": 110, "lit": True, "sidewalk": True},
        ],
        "facilities.json": [
            {"facility_id": "lamp", "category": "street_lamp", "lat": lat, "lng": lng},
        ],
    }


def _graph(payload):
    return PedestrianGraph(payload["nodes.json"], payload["edges.json"], payload["facilities.json"])


@pytest.fixture
def metro_data(tmp_path, monkeypatch):
    city = tmp_path / "delhi"
    city.mkdir()
    for filename, data in _line_data(28.61, 77.21).items():
        (city / filename).write_text(json.dumps(data), encoding="utf-8")
    (tmp_path / "manifest.json").write_text(json.dumps({
        "version": "test",
        "cities": [{"id": "delhi", "name": "Delhi", "center": [28.61, 77.21], "bounds": [77.0, 28.5, 77.5, 28.8]}],
    }), encoding="utf-8")
    monkeypatch.setenv("METRO_DATA_SOURCE", str(tmp_path))
    return tmp_path


class SearchClient:
    def __init__(self):
        self.calls = []
        self.offline = False

    def search_text(self, **kwargs):
        self.calls.append(kwargs)
        if self.offline:
            raise EndpointConnectionError(endpoint_url="https://places.example")
        return {"ResultItems": [
            {"PlaceId": "1", "Title": "Example Stop", "Position": [77.21, 28.61]},
            {"PlaceId": "2", "Title": "Outside coverage", "Position": [78.39, 17.44]},
        ]}


def test_city_routing_search_and_overlays(metro_data):
    del metro_data
    pilot = _graph(_line_data(17.44, 78.39))
    search = SearchClient()
    with TestClient(create_app(
        graph=pilot,
        reports_service=ReportsService(pilot, InMemoryReportsRepository()),
        place_search=PlaceSearch(search),
    )) as client:
        coverage = client.get("/api/v1/coverage").json()
        assert coverage["version"] == "test"
        assert coverage["search_available"]
        assert [city["id"] for city in coverage["cities"]] == ["madhapur", "delhi"]
        search_request = {"city_id": "delhi", "query": "Example Stop"}
        places = client.post("/api/v1/places/search", json=search_request)
        assert places.headers["Cache-Control"] == "no-store"
        assert places.json()["places"] == [
            {"place_id": "1", "name": "Example Stop", "address": None, "lat": 28.61, "lng": 77.21}
        ]
        assert search.calls[0]["Filter"] == {"BoundingBox": [77.0, 28.5, 77.5, 28.8], "IncludeCountries": ["IND"]}
        search.offline = True
        assert client.post("/api/v1/places/search", json=search_request).status_code == 503

        origin = {"lat": 28.61, "lng": 77.21}
        route = {
            "city_id": "delhi", "night_walk": True, "origin": origin,
            "destination": {"lat": 28.61, "lng": 77.211}, "preferences": {"weather_aware": False},
        }
        response = client.post("/api/v1/route", json=route)
        assert response.status_code == 200
        data = response.json()
        assert data["crime_status"] == "unavailable"
        assert len(data["ranked_routes"]) == 1
        assert data["routes"]["fastest"]["distance_m"] == 110
        assert data["routes"]["fastest"]["estimated_time_min"] > 0
        assert client.post("/api/v1/route", json=route | {"city_id": None}).json()["city_id"] == "delhi"
        assert client.post("/api/v1/route", json=route | {"destination": {"lat": 17.44, "lng": 78.39}}).status_code == 400
        assert client.post("/api/v1/route", json=route | {
            "origin": route["destination"], "destination": origin,
        }).status_code == 404

        nearby = client.get("/api/v1/places/nearby", params={**origin, "city_id": "delhi"})
        assert nearby.json()["facilities"][0]["category"] == "street_lamp"
        report = client.post("/api/v1/reports", json={
            **origin, "city_id": "delhi", "category": "streetlight_not_working", "severity": 3,
            "description": "Lamp out near the stop.",
        })
        assert report.status_code == 201
        assert client.get("/api/v1/reports/nearby", params=origin).json()["count"] == 1


def test_metro_snaps_to_connected_path_after_an_isolated_footway(metro_data):
    city = metro_data / "delhi"
    data = _line_data(28.61, 77.21)
    data["nodes.json"] += [
        {"node_id": "isolated-a", "lat": 28.6102, "lng": 77.211},
        {"node_id": "isolated-b", "lat": 28.6103, "lng": 77.211},
    ]
    data["edges.json"].append(
        {"edge_id": "isolated", "source": "isolated-a", "target": "isolated-b", "distance_m": 12},
    )
    for filename, rows in data.items():
        (city / filename).write_text(json.dumps(rows), encoding="utf-8")

    pilot = _graph(_line_data(17.44, 78.39))
    with TestClient(create_app(
        graph=pilot, reports_service=ReportsService(pilot, InMemoryReportsRepository())
    )) as client:
        response = client.post("/api/v1/route", json={
            "city_id": "delhi", "origin": {"lat": 28.61, "lng": 77.21},
            "destination": {"lat": 28.6102, "lng": 77.211}, "preferences": {"weather_aware": False},
        })
    assert response.status_code == 200
    assert response.json()["snapped_destination"]["node_id"] == "b"
    assert response.json()["routes"]["fastest"]["distance_m"] == 110


def test_published_manifest_refresh_keeps_old_request_snapshot(metro_data):
    pilot = _graph(_line_data(17.44, 78.39))
    provider = CityCatalogProvider(CityCatalog(pilot, str(metro_data)), refresh_seconds=0)
    first = provider.current()
    manifest_path = metro_data / "manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    manifest_path.write_text("{}", encoding="utf-8")
    assert provider.current() is first

    manifest["version"] = "second"
    manifest["data_prefix"] = "second"
    manifest_path.write_text(json.dumps(manifest), encoding="utf-8")
    current = provider.current()
    assert first.version == "test"
    assert current.version == "second"
    assert current.graph_source.endswith("/second")
    assert current.pilot is first.pilot


def _crime_grid():
    return CrimeGrid(
        "Verified test source",
        datetime.now(INDIA_TIME).date(),
        (0.0, 0.0),
        {(x, y): 7 if (x, y) == (1, 0) else 0 for x in range(3) for y in range(2)},
    )


@pytest.mark.parametrize(("distance", "night", "has_crime", "eligible", "exception"), [
    (1300, False, False, True, False),
    (1300.01, False, False, False, False),
    (1350, True, False, False, False),
    (1400, True, True, True, True),
    (1400.01, True, True, False, False),
    (1400, False, True, False, False),
])
def test_detour_boundaries(distance, night, has_crime, eligible, exception):
    graph = _graph(_line_data(0, 0))
    route = route_single_profile(graph, "a", "b", DEFAULT_PROFILE_WEIGHTS["fastest"], profile="fastest")
    fastest = replace(route, distance_m=1000, path_distance_m=1000, estimated_time_min=12,
                      coordinates=[[0.001, 0.001], [0.011, 0.001]])
    alternative = replace(route, distance_m=distance, path_distance_m=distance, estimated_time_min=17,
                          coordinates=[[0.001, 0.001], [0.001, 0.006], [0.011, 0.006], [0.011, 0.001]])
    ranked = rank_routes(
        graph, {"fastest": fastest, "balanced": fastest, "alternative": alternative},
        night_walk=night, crime=_crime_grid() if has_crime else None,
    )
    assert len(ranked) == 1 + eligible
    detour = next((item for item in ranked if item.route_id == "alternative"), None)
    if eligible:
        assert detour is not None
        assert (detour.detour_reason is not None) == exception
        assert detour.extra_time_min == 5
    if exception:
        assert ranked[0] == detour
        assert detour.crime_used


def test_crime_grid_distinguishes_covered_zero_and_unknown():
    crime = _crime_grid()
    geometry = [[0.001, 0.001], [0.011, 0.001]]
    measured = crime.exposure(geometry)
    assert measured.covered_fraction == pytest.approx(1.0)
    assert measured.high_incidence_m == pytest.approx(500, abs=1.0)
    reversed_exposure = crime.exposure(geometry[::-1])
    assert reversed_exposure.covered_fraction == pytest.approx(measured.covered_fraction)
    assert reversed_exposure.high_incidence_m == pytest.approx(measured.high_incidence_m)
    assert reversed_exposure.burden == pytest.approx(measured.burden)
    missing = replace(crime, counts={(1, 0): 7}).exposure(geometry)
    assert missing.covered_fraction < 0.5
    assert missing.burden == pytest.approx(1.0)
    stale = replace(crime, window_end=crime.window_end - timedelta(days=120))
    assert not stale.is_current()


@pytest.mark.parametrize(("hour", "expected"), [(5, True), (6, False), (19, False), (20, True)])
def test_india_night_time_window(hour, expected):
    assert night_walk_now(datetime(2026, 12, 17, hour, tzinfo=INDIA_TIME)) is expected
