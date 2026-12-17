"""Thin FastAPI HTTP route handlers for WarmRoute."""

from __future__ import annotations

import math
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query, Request, status

from backend.app.api.schemas import (
    CoordinateOutput,
    CostBreakdownOutput,
    GeoJSONLineString,
    NearbyFacilityOutput,
    NearbyPlacesResponse,
    NearbyReportOutput,
    NearbyReportsResponse,
    ReportInput,
    ReportOutput,
    RouteOptionOutput,
    RouteProfilesOutput,
    RouteRequest,
    RouteResponse,
    RouteSummaryOutput,
    RouteWeatherOutput,
    SnappedNodeOutput,
    WeatherResponse,
    WeightsOutput,
)
from backend.app.graph import (
    DEFAULT_MAX_SNAP_DISTANCE_M,
    OutOfBoundsError,
    PedestrianGraph,
    load_graph,
)
from backend.app.reports import MAX_SEARCH_RADIUS_M, ReportStorageError
from backend.app.routing import (
    RouteNotFoundError,
    RouteResult,
    RoutingPreferences,
    compute_route_profiles,
)
from backend.app.services import RouteSnapshot, RoutingEnvironment

NEARBY_MAX_COVERAGE_DISTANCE_M = 5_000.0
SAFETY_DISCLAIMER = (
    "Safety-aware recommendations based on available data. "
    "Routes are not guaranteed to be safe."
)
Latitude = Annotated[float, Query(ge=-90, le=90, allow_inf_nan=False)]
Longitude = Annotated[float, Query(ge=-180, le=180, allow_inf_nan=False)]

router = APIRouter(prefix="/api/v1")


def get_graph(request: Request) -> PedestrianGraph:
    """Retrieve the cached in-memory graph, lazily loading it if needed."""
    graph: PedestrianGraph | None = getattr(request.app.state, "graph", None)
    if graph is None:
        graph = load_graph()
        request.app.state.graph = graph
    return graph


def get_routing_environment(request: Request) -> RoutingEnvironment:
    return request.app.state.routing_environment


def _to_route_option(result: RouteResult, snapshot: RouteSnapshot) -> RouteOptionOutput:
    reasons = list(result.reasons)
    if snapshot.weather is not None:
        if not snapshot.weather.available:
            reasons.append("Area weather was unavailable. The weather cost contribution is zero.")
        elif result.weights.w_weather > 0 and result.distance_m > 0:
            reasons.append(
                f"Area weather exposure is {snapshot.weather.exposure_score:.2f} "
                f"({snapshot.weather.status}) and is weighted by walking distance."
            )
    if not snapshot.reports_available:
        reasons.append("Community reports were unavailable for this calculation.")
    elif result.active_reports:
        reasons.append(f"{len(result.active_reports)} unverified community report(s) near this path.")
    return RouteOptionOutput(
        profile=result.profile,
        algorithm=result.algorithm,
        geometry=GeoJSONLineString(coordinates=result.coordinates),
        coordinates=result.coordinates,
        distance_m=result.distance_m,
        estimated_time_min=result.estimated_time_min,
        route_cost=result.route_cost,
        data_confidence=result.data_confidence,
        weights=WeightsOutput.model_validate(result.weights, from_attributes=True),
        summary=RouteSummaryOutput(
            lit_true_pct=result.summary.lit_true_pct,
            lit_false_pct=result.summary.lit_false_pct,
            lit_unknown_pct=result.summary.lit_unknown_pct,
            sidewalk_true_pct=result.summary.sidewalk_true_pct,
            sidewalk_false_pct=result.summary.sidewalk_false_pct,
            sidewalk_unknown_pct=result.summary.sidewalk_unknown_pct,
            road_types=result.summary.road_types,
            nearest_facility_m=result.summary.nearest_facility_m,
            nearby_facilities_count=result.summary.nearby_facilities_count,
        ),
        reasons=reasons,
        active_reports=[ReportOutput.model_validate(report) for report in result.active_reports],
        community_report_penalty=result.cost_breakdown.reports,
        weather_penalty=result.cost_breakdown.weather,
        cost_breakdown=CostBreakdownOutput.model_validate(result.cost_breakdown, from_attributes=True),
    )


