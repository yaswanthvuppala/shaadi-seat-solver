"""Pydantic request and response schemas for the WarmRoute HTTP API."""

from __future__ import annotations

import math
from datetime import date, datetime
from typing import Literal
from uuid import UUID

from pydantic import AliasChoices, BaseModel, ConfigDict, Field, field_validator

from backend.app.core.dynamic import HazardCategory
from backend.app.reports import MAX_DESCRIPTION_LENGTH
from backend.app.routing import DEFAULT_WALKING_SPEED_MPS
from backend.app.weather import ExposureLevel, WeatherResult, WeatherStatus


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
    weather_aware: bool = Field(default=True, description="Include area weather in safety-aware costs.")
    w_weather: float | None = Field(default=None, ge=0.0, le=100.0)
    w_reports: float | None = Field(default=None, ge=0.0, le=100.0)

    @field_validator("walking_speed_mps", "w_d", "w_l", "w_p", "w_w", "w_r", "w_weather", "w_reports")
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
    city_id: str | None = Field(default=None, max_length=40)
    night_walk: bool | None = None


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
    w_weather: float
    w_reports: float


class CostBreakdownOutput(BaseModel):
    """Weighted factor contributions, in the same units as route_cost."""

    distance: float
    lighting: float
    support_facilities: float
    sidewalk: float
    road_type: float
    weather: float
    reports: float


class ReportInput(BaseModel):
    """An unverified community observation contributed for the pilot area."""

    model_config = ConfigDict(extra="forbid", str_strip_whitespace=True)

    category: HazardCategory
    severity: int = Field(strict=True, ge=1, le=5)
    lat: float = Field(strict=True, ge=-90, le=90, allow_inf_nan=False)
    lng: float = Field(strict=True, ge=-180, le=180, allow_inf_nan=False)
    description: str = Field(min_length=1, max_length=MAX_DESCRIPTION_LENGTH)
    city_id: str | None = Field(default=None, max_length=40)


class ReportOutput(BaseModel):
    """A report with its server-issued identity and UTC lifetime."""

    model_config = ConfigDict(from_attributes=True)

    report_id: UUID
    category: HazardCategory
    severity: int
    lat: float
    lng: float
    description: str
    reported_at: datetime
    expires_at: datetime
    verified: Literal[False] = False


class NearbyReportOutput(ReportOutput):
    distance_m: float


class NearbyReportsResponse(BaseModel):
    center: CoordinateOutput
    radius_m: float
    count: int
    reports: list[NearbyReportOutput]


class WeatherResponse(CoordinateOutput):
    """Open-Meteo area conditions and the MVP exposure heuristic."""

    status: WeatherStatus
    available: bool
    exposure_score: float = Field(ge=0, le=1)
    exposure_level: ExposureLevel
    description: str
    observed_at: datetime | None = None
    temperature_c: float | None = None
    apparent_temperature_c: float | None = None
    relative_humidity_pct: float | None = None
    precipitation_mm: float | None = None
    precipitation_interval_seconds: int | None = None
    wind_speed_kmh: float | None = None
    wind_gusts_kmh: float | None = None
    weather_code: int | None = None

    @classmethod
    def from_result(cls, result: WeatherResult) -> WeatherResponse:
        values = result.observation.model_dump() if result.observation is not None else {}
        return cls(
            lat=result.lat,
            lng=result.lng,
            status=result.status,
            available=result.available,
            exposure_score=result.exposure_score,
            exposure_level=result.exposure_level,
            description=result.description,
            **values,
        )


class RouteWeatherOutput(BaseModel):
    """Weather shared by the three route profiles in one request."""

    status: WeatherStatus | Literal["disabled"]
    available: bool
    exposure_score: float | None = Field(ge=0, le=1)
    observed_at: datetime | None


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
    data_confidence: float = Field(description="Coverage of mapped OSM tags along the route.")
    weights: WeightsOutput
    summary: RouteSummaryOutput
    reasons: list[str]
    active_reports: list[ReportOutput]
    community_report_penalty: float
    weather_penalty: float
    cost_breakdown: CostBreakdownOutput


class RouteProfilesOutput(BaseModel):
    """Container holding all three recommended route profiles."""

    fastest: RouteOptionOutput
    balanced: RouteOptionOutput
    infrastructure_preferred: RouteOptionOutput


class RankedRouteOutput(BaseModel):
    route_id: str
    route: RouteOptionOutput
    safety_index: float | None
    evidence_coverage: float
    crime_coverage: float | None
    crime_used: bool
    extra_distance_m: float
    extra_time_min: float
    detour_pct: float
    detour_reason: str | None


class RouteResponse(BaseModel):
    """Response payload for POST /api/v1/route."""

    origin: CoordinateOutput
    destination: CoordinateOutput
    snapped_origin: SnappedNodeOutput
    snapped_destination: SnappedNodeOutput
    routes: RouteProfilesOutput
    disclaimer: str
    weather: RouteWeatherOutput
    reports_available: bool
    city_id: str
    night_walk: bool
    ranked_routes: list[RankedRouteOutput]
    crime_status: Literal["off", "unavailable", "limited", "available"]
    crime_source: str | None = None
    crime_as_of: date | None = None


class CityOutput(BaseModel):
    id: str
    name: str
    center: CoordinateOutput
    bounds: tuple[float, float, float, float]


class CoverageResponse(BaseModel):
    version: str | None
    search_available: bool
    cities: list[CityOutput]


class PlaceSearchInput(BaseModel):
    model_config = ConfigDict(str_strip_whitespace=True, extra="forbid")

    city_id: str = Field(min_length=1, max_length=40)
    query: str = Field(min_length=2, max_length=200)


class PlaceMatchOutput(CoordinateOutput):
    model_config = ConfigDict(from_attributes=True)

    place_id: str
    name: str
    address: str | None


class PlaceSearchResponse(BaseModel):
    places: list[PlaceMatchOutput]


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
