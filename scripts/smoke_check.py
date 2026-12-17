"""Live HTTP integration smoke check for WarmRoute API & frontend contract.

Called by scripts/verify_all.ps1 and scripts/verify_all.sh against a running
FastAPI server. Verifies /health, CORS for http://localhost:3000, /api/v1/route,
/api/v1/weather, /api/v1/places/nearby, POST /api/v1/reports, and
GET /api/v1/reports/nearby, checking response keys against frontend types.
"""

from __future__ import annotations

import os
import sys
import time

import httpx

BASE_URL = os.getenv("WARMROUTE_VERIFY_URL", "http://127.0.0.1:8000").rstrip("/")
FRONTEND_ORIGIN = "http://localhost:3000"


def _assert_keys(payload: dict, expected_keys: set[str], label: str) -> None:
    missing = expected_keys - set(payload.keys())
    if missing:
        raise AssertionError(f"{label} missing expected keys: {sorted(missing)}")


def _assert_cors_allows_origin(headers: httpx.Headers, label: str) -> None:
    allow_origin = headers.get("access-control-allow-origin")
    if allow_origin not in ("*", FRONTEND_ORIGIN):
        raise AssertionError(
            f"{label} CORS header access-control-allow-origin={allow_origin!r} "
            f"does not allow {FRONTEND_ORIGIN}"
        )


def wait_for_health(client: httpx.Client, timeout_s: float = 30.0) -> None:
    deadline = time.monotonic() + timeout_s
    last_err: Exception | None = None
    while time.monotonic() < deadline:
        try:
            resp = client.get(f"{BASE_URL}/health", headers={"Origin": FRONTEND_ORIGIN})
            if resp.status_code == 200:
                _assert_cors_allows_origin(resp.headers, "GET /health")
                data = resp.json()
                assert data.get("status") == "ok", f"Unexpected /health body: {data}"
                print("[smoke] GET /health -> 200 OK (CORS verified)")
                return
        except Exception as exc:
            last_err = exc
        time.sleep(0.5)
    raise RuntimeError(f"Server did not become healthy within {timeout_s}s: {last_err}")


