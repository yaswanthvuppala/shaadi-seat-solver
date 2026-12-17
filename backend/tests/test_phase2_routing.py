"""Verification tests for WarmRoute Phase 2 FastAPI backend and routing engine."""

from __future__ import annotations

import io
import json
import sys
import types
from pathlib import Path

import httpx
import pytest
from fastapi.testclient import TestClient

import backend.app.graph as graph_module
import backend.app.routing as routing_module
from backend.app.graph import (
    OutOfBoundsError,
    PedestrianGraph,
    haversine_m,
    load_graph,
)
from backend.app.main import create_app
from backend.app.reports import InMemoryReportsRepository, ReportsService
from backend.app.routing import (
    DEFAULT_PROFILE_WEIGHTS,
    RoutingWeights,
    compute_route_profiles,
    edge_cost,
    lighting_penalty_factor,
    route_single_profile,
    sidewalk_penalty_factor,
)
from backend.app.weather import InMemoryWeatherCache, WeatherService

# Real coordinates inside Madhapur, Hyderabad dataset bounds
MADHAPUR_ORIGIN = {"lat": 17.4408895, "lng": 78.3922742}
MADHAPUR_DEST = {"lat": 17.4502360, "lng": 78.3795480}
MADHAPUR_ALT_ORIGIN = {"lat": 17.4362542, "lng": 78.3971552}
MADHAPUR_ALT_DEST = {"lat": 17.4536303, "lng": 78.3793830}


@pytest.fixture(scope="module")
def madhapur_graph() -> PedestrianGraph:
    return load_graph()


@pytest.fixture(scope="module")
def client(madhapur_graph: PedestrianGraph) -> TestClient:
    # Preserve the Phase 2 static route assertions with an isolated Phase 3 data layer.
    transport = httpx.MockTransport(lambda _: httpx.Response(503))
    with httpx.Client(transport=transport) as upstream:
        app = create_app(
            graph=madhapur_graph,
            weather_service=WeatherService(upstream, InMemoryWeatherCache()),
            reports_service=ReportsService(madhapur_graph, InMemoryReportsRepository()),
        )
        with TestClient(app) as test_client:
            yield test_client


def test_core_modules_have_no_fastapi_imports() -> None:
    """Ensure graph.py and routing.py remain pure Python per Go-portable architecture."""
    for mod in (graph_module, routing_module):
        source = Path(mod.__file__).read_text(encoding="utf-8")
        assert "fastapi" not in source.lower()
        assert "starlette" not in source.lower()


def test_health_endpoint_returns_ok(client: TestClient) -> None:
    response = client.get("/health")
    assert response.status_code == 200
    payload = response.json()
    assert payload["status"] == "ok"


def test_cors_headers_enabled(client: TestClient) -> None:
    response = client.options(
        "/api/v1/route",
        headers={
            "Origin": "http://localhost:3000",
            "Access-Control-Request-Method": "POST",
        },
    )
    assert response.status_code == 200
    assert response.headers.get("access-control-allow-origin") == "*"


def test_nearest_node_snapping_uses_haversine(madhapur_graph: PedestrianGraph) -> None:
    snap = madhapur_graph.nearest_node(17.4409, 78.3923)
    expected = haversine_m(17.4409, 78.3923, snap.node.lat, snap.node.lng)
    assert snap.distance_m == pytest.approx(expected, rel=1e-9)
    assert snap.distance_m < 50.0

    with pytest.raises(OutOfBoundsError):
        madhapur_graph.nearest_node(28.6139, 77.2090, max_distance_m=1000.0)


def test_data_source_env_supports_s3_uri(monkeypatch: pytest.MonkeyPatch) -> None:
    nodes_payload = [
        {"node_id": "n1", "lat": 17.44, "lng": 78.39, "street_count": 2},
        {"node_id": "n2", "lat": 17.441, "lng": 78.391, "street_count": 2},
    ]
    edges_payload = [
        {
            "edge_id": "e1",
            "source": "n1",
            "target": "n2",
            "distance_m": 150.0,
            "road_type": "residential",
            "lit": "unknown",
            "sidewalk": True,
            "geometry": [[78.39, 17.44], [78.391, 17.441]],
        }
    ]
    facilities_payload = [
        {
            "facility_id": "f1",
            "category": "pharmacy",
            "name": "Test Pharmacy",
            "lat": 17.4405,
            "lng": 78.3905,
        }
    ]

    objects = {
        ("warmroute-data", "madhapur/nodes.json"): json.dumps(nodes_payload).encode("utf-8"),
        ("warmroute-data", "madhapur/edges.json"): json.dumps(edges_payload).encode("utf-8"),
        ("warmroute-data", "madhapur/facilities.json"): json.dumps(facilities_payload).encode("utf-8"),
    }

    class FakeS3Client:
        def get_object(self, Bucket: str, Key: str) -> dict[str, io.BytesIO]:
            return {"Body": io.BytesIO(objects[(Bucket, Key)])}

    fake_boto3 = types.SimpleNamespace(client=lambda service_name: FakeS3Client())
    monkeypatch.setitem(sys.modules, "boto3", fake_boto3)
    monkeypatch.setenv("DATA_SOURCE", "s3://warmroute-data/madhapur/")

    s3_graph = load_graph()
    assert len(s3_graph.nodes) == 2
    assert len(s3_graph.edges) == 1
    assert len(s3_graph.facilities) == 1


