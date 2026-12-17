"""Deterministic report API, storage and dynamic routing verification."""

from dataclasses import astuple, dataclass, replace
from datetime import datetime, timedelta
from uuid import UUID

import httpx
import pytest
from botocore.stub import Stubber
from fastapi.testclient import TestClient

from backend.app.core.dynamic import CommunityReport, DynamicRoutingContext, EdgeReportIndex
from backend.app.graph import PedestrianGraph
from backend.app.main import create_app
from backend.app.reports import (
    DynamoDBReportsRepository,
    InMemoryReportsRepository,
    ReportStorageError,
    ReportsService,
    SQLiteReportsRepository,
)
from backend.app.routing import (
    DEFAULT_PROFILE_WEIGHTS,
    RouteNotFoundError,
    RoutingPreferences,
    RoutingWeights,
    compute_edge_penalties,
    compute_route_profiles,
    edge_cost,
    route_single_profile,
)
from backend.app.weather import DynamoDBWeatherCache, InMemoryWeatherCache, WeatherService
from backend.tests.test_phase3_weather import NOW, dynamodb, open_meteo_body

LAT, LNG = 17.44, 78.392
START = {"lat": LAT, "lng": 78.39}
END = {"lat": LAT, "lng": 78.394}
ROUTE_REQUEST = {"origin": START, "destination": END}
REPORT_REQUEST = {
    "category": "waterlogging", "severity": 5, "lat": LAT, "lng": LNG,
    "description": "Water accumulated on the pedestrian path.",
}


@dataclass
class Clock:
    now: datetime = NOW

    def __call__(self) -> datetime:
        return self.now


def node(node_id, lat, lng):
    return {"node_id": node_id, "lat": lat, "lng": lng}


def edge(edge_id, source, target, distance_m, geometry=None):
    return {
        "edge_id": edge_id, "source": source, "target": target, "distance_m": distance_m,
        "lit": True, "sidewalk": True, "road_type": "footway", "geometry": geometry,
    }


@pytest.fixture
def graph():
    return PedestrianGraph(
        [
            node("S", **START), node("G", **END), node("B", LAT + 0.001, LNG),
            node("U", LAT + 0.003, LNG),
        ],
        [edge("A", "S", "G", 425), edge("B1", "S", "B", 240), edge("B2", "B", "G", 240)],
        [],
    )


def report(report_id=1, **changes):
    active = CommunityReport(
        UUID(int=report_id), "waterlogging", 5, LAT, LNG, "Test observation",
        NOW, NOW + timedelta(days=7),
    )
    return replace(active, **changes)


@pytest.fixture
def api(graph):
    clock = Clock()
    upstream_calls = []

    def upstream(request):
        upstream_calls.append(request)
        return httpx.Response(200, json=open_meteo_body(clock(), apparent_temperature=39.8))

    with httpx.Client(transport=httpx.MockTransport(upstream)) as http:
        app = create_app(
            graph=graph,
            weather_service=WeatherService(http, InMemoryWeatherCache(), clock=clock),
            reports_service=ReportsService(graph, InMemoryReportsRepository(), clock=clock),
        )
        with TestClient(app) as client:
            yield client, clock, upstream_calls


def test_weather_endpoint_and_openapi(api):
    client, _, _ = api
    weather = client.get("/api/v1/weather", params={"lat": LAT, "lng": LNG})
    assert weather.status_code == 200
    data = weather.json()
    assert data["available"] and data["status"] == "fresh"
    assert data["temperature_c"] == 25
    assert data["apparent_temperature_c"] == 39.8
    assert datetime.fromisoformat(data["observed_at"]) == NOW
    assert client.get("/docs").status_code == 200
    schema = client.get("/openapi.json").json()
    assert "201" in schema["paths"]["/api/v1/reports"]["post"]["responses"]
    assert "200" in schema["paths"]["/api/v1/weather"]["get"]["responses"]
    assert "200" in schema["paths"]["/api/v1/reports/nearby"]["get"]["responses"]


@pytest.mark.parametrize("params", [
    {}, {"lat": "NaN", "lng": LNG}, {"lat": "inf", "lng": LNG}, {"lat": LAT, "lng": "-inf"},
    {"lat": 90.1, "lng": LNG}, {"lat": LAT, "lng": 181},
])
def test_weather_endpoint_rejects_invalid_coordinates(api, params):
    client, _, calls = api
    assert client.get("/api/v1/weather", params=params).status_code == 422
    assert not calls