@router.post("/route", response_model=RouteResponse, tags=["routing"])
def compute_routes(
    payload: RouteRequest,
    graph: PedestrianGraph = Depends(get_graph),
    environment: RoutingEnvironment = Depends(get_routing_environment),
) -> RouteResponse:
    """Compute fastest, balanced, and infrastructure-preferred pedestrian routes."""
    try:
        origin_snap = graph.nearest_node(
            payload.origin.lat,
            payload.origin.lng,
            max_distance_m=DEFAULT_MAX_SNAP_DISTANCE_M,
        )
        dest_snap = graph.nearest_node(
            payload.destination.lat,
            payload.destination.lng,
            max_distance_m=DEFAULT_MAX_SNAP_DISTANCE_M,
        )
    except OutOfBoundsError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc

    prefs_in = payload.preferences
    preferences = RoutingPreferences(**prefs_in.model_dump()) if prefs_in else RoutingPreferences()
    snapshot = environment.snapshot(
        origin_snap.node, dest_snap.node, weather_aware=preferences.weather_aware
    )

    try:
        results = compute_route_profiles(
            graph,
            origin_snap.node.node_id,
            dest_snap.node.node_id,
            preferences=preferences,
            algorithm=payload.algorithm,
            context=snapshot.context,
        )
    except RouteNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc

    return RouteResponse(
        origin=CoordinateOutput(lat=payload.origin.lat, lng=payload.origin.lng),
        destination=CoordinateOutput(lat=payload.destination.lat, lng=payload.destination.lng),
        snapped_origin=SnappedNodeOutput(
            node_id=origin_snap.node.node_id,
            lat=origin_snap.node.lat,
            lng=origin_snap.node.lng,
            snap_distance_m=round(origin_snap.distance_m, 2),
        ),
        snapped_destination=SnappedNodeOutput(
            node_id=dest_snap.node.node_id,
            lat=dest_snap.node.lat,
            lng=dest_snap.node.lng,
            snap_distance_m=round(dest_snap.distance_m, 2),
        ),
        routes=RouteProfilesOutput(
            fastest=_to_route_option(results["fastest"], snapshot),
            balanced=_to_route_option(results["balanced"], snapshot),
            infrastructure_preferred=_to_route_option(results["infrastructure_preferred"], snapshot),
        ),
        disclaimer=SAFETY_DISCLAIMER,
        weather=RouteWeatherOutput(
            status=snapshot.weather.status if snapshot.weather else "disabled",
            available=snapshot.weather.available if snapshot.weather else False,
            exposure_score=snapshot.weather.exposure_score if snapshot.weather else None,
            observed_at=(
                snapshot.weather.observation.observed_at
                if snapshot.weather and snapshot.weather.observation
                else None
            ),
        ),
        reports_available=snapshot.reports_available,
    )


@router.get("/weather", response_model=WeatherResponse, tags=["weather"])
def get_weather(
    lat: Latitude,
    lng: Longitude,
    environment: RoutingEnvironment = Depends(get_routing_environment),
) -> WeatherResponse:
    """Return current area weather, including its source freshness or fallback status."""
    return WeatherResponse.from_result(environment.weather.get(lat, lng))


@router.post(
    "/reports",
    response_model=ReportOutput,
    status_code=status.HTTP_201_CREATED,
    tags=["community reports"],
    responses={
        400: {"description": "Outside pilot coverage"},
        503: {"description": "Report storage unavailable"},
    },
)
def create_report(
    payload: ReportInput,
    environment: RoutingEnvironment = Depends(get_routing_environment),
) -> ReportOutput:
    """Record an unverified hazard report with a server-issued ID and UTC expiration."""
    try:
        report = environment.reports.create(**payload.model_dump())
    except OutOfBoundsError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except ReportStorageError as exc:
        raise HTTPException(status_code=503, detail="Community report storage unavailable.") from exc
    return ReportOutput.model_validate(report)


@router.get(
    "/reports/nearby",
    response_model=NearbyReportsResponse,
    tags=["community reports"],
    responses={503: {"description": "Report storage unavailable"}},
)
def get_nearby_reports(
    lat: Latitude,
    lng: Longitude,
    radius_m: Annotated[float, Query(gt=0, le=MAX_SEARCH_RADIUS_M, allow_inf_nan=False)] = 500.0,
    environment: RoutingEnvironment = Depends(get_routing_environment),
) -> NearbyReportsResponse:
    """Return active unverified reports within the radius, nearest first."""
    try:
        matches = environment.reports.nearby(lat, lng, radius_m)
    except ReportStorageError as exc:
        raise HTTPException(status_code=503, detail="Community report storage unavailable.") from exc
    return NearbyReportsResponse(
        center=CoordinateOutput(lat=lat, lng=lng),
        radius_m=radius_m,
        count=len(matches),
        reports=[
            NearbyReportOutput(
                **ReportOutput.model_validate(item.report).model_dump(),
                distance_m=round(item.distance_m, 2),
            )
            for item in matches
        ],
    )


@router.get("/places/nearby", response_model=NearbyPlacesResponse, tags=["routing"])
def get_nearby_places(
    lat: float = Query(..., ge=-90.0, le=90.0, description="Latitude in decimal degrees."),
    lng: float = Query(..., ge=-180.0, le=180.0, description="Longitude in decimal degrees."),
    radius_m: float = Query(
        default=500.0,
        gt=0.0,
        le=10_000.0,
        description="Search radius in meters.",
    ),
    category: str | None = Query(
        default=None,
        description="Optional facility category filter (hospital, clinic, police, pharmacy, street_lamp).",
    ),
    graph: PedestrianGraph = Depends(get_graph),
) -> NearbyPlacesResponse:
    """Return support facilities within ``radius_m`` sorted by ascending distance."""
    if not (math.isfinite(lat) and math.isfinite(lng) and math.isfinite(radius_m)):
        raise HTTPException(status_code=422, detail="Coordinates and radius_m must be finite numbers.")

    try:
        graph.nearest_node(lat, lng, max_distance_m=NEARBY_MAX_COVERAGE_DISTANCE_M)
    except OutOfBoundsError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc

    nearby = graph.nearby_facilities(lat, lng, radius_m=radius_m, category=category)
    return NearbyPlacesResponse(
        center=CoordinateOutput(lat=lat, lng=lng),
        radius_m=radius_m,
        count=len(nearby),
        facilities=[
            NearbyFacilityOutput(
                facility_id=item.facility.facility_id,
                category=item.facility.category,
                name=item.facility.name,
                lat=item.facility.lat,
                lng=item.facility.lng,
                distance_m=round(item.distance_m, 2),
            )
            for item in nearby
        ],
    )