def test_unknown_tags_receive_moderate_neutral_uncertainty_score() -> None:
    base_kwargs = {
        "edge_id": "test_e",
        "source": "a",
        "target": "b",
        "distance_m": 100.0,
        "road_type": "residential",
        "geometry": ((78.39, 17.44), (78.391, 17.44)),
        "haversine_length_m": 100.0,
        "nearest_facility_m": 100.0,
        "nearby_street_lamp": False,
    }
    lit_true = graph_module.Edge(lit=True, sidewalk=True, **base_kwargs)
    lit_unknown = graph_module.Edge(lit="unknown", sidewalk="unknown", **base_kwargs)
    lit_false = graph_module.Edge(lit=False, sidewalk=False, **base_kwargs)

    assert lighting_penalty_factor(lit_true) == 0.0
    assert lighting_penalty_factor(lit_false) == 1.0
    assert 0.0 < lighting_penalty_factor(lit_unknown) < 0.5

    assert sidewalk_penalty_factor(lit_true) == 0.0
    assert sidewalk_penalty_factor(lit_false) == 1.0
    assert 0.0 < sidewalk_penalty_factor(lit_unknown) < 0.5

    weights = DEFAULT_PROFILE_WEIGHTS["balanced"]
    assert edge_cost(lit_true, weights) < edge_cost(lit_unknown, weights) < edge_cost(lit_false, weights)


def test_negative_weights_rejected() -> None:
    with pytest.raises(ValueError):
        RoutingWeights(w_d=1.0, w_l=-0.1)


@pytest.mark.parametrize("profile", ["fastest", "balanced", "infrastructure_preferred"])
@pytest.mark.parametrize(
    ("origin", "dest"),
    [
        (MADHAPUR_ORIGIN, MADHAPUR_DEST),
        (MADHAPUR_ALT_ORIGIN, MADHAPUR_ALT_DEST),
    ],
)
def test_astar_matches_dijkstra_total_cost(
    madhapur_graph: PedestrianGraph,
    profile: str,
    origin: dict[str, float],
    dest: dict[str, float],
) -> None:
    """Prove A* heuristic admissibility by verifying exact cost parity with Dijkstra."""
    start_id = madhapur_graph.nearest_node(origin["lat"], origin["lng"]).node.node_id
    goal_id = madhapur_graph.nearest_node(dest["lat"], dest["lng"]).node.node_id
    weights = DEFAULT_PROFILE_WEIGHTS[profile]  # type: ignore[index]

    astar_res = route_single_profile(
        madhapur_graph, start_id, goal_id, weights, profile=profile, algorithm="astar"  # type: ignore[arg-type]
    )
    dijkstra_res = route_single_profile(
        madhapur_graph, start_id, goal_id, weights, profile=profile, algorithm="dijkstra"  # type: ignore[arg-type]
    )

    assert astar_res.route_cost == pytest.approx(dijkstra_res.route_cost, rel=1e-6, abs=1e-6)
    assert astar_res.distance_m > 0.0
    assert astar_res.estimated_time_min == pytest.approx(
        (astar_res.distance_m / 1.3) / 60.0, abs=0.05
    )