@pytest.mark.parametrize("category", [
    "streetlight_not_working", "broken_pavement", "waterlogging", "obstructed_footpath",
    "isolated_path",
])
def test_create_report_returns_server_identity_and_utc_expiry(api, category):
    client, _, _ = api
    response = client.post("/api/v1/reports", json={**REPORT_REQUEST, "category": category})
    assert response.status_code == 201
    data = response.json()
    assert UUID(data["report_id"]).version == 4
    assert data["category"] == category and data["severity"] == 5
    assert data["description"] == REPORT_REQUEST["description"]
    assert data["verified"] is False
    assert datetime.fromisoformat(data["reported_at"]) == NOW
    assert datetime.fromisoformat(data["expires_at"]) == NOW + timedelta(days=7)


@pytest.mark.parametrize(("changes", "status"), [
    ({"category": "other"}, 422), ({"severity": 0}, 422), ({"severity": 6}, 422),
    ({"severity": 3.5}, 422), ({"severity": True}, 422), ({"lat": 91}, 422),
    ({"lng": -181}, 422), ({"description": "  "}, 422), ({"description": "a" * 501}, 422),
    ({"lat": 20}, 400), ({"report_id": "client-issued"}, 422), ({"expires_at": "tomorrow"}, 422),
])
def test_create_report_rejects_invalid_payload(api, changes, status):
    client, _, _ = api
    assert client.post("/api/v1/reports", json={**REPORT_REQUEST, **changes}).status_code == status


def test_create_report_rejects_raw_nonfinite_numbers(api):
    client, _, _ = api
    response = client.post(
        "/api/v1/reports",
        content=b'{"category":"waterlogging","severity":5,"lat":NaN,"lng":78.392,"description":"Test"}',
        headers={"Content-Type": "application/json"},
    )
    assert response.status_code == 422


def test_nearby_filters_by_radius_and_expiry_and_sorts(api):
    client, clock, _ = api
    params = {"lat": LAT, "lng": LNG, "radius_m": 60}
    url = "/api/v1/reports/nearby"
    assert client.get(url, params=params).json()["reports"] == []
    for offset in (0.0005, 0.001, 0.0001):
        response = client.post("/api/v1/reports", json={**REPORT_REQUEST, "lng": LNG + offset})
        assert response.status_code == 201
    data = client.get(url, params=params).json()
    assert data["center"] == {"lat": LAT, "lng": LNG}
    assert data["radius_m"] == 60 and data["count"] == 2
    distances = [item["distance_m"] for item in data["reports"]]
    assert distances == sorted(distances)
    assert distances == pytest.approx([10.61, 53.05], abs=0.02)
    clock.now += timedelta(days=7)
    assert client.get(url, params=params).json()["reports"] == []


@pytest.mark.parametrize("radius", ["0", "-1", "2001", "inf", "NaN"])
def test_nearby_radius_validation(api, radius):
    client, _, _ = api
    response = client.get("/api/v1/reports/nearby", params={"lat": LAT, "lng": LNG, "radius_m": radius})
    assert response.status_code == 422


def test_sqlite_reports_persist_across_instances(tmp_path, graph):
    path = tmp_path / "reports.sqlite3"
    clock = Clock()
    writer = ReportsService(graph, SQLiteReportsRepository(path), clock=clock)
    created = writer.create(**REPORT_REQUEST)
    reader = ReportsService(graph, SQLiteReportsRepository(path), clock=clock)
    assert reader.active() == [created]
    assert reader.nearby(LAT, LNG, 1)[0].report == created
    clock.now = created.expires_at
    assert reader.active() == []


def _dynamo_item(entry):
    return {
        "report_id": {"S": str(entry.report_id)},
        "category": {"S": entry.category},
        "severity": {"N": str(entry.severity)},
        "lat": {"N": str(entry.lat)},
        "lng": {"N": str(entry.lng)},
        "description": {"S": entry.description},
        "reported_at": {"N": str(int(entry.reported_at.timestamp()))},
        "expires_at": {"N": str(int(entry.expires_at.timestamp()))},
    }


