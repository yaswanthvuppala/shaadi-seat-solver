"""FastAPI application entrypoint for WarmRoute."""

from __future__ import annotations

import math
import os
from contextlib import ExitStack, asynccontextmanager
from pathlib import Path
from typing import AsyncIterator

import boto3
import httpx
from botocore.config import Config
from fastapi import FastAPI, Request
from fastapi.encoders import jsonable_encoder
from fastapi.exceptions import RequestValidationError
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import JSONResponse
from pydantic import BaseModel

from backend.app.api.routes import router as v1_router
from backend.app.graph import DEFAULT_DATA_DIR, PedestrianGraph, load_graph
from backend.app.metros import CityCatalog, CityCatalogProvider
from backend.app.places import PlaceSearch
from backend.app.reports import (
    DEFAULT_REPORT_INFLUENCE_RADIUS_M,
    MAX_SEARCH_RADIUS_M,
    DynamoDBReportsRepository,
    ReportsService,
    SQLiteReportsRepository,
)
from backend.app.services import RoutingEnvironment
from backend.app.weather import (
    DEFAULT_CACHE_TTL_SECONDS,
    DEFAULT_GRID_SIZE,
    DynamoDBWeatherCache,
    InMemoryWeatherCache,
    WeatherService,
)


class HealthResponse(BaseModel):
    """Health check response schema."""

    status: str
    service: str


def _parse_cors_origins() -> list[str]:
    raw = os.getenv("CORS_ORIGINS", "*").strip()
    if not raw or raw == "*":
        return ["*"]
    return [origin.strip() for origin in raw.split(",") if origin.strip()]


def health_check() -> HealthResponse:
    """Return service liveness status."""
    return HealthResponse(status="ok", service="warmroute-backend")


async def validation_error(_request: Request, exc: RequestValidationError) -> JSONResponse:
    """Keep the normal 422 shape when invalid input contains a non-JSON number."""
    errors = jsonable_encoder(exc.errors(), custom_encoder={
        float: lambda value: value if math.isfinite(value) else None,
    })
    return JSONResponse(status_code=422, content={"detail": errors})


def create_app(
    *,
    graph: PedestrianGraph | None = None,
    weather_service: WeatherService | None = None,
    reports_service: ReportsService | None = None,
    place_search: PlaceSearch | None = None,
) -> FastAPI:
    """Create an app with injectable services for offline and isolated runs."""
    @asynccontextmanager
    async def lifespan(application: FastAPI) -> AsyncIterator[None]:
        active_graph = getattr(application.state, "graph", None)
        if active_graph is None:
            active_graph = application.state.graph = load_graph()

        radius = float(os.getenv("REPORT_INFLUENCE_RADIUS_M", DEFAULT_REPORT_INFLUENCE_RADIUS_M))
        if not 0 < radius <= MAX_SEARCH_RADIUS_M:
            raise ValueError(f"REPORT_INFLUENCE_RADIUS_M must be within (0, {MAX_SEARCH_RADIUS_M}].")
        reports_table = os.getenv("REPORTS_TABLE_NAME", "").strip()
        weather_table = os.getenv("WEATHER_CACHE_TABLE_NAME", "").strip()
        aws_weather = os.getenv("AWS_ENV", "").strip().lower() == "true" and bool(weather_table)

        with ExitStack() as resources:
            dynamodb = None
            if (reports_service is None and reports_table) or (weather_service is None and aws_weather):
                dynamodb = boto3.client(
                    "dynamodb",
                    region_name=os.getenv("AWS_REGION", "").strip() or None,
                    config=Config(
                        connect_timeout=2, read_timeout=3,
                        retries={"mode": "standard", "total_max_attempts": 2},
                    ),
                )
                resources.callback(dynamodb.close)

            weather = weather_service
            if weather is None:
                cache = (
                    DynamoDBWeatherCache(dynamodb, weather_table)
                    if aws_weather
                    else InMemoryWeatherCache()
                )
                weather = WeatherService(
                    resources.enter_context(httpx.Client()),
                    cache,
                    ttl_seconds=int(os.getenv("WEATHER_CACHE_TTL_SECONDS", DEFAULT_CACHE_TTL_SECONDS)),
                    grid_size=float(os.getenv("WEATHER_GRID_SIZE", DEFAULT_GRID_SIZE)),
                )

            reports = reports_service
            if reports is None:
                db_path = os.getenv("REPORTS_DB_PATH", "").strip()
                repository = (
                    DynamoDBReportsRepository(dynamodb, reports_table)
                    if reports_table
                    else SQLiteReportsRepository(Path(db_path) if db_path else DEFAULT_DATA_DIR / "reports.sqlite3")
                )
                reports = ReportsService(active_graph, repository)

            metro_source = os.getenv("METRO_DATA_SOURCE", "").strip()
            location = place_search
            aws_region = os.getenv("AWS_REGION", "").strip() or "ap-south-1"
            aws_config = Config(connect_timeout=2, read_timeout=4, retries={"total_max_attempts": 2})
            s3 = None
            if metro_source.startswith("s3://"):
                s3 = boto3.client("s3", region_name=aws_region, config=aws_config)
                resources.callback(s3.close)
            if location is None and os.getenv("AWS_PLACES_ENABLED", "").strip().lower() == "true":
                places_client = boto3.client("geo-places", region_name=aws_region, config=aws_config)
                resources.callback(places_client.close)
                location = PlaceSearch(places_client)

            cities = CityCatalog(
                active_graph, metro_source, s3, cache_size=int(os.getenv("METRO_GRAPH_CACHE_SIZE", "2"))
            )
            application.state.cities = CityCatalogProvider(cities)
            application.state.place_search = location
            application.state.routing_environment = RoutingEnvironment(cities.pilot.report_index, weather, reports, radius)
            yield

    application = FastAPI(
        title="WarmRoute API",
        description="Safety-aware pedestrian navigation recommendations for supported Indian cities.",
        version="0.3.0",
        lifespan=lifespan,
    )
    application.state.graph = graph
    application.add_exception_handler(RequestValidationError, validation_error)
    application.add_middleware(
        CORSMiddleware,
        allow_origins=_parse_cors_origins(),
        allow_credentials=False,
        allow_methods=["*"],
        allow_headers=["*"],
    )
    application.add_api_route("/health", health_check, response_model=HealthResponse, tags=["system"])
    application.include_router(v1_router)
    return application


app = create_app()