def main() -> int:
    with httpx.Client(timeout=15.0) as client:
        wait_for_health(client)

        # 1. Preflight CORS check for http://localhost:3000
        preflight = client.options(
            f"{BASE_URL}/api/v1/route",
            headers={
                "Origin": FRONTEND_ORIGIN,
                "Access-Control-Request-Method": "POST",
                "Access-Control-Request-Headers": "content-type",
            },
        )
        assert preflight.status_code == 200, f"OPTIONS /api/v1/route -> {preflight.status_code}"
        _assert_cors_allows_origin(preflight.headers, "OPTIONS /api/v1/route")
        print("[smoke] OPTIONS /api/v1/route -> 200 OK (CORS preflight verified)")

        # 2. POST /api/v1/route
        route_req = {
            "origin": {"lat": 17.4408895, "lng": 78.3922742},
            "destination": {"lat": 17.450236, "lng": 78.379548},
            "preferences": {"prefer_lit": True, "weather_aware": True},
            "algorithm": "astar",
        }
        route_resp = client.post(
            f"{BASE_URL}/api/v1/route",
            json=route_req,
            headers={"Origin": FRONTEND_ORIGIN},
        )
        assert route_resp.status_code == 200, f"POST /api/v1/route -> {route_resp.status_code}: {route_resp.text}"
        _assert_cors_allows_origin(route_resp.headers, "POST /api/v1/route")
        route_data = route_resp.json()
        _assert_keys(
            route_data,
            {
                "origin",
                "destination",
                "snapped_origin",
                "snapped_destination",
                "routes",
                "disclaimer",
                "weather",
                "reports_available",
            },
            "RouteResponse",
        )
        for profile in ("fastest", "balanced", "infrastructure_preferred"):
            option = route_data["routes"][profile]
            _assert_keys(
                option,
                {
                    "profile",
                    "algorithm",
                    "geometry",
                    "coordinates",
                    "distance_m",
                    "estimated_time_min",
                    "route_cost",
                    "data_confidence",
                    "weights",
                    "summary",
                    "reasons",
                    "active_reports",
                    "community_report_penalty",
                    "weather_penalty",
                    "cost_breakdown",
                },
                f"RouteOption[{profile}]",
            )
            assert option["distance_m"] > 0
            assert len(option["geometry"]["coordinates"]) >= 2
        print(
            "[smoke] POST /api/v1/route -> 200 OK "
            f"(balanced={route_data['routes']['balanced']['distance_m']}m)"
        )

        # 3. GET /api/v1/weather
        weather_resp = client.get(
            f"{BASE_URL}/api/v1/weather",
            params={"lat": 17.448, "lng": 78.390},
            headers={"Origin": FRONTEND_ORIGIN},
        )
        assert weather_resp.status_code == 200, f"GET /api/v1/weather -> {weather_resp.status_code}"
        _assert_cors_allows_origin(weather_resp.headers, "GET /api/v1/weather")
        weather_data = weather_resp.json()
        _assert_keys(
            weather_data,
            {
                "lat",
                "lng",
                "status",
                "available",
                "exposure_score",
                "exposure_level",
                "description",
                "observed_at",
                "temperature_c",
                "apparent_temperature_c",
                "relative_humidity_pct",
                "precipitation_mm",
                "precipitation_interval_seconds",
                "wind_speed_kmh",
                "wind_gusts_kmh",
                "weather_code",
            },
            "WeatherResponse",
        )
        print(
            "[smoke] GET /api/v1/weather -> 200 OK "
            f"(status={weather_data['status']}, exposure={weather_data['exposure_level']})"
        )

        # 4. GET /api/v1/places/nearby
        places_resp = client.get(
            f"{BASE_URL}/api/v1/places/nearby",
            params={"lat": 17.448, "lng": 78.390, "radius_m": 2500},
            headers={"Origin": FRONTEND_ORIGIN},
        )
        assert places_resp.status_code == 200, f"GET /api/v1/places/nearby -> {places_resp.status_code}"
        _assert_cors_allows_origin(places_resp.headers, "GET /api/v1/places/nearby")
        places_data = places_resp.json()
        _assert_keys(places_data, {"center", "radius_m", "count", "facilities"}, "NearbyPlacesResponse")
        assert places_data["count"] > 0, "Expected nearby Madhapur facilities"
        _assert_keys(
            places_data["facilities"][0],
            {"facility_id", "category", "name", "lat", "lng", "distance_m"},
            "NearbyFacility",
        )
        print(f"[smoke] GET /api/v1/places/nearby -> 200 OK (count={places_data['count']})")

        # 5. POST /api/v1/reports & GET /api/v1/reports/nearby
        report_payload = {
            "category": "streetlight_not_working",
            "severity": 4,
            "lat": 17.448,
            "lng": 78.390,
            "description": "Integration smoke test report.",
        }
        report_resp = client.post(
            f"{BASE_URL}/api/v1/reports",
            json=report_payload,
            headers={"Origin": FRONTEND_ORIGIN},
        )
        assert report_resp.status_code == 201, f"POST /api/v1/reports -> {report_resp.status_code}: {report_resp.text}"
        _assert_cors_allows_origin(report_resp.headers, "POST /api/v1/reports")
        created = report_resp.json()
        _assert_keys(
            created,
            {
                "report_id",
                "category",
                "severity",
                "lat",
                "lng",
                "description",
                "reported_at",
                "expires_at",
                "verified",
            },
            "ReportOutput",
        )
        assert created["verified"] is False

        nearby_reports_resp = client.get(
            f"{BASE_URL}/api/v1/reports/nearby",
            params={"lat": 17.448, "lng": 78.390, "radius_m": 2000},
            headers={"Origin": FRONTEND_ORIGIN},
        )
        assert nearby_reports_resp.status_code == 200
        nearby_reports = nearby_reports_resp.json()
        _assert_keys(nearby_reports, {"center", "radius_m", "count", "reports"}, "NearbyReportsResponse")
        assert any(r["report_id"] == created["report_id"] for r in nearby_reports["reports"])
        print(f"[smoke] POST /api/v1/reports -> 201 Created & visible in /api/v1/reports/nearby")

    return 0


if __name__ == "__main__":
    sys.exit(main())
