"""Smoke tests for the WarmRoute FastAPI application."""

from fastapi.testclient import TestClient

from backend.app.main import app


client = TestClient(app)


def test_health_check() -> None:
    response = client.get("/health")
    assert response.status_code == 200
    assert response.json() == {"status": "ok", "service": "warmroute-backend"}


def test_cors_allows_local_frontend_origin() -> None:
    preflight = client.options(
        "/api/v1/route",
        headers={
            "Origin": "http://localhost:3000",
            "Access-Control-Request-Method": "POST",
            "Access-Control-Request-Headers": "content-type",
        },
    )
    assert preflight.status_code == 200
    allow_origin = preflight.headers.get("access-control-allow-origin")
    assert allow_origin in ("*", "http://localhost:3000")

    get_resp = client.get("/health", headers={"Origin": "http://localhost:3000"})
    assert get_resp.status_code == 200
    assert get_resp.headers.get("access-control-allow-origin") in ("*", "http://localhost:3000")
