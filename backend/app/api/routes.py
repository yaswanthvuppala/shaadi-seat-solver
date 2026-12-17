"""Thin FastAPI HTTP route handlers for WarmRoute."""

from __future__ import annotations

import math

from fastapi import APIRouter, Depends, HTTPException, Query, Request

from backend.app.api.schemas import (
    CoordinateOutput,
    GeoJSONLineString,
    NearbyFacilityOutput,
    NearbyPlacesResponse,
    RouteOptionOutput,
    RouteProfilesOutput,
    RouteRequest,
    RouteResponse,
    RouteSummaryOutput,
    SnappedNodeOutput,
    WeightsOutput,
)
from backend.app.graph import (
    DEFAULT_MAX_SNAP_DISTANCE_M,
    OutOfBoundsError,
    PedestrianGraph,
    load_graph,
)
from backend.app.routing import (
    RouteNotFoundError,
    RouteResult,
    RoutingPreferences,
    compute_route_profiles,
)

NEARBY_MAX_COVERAGE_DISTANCE_M = 5_000.0
SAFETY_DISCLAIMER = (
    "Safety-aware pedestrian route recommendations based on OpenStreetMap data. "
    "Always remain aware of your surroundings."
)

router = APIRouter(prefix="/api/v1", tags=["routing"])


def get_graph(request: Request) -> PedestrianGraph:
    """Retrieve the cached in-memory graph, lazily loading it if needed."""
    graph: PedestrianGraph | None = getattr(request.app.state, "graph", None)
    if graph is None:
        graph = load_graph()
        request.app.state.graph = graph
    return graph


def _to_route_option(result: RouteResult) -> RouteOptionOutput:
    return RouteOptionOutput(
        profile=result.profile,
        algorithm=result.algorithm,
        geometry=GeoJSONLineString(coordinates=result.coordinates),
        coordinates=result.coordinates,
        distance_m=result.distance_m,
        estimated_time_min=result.estimated_time_min,
        route_cost=result.route_cost,
        data_confidence=result.data_confidence,
        weights=WeightsOutput(
            w_d=result.weights.w_d,
            w_l=result.weights.w_l,
            w_p=result.weights.w_p,
            w_w=result.weights.w_w,
            w_r=result.weights.w_r,
        ),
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
        reasons=result.reasons,
    )


@router.post("/route", response_model=RouteResponse)
def compute_routes(
    payload: RouteRequest,
    graph: PedestrianGraph = Depends(get_graph),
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
    preferences = (
        RoutingPreferences(
            walking_speed_mps=prefs_in.walking_speed_mps,
            prefer_lit=prefs_in.prefer_lit,
            prefer_sidewalk=prefs_in.prefer_sidewalk,
            prefer_facilities=prefs_in.prefer_facilities,
            avoid_primary_roads=prefs_in.avoid_primary_roads,
            w_d=prefs_in.w_d,
            w_l=prefs_in.w_l,
            w_p=prefs_in.w_p,
            w_w=prefs_in.w_w,
            w_r=prefs_in.w_r,
        )
        if prefs_in is not None
        else None
    )

    try:
        results = compute_route_profiles(
            graph,
            origin_snap.node.node_id,
            dest_snap.node.node_id,
            preferences=preferences,
            algorithm=payload.algorithm,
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
            fastest=_to_route_option(results["fastest"]),
            balanced=_to_route_option(results["balanced"]),
            infrastructure_preferred=_to_route_option(results["infrastructure_preferred"]),
        ),
        disclaimer=SAFETY_DISCLAIMER,
    )


@router.get("/places/nearby", response_model=NearbyPlacesResponse)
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