def _scan_request():
    return {
        "TableName": "reports", "Limit": 250, "ConsistentRead": True,
        "FilterExpression": "#expiry > :now", "ExpressionAttributeNames": {"#expiry": "expires_at"},
        "ExpressionAttributeValues": {":now": {"N": str(int(NOW.timestamp()))}},
    }


def test_dynamodb_write_and_paginate_past_empty_page_and_expired_items(dynamodb):
    repo = DynamoDBReportsRepository(dynamodb, "reports")
    active = report()
    expired = report(2, expires_at=NOW)
    first_key = {"report_id": {"S": "first"}}
    second_key = {"report_id": {"S": "second"}}
    scan = _scan_request()
    with Stubber(dynamodb) as stub:
        stub.add_response("put_item", {}, {
            "TableName": "reports", "Item": _dynamo_item(active),
            "ConditionExpression": "attribute_not_exists(report_id)",
        })
        stub.add_response("scan", {"Items": [], "LastEvaluatedKey": first_key}, scan)
        stub.add_response("scan", {"Items": [_dynamo_item(expired)], "LastEvaluatedKey": second_key},
                          {**scan, "ExclusiveStartKey": first_key})
        stub.add_response("scan", {"Items": [_dynamo_item(active)]}, {**scan, "ExclusiveStartKey": second_key})
        repo.save(active)
        assert repo.active(NOW) == [active]
        stub.assert_no_pending_responses()


def test_dynamodb_scan_cap_surfaces_unavailable_instead_of_partial_results(dynamodb):
    repo = DynamoDBReportsRepository(dynamodb, "reports", max_pages=1)
    with Stubber(dynamodb) as stub:
        stub.add_response("scan", {"Items": [], "LastEvaluatedKey": {"report_id": {"S": "next"}}},
                          _scan_request())
        with pytest.raises(ReportStorageError, match="page limit"):
            repo.active(NOW)


@pytest.mark.parametrize(("aws_env", "reports_table", "weather_table", "aws_reports", "aws_weather"), [
    ("false", "", "weather", False, False),
    ("true", "", "", False, False),
    ("false", "reports", "weather", True, False),
    ("true", "reports", "weather", True, True),
])
def test_app_selects_storage_from_environment(
    monkeypatch, graph, tmp_path, dynamodb, aws_env, reports_table, weather_table,
    aws_reports, aws_weather,
):
    monkeypatch.setenv("AWS_ENV", aws_env)
    monkeypatch.setenv("AWS_REGION", "ap-south-1")
    monkeypatch.setenv("REPORTS_TABLE_NAME", reports_table)
    monkeypatch.setenv("WEATHER_CACHE_TABLE_NAME", weather_table)
    monkeypatch.setenv("REPORTS_DB_PATH", str(tmp_path / "reports.sqlite3"))
    calls = []

    def create_client(service_name, **kwargs):
        calls.append((service_name, kwargs["region_name"]))
        return dynamodb

    monkeypatch.setattr("backend.app.main.boto3.client", create_client)
    app = create_app(graph=graph)
    with TestClient(app) as client:
        assert client.get("/health").status_code == 200
        environment = app.state.routing_environment
        expected_reports = DynamoDBReportsRepository if aws_reports else SQLiteReportsRepository
        expected_cache = DynamoDBWeatherCache if aws_weather else InMemoryWeatherCache
        assert isinstance(environment.reports._repository, expected_reports)
        assert isinstance(environment.weather._cache, expected_cache)
        assert calls == ([("dynamodb", "ap-south-1")] if aws_reports or aws_weather else [])


