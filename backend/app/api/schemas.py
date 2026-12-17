"""Pydantic request and response schemas for the WarmRoute HTTP API."""

from __future__ import annotations

import math
from typing import Literal

from pydantic import AliasChoices, BaseModel, Field, field_validator

from backend.app.routing import DEFAULT_WALKING_SPEED_MPS


def _ensure_finite(value: float) -> float:
    if not math.isfinite(value):
        raise ValueError("Coordinate or numeric value must be finite.")
    return value


class CoordinateInput(BaseModel):
    """WGS84 coordinate pair for API requests."""

    lat: float = Field(..., ge=-90.0, le=90.0, description="Latitude in decimal degrees.")
    lng: float = Field(
        ...,
        ge=-180.0,
        le=180.0,
        validation_alias=AliasChoices("lng", "lon"),
        description="Longitude in decimal degrees.",
    )

    @field_validator("lat", "lng")
    @classmethod
    def check_finite(cls, value: float) -> float:
        return _ensure_finite(value)


class CoordinateOutput(BaseModel):
    """WGS84 coordinate pair for API responses."""

    lat: float
    lng: float


class SnappedNodeOutput(BaseModel):
    """Graph intersection node snapped to a requested coordinate."""

    node_id: str
    lat: float
    lng: float
    snap_distance_m: float


class RoutePreferencesInput(BaseModel):
    """Optional user routing preferences and factor weights."""

    walking_speed_mps: float = Field(default=DEFAULT_WALKING_SPEED_MPS, gt=0.0, le=5.0)
    prefer_lit: bool = False
    prefer_sidewalk: bool = False
    prefer_facilities: bool = False
    avoid_primary_roads: bool = False
    w_d: float | None = Field(default=None, ge=0.0, le=100.0)
    w_l: float | None = Field(default=None, ge=0.0, le=100.0)
    w_p: float | None = Field(default=None, ge=0.0, le=100.0)
    w_w: float | None = Field(default=None, ge=0.0, le=100.0)
    w_r: float | None = Field(default=None, ge=0.0, le=100.0)

    @field_validator("walking_speed_mps", "w_d", "w_l", "w_p", "w_w", "w_r")
    @classmethod
    def check_optional_finite(cls, value: float | None) -> float | None:
        if value is not None:
            return _ensure_finite(value)
        return value


class RouteRequest(BaseModel):
    """Request payload for POST /api/v1/route."""

    origin: CoordinateInput
    destination: CoordinateInput
    preferences: RoutePreferencesInput | None = None
    algorithm: Literal["astar", "dijkstra"] = "astar"


class GeoJSONLineString(BaseModel):
    """GeoJSON LineString geometry with [lng, lat] coordinate pairs."""

    type: Literal["LineString"] = "LineString"
    coordinates: list[list[float]]


class WeightsOutput(BaseModel):
    """Active weights applied to compute a route profile."""

    w_d: float
    w_l: float
    w_p: float
    w_w: float
    w_r: float


class RouteSummaryOutput(BaseModel):
    """Aggregated factual infrastructure metrics along a route."""

    lit_true_pct: float
    lit_false_pct: float
    lit_unknown_pct: float
    sidewalk_true_pct: float
    sidewalk_false_pct: float
    sidewalk_unknown_pct: float
    road_types: list[str]
    nearest_facility_m: float | None
    nearby_facilities_count: int


class RouteOptionOutput(BaseModel):
    """Single recommended pedestrian route profile."""

    profile: Literal["fastest", "balanced", "infrastructure_preferred"]
    algorithm: Literal["astar", "dijkstra"]
    geometry: GeoJSONLineString
    coordinates: list[list[float]]
    distance_m: float
    estimated_time_min: float
    route_cost: float
    data_confidence: float
    weights: WeightsOutput
    summary: RouteSummaryOutput
    reasons: list[str]


class RouteProfilesOutput(BaseModel):
    """Container holding all three recommended route profiles."""

    fastest: RouteOptionOutput
    balanced: RouteOptionOutput
    infrastructure_preferred: RouteOptionOutput


class RouteResponse(BaseModel):
    """Response payload for POST /api/v1/route."""

    origin: CoordinateOutput
    destination: CoordinateOutput
    snapped_origin: SnappedNodeOutput
    snapped_destination: SnappedNodeOutput
    routes: RouteProfilesOutput
    disclaimer: str


class NearbyFacilityOutput(BaseModel):
    """Support facility or lighting asset within search radius."""

    facility_id: str
    category: str
    name: str | None
    lat: float
    lng: float
    distance_m: float


class NearbyPlacesResponse(BaseModel):
    """Response payload for GET /api/v1/places/nearby."""

    center: CoordinateOutput
    radius_m: float
    count: int
    facilities: list[NearbyFacilityOutput]
