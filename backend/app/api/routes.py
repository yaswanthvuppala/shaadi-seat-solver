"""Thin FastAPI HTTP route handlers for WarmRoute."""

from __future__ import annotations

import math
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query, Request, Response, status

from backend.app.api.schemas import (
    CityOutput,
    CoordinateOutput,
    CoverageResponse,
    CostBreakdownOutput,
    GeoJSONLineString,
    NearbyFacilityOutput,
    NearbyPlacesResponse,
    NearbyReportOutput,
    NearbyReportsResponse,
    PlaceMatchOutput,
    PlaceSearchInput,
    PlaceSearchResponse,
    RankedRouteOutput,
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
from backend.app.core.night_crime import night_walk_now
from backend.app.graph import DEFAULT_MAX_SNAP_DISTANCE_M, OutOfBoundsError
from backend.app.metros import METRO_SNAP_DISTANCE_M, PILOT_ID, CityCatalog, MetroDataError
from backend.app.places import PlaceSearch, PlaceSearchUnavailable
from backend.app.reports import MAX_SEARCH_RADIUS_M, ReportStorageError
from backend.app.routing import (
    RouteNotFoundError,
    RouteResult,
    RoutingPreferences,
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


def get_cities(request: Request) -> CityCatalog:
    return request.app.state.cities.current()


def get_place_search(request: Request) -> PlaceSearch | None:
    return request.app.state.place_search


@router.get("/coverage", response_model=CoverageResponse, tags=["routing"])
def get_coverage(
    cities: CityCatalog = Depends(get_cities),
    search: PlaceSearch | None = Depends(get_place_search),
) -> CoverageResponse:
    return CoverageResponse(
        version=cities.version,
        search_available=search is not None,
        cities=[
            CityOutput(
                id=area.id, name=area.name,
                center=CoordinateOutput(lat=area.center[0], lng=area.center[1]), bounds=area.bounds,
            )
            for area in cities.areas.values()
        ],
    )


@router.post("/places/search", response_model=PlaceSearchResponse, tags=["routing"])
def search_places(
    payload: PlaceSearchInput,
    response: Response,
    cities: CityCatalog = Depends(get_cities),
    search: PlaceSearch | None = Depends(get_place_search),
) -> PlaceSearchResponse:
    area = cities.areas.get(payload.city_id)
    if area is None:
        raise HTTPException(status_code=400, detail="Choose a supported city for place search.")
    if search is None:
        raise HTTPException(status_code=503, detail="Place search is unavailable. You can still choose points on the map.")
    try:
        matches = search.search(area, payload.query)
    except PlaceSearchUnavailable as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
    response.headers["Cache-Control"] = "no-store"
    return PlaceSearchResponse(places=[PlaceMatchOutput.model_validate(match) for match in matches])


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
    cities: CityCatalog = Depends(get_cities),
    environment: RoutingEnvironment = Depends(get_routing_environment),
) -> RouteResponse:
    """Return traditional profiles and ranked short pedestrian routes."""
    origin = payload.origin.lat, payload.origin.lng
    destination = payload.destination.lat, payload.destination.lng
    prefs = RoutingPreferences(**payload.preferences.model_dump()) if payload.preferences else RoutingPreferences()
    night_walk = night_walk_now() if payload.night_walk is None else payload.night_walk

    try:
        area = cities.find((origin, destination), payload.city_id)
        planned = environment.plan(
            area, cities.network(area), origin, destination,
            preferences=prefs, algorithm=payload.algorithm, night_walk=night_walk,
        )
    except OutOfBoundsError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except MetroDataError as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
    except RouteNotFoundError as exc:
        raise HTTPException(status_code=404, detail="No pedestrian path connects the selected points.") from exc

    origin_snap, dest_snap = planned.origin, planned.destination
    snapshot = planned.snapshot
    results = {name: _to_route_option(result, snapshot) for name, result in planned.profiles.items()}
    ranked = [
        RankedRouteOutput(
            route_id=item.route_id,
            route=results[item.route.profile] if item.route_id in results else _to_route_option(item.route, snapshot),
            safety_index=item.safety_index,
            evidence_coverage=item.evidence_coverage,
            crime_coverage=item.crime_coverage,
            crime_used=item.crime_used,
            extra_distance_m=item.extra_distance_m,
            extra_time_min=item.extra_time_min,
            detour_pct=item.detour_pct,
            detour_reason=item.detour_reason,
        )
        for item in planned.ranked
    ]
    crime_status = "off"
    if night_walk:
        if planned.crime is None:
            crime_status = "unavailable"
        else:
            crime_status = "available" if any(item.crime_used for item in ranked) else "limited"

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
            fastest=results["fastest"],
            balanced=results["balanced"],
            infrastructure_preferred=results["infrastructure_preferred"],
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
        city_id=area.id,
        night_walk=night_walk,
        ranked_routes=ranked,
        crime_status=crime_status,
        crime_source=planned.crime.source if planned.crime else None,
        crime_as_of=planned.crime.window_end if planned.crime else None,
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
        400: {"description": "Outside walking coverage"},
        503: {"description": "Report storage unavailable"},
    },
)
def create_report(
    payload: ReportInput,
    cities: CityCatalog = Depends(get_cities),
    environment: RoutingEnvironment = Depends(get_routing_environment),
) -> ReportOutput:
    """Record an unverified hazard report with a server-issued ID and UTC expiration."""
    try:
        area = cities.find(((payload.lat, payload.lng),), payload.city_id)
        report = environment.reports.create(
            **payload.model_dump(exclude={"city_id"}),
            graph=cities.network(area).graph,
            max_distance_m=DEFAULT_MAX_SNAP_DISTANCE_M if area.id == PILOT_ID else METRO_SNAP_DISTANCE_M,
        )
    except MetroDataError as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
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
    city_id: str | None = Query(default=None, max_length=40),
    cities: CityCatalog = Depends(get_cities),
) -> NearbyPlacesResponse:
    """Return support facilities within ``radius_m`` sorted by ascending distance."""
    if not (math.isfinite(lat) and math.isfinite(lng) and math.isfinite(radius_m)):
        raise HTTPException(status_code=422, detail="Coordinates and radius_m must be finite numbers.")

    try:
        area = cities.find(((lat, lng),), city_id)
        graph = cities.network(area).graph
        graph.nearest_node(lat, lng, max_distance_m=NEARBY_MAX_COVERAGE_DISTANCE_M)
    except MetroDataError as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc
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