def test_storage_failure_degrades_routes_and_report_endpoints(tmp_path, graph):
    blocked = tmp_path / "not_a_directory"
    blocked.write_text("fixture", encoding="utf-8")
    repository = SQLiteReportsRepository(blocked / "reports.sqlite3")
    with httpx.Client(transport=httpx.MockTransport(lambda _: httpx.Response(503))) as http:
        app = create_app(
            graph=graph,
            weather_service=WeatherService(http, InMemoryWeatherCache()),
            reports_service=ReportsService(graph, repository),
        )
        with TestClient(app) as client:
            assert client.post("/api/v1/reports", json=REPORT_REQUEST).status_code == 503
            assert client.get("/api/v1/reports/nearby", params={"lat": LAT, "lng": LNG}).status_code == 503
            weather = client.get("/api/v1/weather", params={"lat": LAT, "lng": LNG}).json()
            assert weather["status"] == "unavailable" and not weather["available"]
            assert weather["exposure_score"] == 0
            assert weather["observed_at"] is weather["temperature_c"] is weather["weather_code"] is None
            routes = client.post("/api/v1/route", json=ROUTE_REQUEST).json()
            assert routes["reports_available"] is False
            assert routes["weather"]["status"] == "unavailable"
            assert routes["routes"]["balanced"]["active_reports"] == []


def test_report_changes_safety_aware_route_then_expires_but_fastest_stays(api):
    client, clock, upstream_calls = api
    before = client.post("/api/v1/route", json=ROUTE_REQUEST).json()
    created = client.post("/api/v1/reports", json=REPORT_REQUEST).json()
    after = client.post("/api/v1/route", json=ROUTE_REQUEST).json()
    assert before["routes"]["balanced"]["distance_m"] == 425
    assert after["routes"]["balanced"]["distance_m"] == 480
    assert after["routes"]["infrastructure_preferred"]["distance_m"] == 480
    assert before["routes"]["fastest"]["coordinates"] == after["routes"]["fastest"]["coordinates"]
    assert after["routes"]["fastest"]["distance_m"] == 425
    assert after["routes"]["fastest"]["community_report_penalty"] == 0
    assert after["routes"]["fastest"]["active_reports"] == [created]
    assert len(upstream_calls) == 1
    assert before["weather"]["status"] == "fresh" and after["weather"]["status"] == "cached"
    assert before["routes"]["balanced"]["weather_penalty"] > 0
    assert "Routes are not guaranteed to be safe." in after["disclaimer"]

    clock.now += timedelta(days=7)
    restored = client.post("/api/v1/route", json=ROUTE_REQUEST).json()
    assert restored["routes"]["balanced"]["coordinates"] == before["routes"]["balanced"]["coordinates"]
    assert restored["routes"]["fastest"]["active_reports"] == []


def test_weather_preference_leaves_active_report_penalty_and_static_factors(api):
    client, _, calls = api
    # Move the report closer to the origin so both routes receive an impact.
    response = client.post("/api/v1/reports", json={**REPORT_REQUEST, "lng": START["lng"]})
    assert response.status_code == 201
    payload = {**ROUTE_REQUEST, "preferences": {"weather_aware": False, "w_weather": 9}}
    off = client.post("/api/v1/route", json=payload).json()
    assert off["weather"]["status"] == "disabled"
    assert not calls
    on = client.post("/api/v1/route", json=ROUTE_REQUEST).json()
    off_route = off["routes"]["balanced"]
    assert off_route["weather_penalty"] == 0
    assert off_route["community_report_penalty"] > 0
    assert off_route["cost_breakdown"]["support_facilities"] > 0
    assert on["routes"]["balanced"]["weather_penalty"] > 0
    assert off_route["route_cost"] == pytest.approx(sum(off_route["cost_breakdown"].values()), abs=0.0005)


def test_no_dynamic_weights_match_static_routing(graph):
    index = EdgeReportIndex(graph)
    context = DynamicRoutingContext(1, index.match([report()], 25, NOW))
    preferences = RoutingPreferences(w_weather=0, w_reports=0)
    before = compute_route_profiles(graph, "S", "G", preferences=preferences)
    after = compute_route_profiles(graph, "S", "G", preferences=preferences, context=context)
    for name in before:
        assert before[name].coordinates == after[name].coordinates
        assert before[name].route_cost == after[name].route_cost
        assert after[name].cost_breakdown.weather == after[name].cost_breakdown.reports == 0