def test_route_endpoint_returns_three_profiles_with_geojson_and_reasons(
    client: TestClient,
) -> None:
    response = client.post(
        "/api/v1/route",
        json={
            "origin": MADHAPUR_ORIGIN,
            "destination": MADHAPUR_DEST,
            "preferences": {
                "prefer_lit": True,
                "prefer_sidewalk": True,
                "walking_speed_mps": 1.3,
            },
        },
    )
    assert response.status_code == 200
    data = response.json()

    assert set(data["routes"].keys()) == {"fastest", "balanced", "infrastructure_preferred"}

    for profile_name in ("fastest", "balanced", "infrastructure_preferred"):
        route = data["routes"][profile_name]
        assert route["profile"] == profile_name
        assert route["geometry"]["type"] == "LineString"
        coords = route["geometry"]["coordinates"]
        assert isinstance(coords, list) and len(coords) >= 2
        assert route["coordinates"] == coords
        for pt in coords:
            assert len(pt) == 2
            lng, lat = pt
            assert 78.0 <= lng <= 79.0
            assert 17.0 <= lat <= 18.0

        assert route["distance_m"] > 0.0
        assert route["estimated_time_min"] > 0.0
        assert route["route_cost"] >= route["distance_m"]
        assert 0.0 <= route["data_confidence"] <= 1.0
        assert isinstance(route["reasons"], list) and len(route["reasons"]) >= 1
        assert all(isinstance(r, str) and len(r.strip()) > 0 for r in route["reasons"])

    # Fastest route should never be longer than safety-weighted alternatives
    fastest_dist = data["routes"]["fastest"]["distance_m"]
    assert data["routes"]["balanced"]["distance_m"] >= fastest_dist - 0.01
    assert data["routes"]["infrastructure_preferred"]["distance_m"] >= fastest_dist - 0.01


def test_route_endpoint_same_origin_and_destination(client: TestClient) -> None:
    response = client.post(
        "/api/v1/route",
        json={"origin": MADHAPUR_ORIGIN, "destination": MADHAPUR_ORIGIN},
    )
    assert response.status_code == 200
    fastest = response.json()["routes"]["fastest"]
    assert fastest["distance_m"] == 0.0
    assert fastest["estimated_time_min"] == 0.0
    assert len(fastest["geometry"]["coordinates"]) >= 2
    assert len(fastest["reasons"]) >= 1


@pytest.mark.parametrize(
    ("payload", "expected_status"),
    [
        # Invalid latitude (> 90)
        (
            {"origin": {"lat": 95.0, "lng": 78.39}, "destination": MADHAPUR_DEST},
            422,
        ),
        # Invalid longitude (< -180)
        (
            {"origin": MADHAPUR_ORIGIN, "destination": {"lat": 17.44, "lng": -190.0}},
            422,
        ),
        # Negative preference weight
        (
            {
                "origin": MADHAPUR_ORIGIN,
                "destination": MADHAPUR_DEST,
                "preferences": {"w_l": -1.0},
            },
            422,
        ),
        # Valid WGS84 coordinates outside Madhapur network bounds (New Delhi)
        (
            {"origin": {"lat": 28.6139, "lng": 77.2090}, "destination": MADHAPUR_DEST},
            400,
        ),
        # Valid WGS84 coordinates outside Madhapur network bounds (Null Island)
        (
            {"origin": MADHAPUR_ORIGIN, "destination": {"lat": 0.0, "lng": 0.0}},
            400,
        ),
    ],
)
def test_route_endpoint_rejects_invalid_or_out_of_bounds_coordinates(
    client: TestClient,
    payload: dict,
    expected_status: int,
) -> None:
    response = client.post("/api/v1/route", json=payload)
    assert response.status_code == expected_status
    assert "detail" in response.json()


def test_nearby_places_returns_sorted_facilities_within_radius(client: TestClient) -> None:
    response = client.get(
        "/api/v1/places/nearby",
        params={"lat": 17.4408895, "lng": 78.3922742, "radius_m": 800},
    )
    assert response.status_code == 200
    data = response.json()

    assert data["radius_m"] == 800.0
    facilities = data["facilities"]
    assert data["count"] == len(facilities)
    assert len(facilities) > 0

    distances = [f["distance_m"] for f in facilities]
    assert distances == sorted(distances)
    assert all(0.0 <= d <= 800.0 for d in distances)


def test_nearby_places_category_filter_and_validation(client: TestClient) -> None:
    ok_resp = client.get(
        "/api/v1/places/nearby",
        params={
            "lat": 17.4408895,
            "lng": 78.3922742,
            "radius_m": 2000,
            "category": "hospital",
        },
    )
    assert ok_resp.status_code == 200
    hospitals = ok_resp.json()["facilities"]
    assert len(hospitals) > 0
    assert all(f["category"] == "hospital" for f in hospitals)

    bad_lat = client.get(
        "/api/v1/places/nearby",
        params={"lat": 120.0, "lng": 78.39, "radius_m": 500},
    )
    assert bad_lat.status_code == 422

    bad_radius = client.get(
        "/api/v1/places/nearby",
        params={"lat": 17.44, "lng": 78.39, "radius_m": -10},
    )
    assert bad_radius.status_code == 422

    oob_resp = client.get(
        "/api/v1/places/nearby",
        params={"lat": 28.6139, "lng": 77.2090, "radius_m": 500},
    )
    assert oob_resp.status_code == 400