def test_report_cost_increases_with_severity_and_is_bounded_under_duplicates(graph):
    index = EdgeReportIndex(graph)
    edge_a = graph.edges_by_id["A"]
    weights = DEFAULT_PROFILE_WEIGHTS["balanced"]
    low = DynamicRoutingContext(0, index.match([report(severity=1)], 25, NOW))
    high = DynamicRoutingContext(0, index.match([report()], 25, NOW))
    duplicates = DynamicRoutingContext(0, index.match([report(i) for i in range(2, 102)], 25, NOW))
    expired = DynamicRoutingContext(0, index.match([report(expires_at=NOW)], 25, NOW))
    assert edge_cost(edge_a, weights) < edge_cost(edge_a, weights, low) < edge_cost(edge_a, weights, high)
    assert edge_cost(edge_a, weights, high) == edge_cost(edge_a, weights, duplicates)
    assert edge_cost(edge_a, weights, expired) == edge_cost(edge_a, weights)
    assert index.match([report(lat=LAT + 0.0003)], 25, NOW).get("A") is None
    assert 0 <= compute_edge_penalties(edge_a, high).report_penalty <= edge_a.distance_m


def test_metric_matching_uses_long_curved_geometry_and_reverse_direction():
    arc = [(78.39, LAT), (LNG, LAT + 0.001), (78.394, LAT)]
    parallel = [(lng, lat + 0.00035) for lng, lat in arc]
    graph = PedestrianGraph(
        [node("S", **START), node("G", **END),
         node("PS", LAT + 0.00035, 78.39), node("PG", LAT + 0.00035, 78.394)],
        [edge("arc", "S", "G", 500, arc), edge("reverse", "G", "S", 500, list(reversed(arc))),
         edge("parallel", "PS", "PG", 500, parallel), edge("straight", "S", "G", 425)],
        [],
    )
    index = EdgeReportIndex(graph)
    at_bend = index.match([report(lat=LAT + 0.001)], 25, NOW)
    assert set(at_bend) == {"arc", "reverse"}
    assert at_bend["arc"].factor == at_bend["reverse"].factor == 1
    close_to_bend = index.match([report(lat=LAT + 0.0011)], 25, NOW)
    assert 0 < close_to_bend["arc"].factor < 1
    assert close_to_bend["arc"].factor == close_to_bend["reverse"].factor
    assert index.match([report()], 25, NOW)["straight"].factor == 1


@pytest.mark.parametrize(("weather", "hazards"), [
    (0, []), (0.2, []), (1.0, []),
    (0.8, [report(), report(2, lat=LAT + 0.0008, severity=2), report(3, expires_at=NOW)]),
])
@pytest.mark.parametrize("weights", [
    *DEFAULT_PROFILE_WEIGHTS.values(),
    RoutingWeights(w_d=0, w_l=2, w_p=0, w_w=0.1, w_r=0.6, w_weather=2, w_reports=3),
    RoutingWeights(w_d=0, w_l=0, w_p=0, w_w=0, w_r=0),
])
def test_astar_matches_dijkstra_in_one_snapshot(graph, weather, hazards, weights):
    context = DynamicRoutingContext(weather, EdgeReportIndex(graph).match(hazards, 25, NOW))
    for edge in graph.edges:
        penalties = compute_edge_penalties(edge, context)
        assert 0 <= penalties.weather_penalty <= edge.distance_m
        assert 0 <= penalties.report_penalty <= edge.distance_m
    a = route_single_profile(graph, "S", "G", weights, algorithm="astar", context=context)
    d = route_single_profile(graph, "S", "G", weights, algorithm="dijkstra", context=context)
    # The public route cost is rounded to the nearest 0.001 cost units.
    assert a.route_cost == pytest.approx(d.route_cost, abs=0.001)
    assert sum(astuple(a.cost_breakdown)) == pytest.approx(sum(astuple(d.cost_breakdown)), abs=1e-8)


@pytest.mark.parametrize("algorithm", ["astar", "dijkstra"])
def test_disconnected_and_same_node_with_dynamic_context(graph, algorithm):
    context = DynamicRoutingContext(1, EdgeReportIndex(graph).match([report()], 25, NOW))
    weights = DEFAULT_PROFILE_WEIGHTS["balanced"]
    same = route_single_profile(graph, "S", "S", weights, algorithm=algorithm, context=context)
    assert same.route_cost == same.distance_m == same.estimated_time_min == 0
    assert same.coordinates[0] == same.coordinates[1]
    with pytest.raises(RouteNotFoundError):
        route_single_profile(graph, "S", "U", weights, algorithm=algorithm, context=context)
