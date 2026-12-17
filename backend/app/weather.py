"""Open-Meteo current conditions, exposure scoring, and injectable caches."""

from __future__ import annotations

import logging
import math
from collections import OrderedDict
from collections.abc import Callable
from concurrent.futures import Future
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from threading import Lock
from typing import Any, Literal, Protocol

import httpx
from botocore.exceptions import BotoCoreError, ClientError
from pydantic import AwareDatetime, BaseModel, ConfigDict, Field

LOGGER = logging.getLogger(__name__)
OPEN_METEO_URL = "https://api.open-meteo.com/v1/forecast"
DEFAULT_CACHE_TTL_SECONDS = 600
DEFAULT_GRID_SIZE = 0.01
FRESH_OBSERVATION_AGE = timedelta(minutes=30)
MAX_OBSERVATION_AGE = timedelta(hours=1)
MAX_OBSERVATION_LEAD = timedelta(minutes=15)
WeatherStatus = Literal["fresh", "cached", "stale", "unavailable"]
ExposureLevel = Literal["low", "moderate", "high", "unknown"]

CURRENT_UNITS = {
    "temperature_2m": "°C",
    "apparent_temperature": "°C",
    "relative_humidity_2m": "%",
    "precipitation": "mm",
    "wind_speed_10m": "km/h",
    "wind_gusts_10m": "km/h",
    "weather_code": "wmo code",
}
WEATHER_DESCRIPTIONS = {
    0: "Clear",
    1: "Mostly clear",
    2: "Partly cloudy",
    3: "Overcast",
    45: "Fog",
    48: "Freezing fog",
    51: "Light drizzle",
    53: "Moderate drizzle",
    55: "Heavy drizzle",
    56: "Light freezing drizzle",
    57: "Heavy freezing drizzle",
    61: "Light rain",
    63: "Moderate rain",
    65: "Heavy rain",
    66: "Light freezing rain",
    67: "Heavy freezing rain",
    71: "Light snowfall",
    73: "Moderate snowfall",
    75: "Heavy snowfall",
    77: "Snow grains",
    80: "Light showers",
    81: "Moderate showers",
    82: "Heavy showers",
    85: "Light snow showers",
    86: "Heavy snow showers",
    95: "Thunderstorm",
    96: "Thunderstorm with hail",
    97: "Heavy thunderstorm",
    99: "Thunderstorm with heavy hail",
}


class WeatherObservation(BaseModel):
    """Validated model-derived conditions at the provider's observation time."""

    model_config = ConfigDict(frozen=True, allow_inf_nan=False, strict=True)

    observed_at: AwareDatetime
    temperature_c: float
    apparent_temperature_c: float
    relative_humidity_pct: float = Field(ge=0, le=100)
    precipitation_mm: float = Field(ge=0)
    precipitation_interval_seconds: int = Field(gt=0)
    wind_speed_kmh: float = Field(ge=0)
    wind_gusts_kmh: float = Field(ge=0)
    weather_code: int = Field(ge=0, le=99)


@dataclass(frozen=True, slots=True)
class ExposureRules:
    """Each pair is the start and saturation threshold, in API units."""

    heat: tuple[float, float] = (32.0, 45.0)
    cold: tuple[float, float] = (10.0, 0.0)
    rain_per_15_min: tuple[float, float] = (0.5, 8.0)
    wind: tuple[float, float] = (25.0, 65.0)
    gusts: tuple[float, float] = (40.0, 90.0)
    thunderstorm_floor: float = 0.85
    severe_floor: float = 1.0

    def __post_init__(self) -> None:
        for start, end in (self.heat, self.rain_per_15_min, self.wind, self.gusts):
            if not (math.isfinite(start) and math.isfinite(end) and start < end):
                raise ValueError("Increasing exposure thresholds must be finite and ordered.")
        cold_start, cold_end = self.cold
        if not (math.isfinite(cold_start) and math.isfinite(cold_end) and cold_start > cold_end):
            raise ValueError("Cold exposure thresholds must be finite and decreasing.")
        if not 0 <= self.thunderstorm_floor <= self.severe_floor <= 1:
            raise ValueError("Severe weather score floors must be ordered within [0, 1].")


def exposure_score(observation: WeatherObservation, rules: ExposureRules = ExposureRules()) -> float:
    """Use the maximum of five clamped linear ramps and the severe-code floor."""
    def ramp(value: float, thresholds: tuple[float, float]) -> float:
        start, end = thresholds
        return min(1.0, max(0.0, (value - start) / (end - start)))

    code = observation.weather_code
    severe = 0.0
    if code == 95:
        severe = rules.thunderstorm_floor
    elif code in (96, 97, 99):
        severe = rules.severe_floor
    return max(
        ramp(observation.apparent_temperature_c, rules.heat),
        ramp(observation.apparent_temperature_c, rules.cold),
        ramp(
            observation.precipitation_mm / observation.precipitation_interval_seconds * 900,
            rules.rain_per_15_min,
        ),
        ramp(observation.wind_speed_kmh, rules.wind),
        ramp(observation.wind_gusts_kmh, rules.gusts),
        severe,
    )


@dataclass(frozen=True, slots=True)
class WeatherResult:
    lat: float
    lng: float
    observation: WeatherObservation | None
    status: WeatherStatus
    exposure_score: float

    @property
    def available(self) -> bool:
        return self.observation is not None

    @property
    def exposure_level(self) -> ExposureLevel:
        if not self.available:
            return "unknown"
        if self.exposure_score < 0.3:
            return "low"
        return "moderate" if self.exposure_score < 0.7 else "high"

    @property
    def description(self) -> str:
        if self.observation is None:
            return "Weather data unavailable"
        return WEATHER_DESCRIPTIONS.get(self.observation.weather_code, "Unrecognized weather code")


@dataclass(frozen=True, slots=True)
class CachedWeather:
    observation: WeatherObservation
    fresh_until: int
    ttl: int


class WeatherCache(Protocol):
    def get(self, grid_key: str, now: float) -> CachedWeather | None: ...
    def put(self, grid_key: str, entry: CachedWeather) -> None: ...


class InMemoryWeatherCache:
    """Thread-safe, bounded local weather cache with least-recently-used eviction."""

    def __init__(self, max_entries: int = 1024) -> None:
        self._entries: OrderedDict[str, CachedWeather] = OrderedDict()
        self._max_entries = max_entries
        self._lock = Lock()

    def get(self, grid_key: str, now: float) -> CachedWeather | None:
        with self._lock:
            entry = self._entries.get(grid_key)
            if entry is None:
                return None
            if entry.ttl <= now:
                del self._entries[grid_key]
                return None
            self._entries.move_to_end(grid_key)
            return entry

    def put(self, grid_key: str, entry: CachedWeather) -> None:
        with self._lock:
            self._entries[grid_key] = entry
            self._entries.move_to_end(grid_key)
            if len(self._entries) > self._max_entries:
                self._entries.popitem(last=False)


class DynamoDBWeatherCache:
    def __init__(self, client: Any, table_name: str) -> None:
        self._client = client
        self._table = table_name

    def get(self, grid_key: str, now: float) -> CachedWeather | None:
        response = self._client.get_item(
            TableName=self._table, Key={"grid_key": {"S": grid_key}}, ConsistentRead=True
        )
        item = response.get("Item")
        if not item or int(item["ttl"]["N"]) <= now:
            return None
        return CachedWeather(
            observation=WeatherObservation.model_validate_json(item["observation"]["S"]),
            fresh_until=int(item["fresh_until"]["N"]),
            ttl=int(item["ttl"]["N"]),
        )

    def put(self, grid_key: str, entry: CachedWeather) -> None:
        self._client.put_item(
            TableName=self._table,
            Item={
                "grid_key": {"S": grid_key},
                "observation": {"S": entry.observation.model_dump_json()},
                "fresh_until": {"N": str(entry.fresh_until)},
                "ttl": {"N": str(entry.ttl)},
            },
        )


class WeatherService:
    def __init__(
        self,
        client: httpx.Client,
        cache: WeatherCache,
        *,
        ttl_seconds: int = DEFAULT_CACHE_TTL_SECONDS,
        grid_size: float = DEFAULT_GRID_SIZE,
        rules: ExposureRules = ExposureRules(),
        clock: Callable[[], datetime] = lambda: datetime.now(UTC),
    ) -> None:
        if ttl_seconds <= 0 or not 0.0001 <= grid_size <= 1:
            raise ValueError("Weather cache requires a positive TTL and a grid of 0.0001 to 1 degree.")
        self._client = client
        self._cache = cache
        self._ttl_seconds = ttl_seconds
        self._grid_size = grid_size
        self._rules = rules
        self._clock = clock
        self._in_flight: dict[str, Future[tuple[WeatherObservation | None, WeatherStatus]]] = {}
        self._lock = Lock()

    def _grid(self, lat: float, lng: float) -> tuple[str, float, float]:
        size = self._grid_size
        row, col = math.floor(lat / size), math.floor(lng / size)
        return (
            f"v1:{size}:{row}:{col}",
            min(90.0, max(-90.0, (row + 0.5) * size)),
            min(180.0, max(-180.0, (col + 0.5) * size)),
        )

    def get(self, lat: float, lng: float) -> WeatherResult:
        if not (-90 <= lat <= 90 and -180 <= lng <= 180):
            raise ValueError("Weather coordinates must be finite WGS84 coordinates.")
        key, grid_lat, grid_lng = self._grid(lat, lng)
        with self._lock:
            flight = self._in_flight.get(key)
            owner = flight is None
            if flight is None:
                flight = Future()
                self._in_flight[key] = flight
        if owner:
            try:
                flight.set_result(self._load(key, grid_lat, grid_lng))
            except BaseException as exc:
                flight.set_exception(exc)
                raise
            finally:
                with self._lock:
                    del self._in_flight[key]
        observation, status = flight.result()
        score = exposure_score(observation, self._rules) if observation is not None else 0.0
        return WeatherResult(lat, lng, observation, status, score)

    def _load(
        self, key: str, lat: float, lng: float
    ) -> tuple[WeatherObservation | None, WeatherStatus]:
        now = self._clock()
        cached = None
        try:
            cached = self._cache.get(key, now.timestamp())
        except (BotoCoreError, ClientError, KeyError, TypeError, ValueError) as exc:
            LOGGER.warning("Weather cache read failed (%s)", type(exc).__name__)
        if cached is not None and cached.fresh_until > now.timestamp():
            age = now - cached.observation.observed_at
            if -MAX_OBSERVATION_LEAD <= age <= MAX_OBSERVATION_AGE:
                return cached.observation, "cached" if age <= FRESH_OBSERVATION_AGE else "stale"

        try:
            observation = self._fetch(lat, lng)
            now = self._clock()
            age = now - observation.observed_at
            if not -MAX_OBSERVATION_LEAD <= age <= MAX_OBSERVATION_AGE:
                raise ValueError("Provider returned an out-of-range observation timestamp.")
        except (httpx.HTTPError, KeyError, TypeError, ValueError, OverflowError) as exc:
            LOGGER.warning("Open-Meteo current weather unavailable (%s)", type(exc).__name__)
            now = self._clock()
            if (
                cached is not None
                and cached.ttl > now.timestamp()
                and -MAX_OBSERVATION_LEAD <= now - cached.observation.observed_at <= MAX_OBSERVATION_AGE
            ):
                return cached.observation, "stale"
            return None, "unavailable"

        if cached is not None and cached.observation.observed_at > observation.observed_at:
            if cached.ttl > now.timestamp() and cached.observation.observed_at - now <= MAX_OBSERVATION_LEAD:
                return cached.observation, "stale"
        entry = CachedWeather(
            observation,
            math.ceil(now.timestamp() + self._ttl_seconds),
            math.ceil((observation.observed_at + MAX_OBSERVATION_AGE).timestamp()),
        )
        try:
            self._cache.put(key, entry)
        except (BotoCoreError, ClientError) as exc:
            LOGGER.warning("Weather cache write failed (%s)", type(exc).__name__)
        return observation, "fresh" if age <= FRESH_OBSERVATION_AGE else "stale"

    def _fetch(self, lat: float, lng: float) -> WeatherObservation:
        response = self._client.get(
            OPEN_METEO_URL,
            params={
                "latitude": round(lat, 7),
                "longitude": round(lng, 7),
                "current": ",".join(CURRENT_UNITS),
                "temperature_unit": "celsius",
                "wind_speed_unit": "kmh",
                "precipitation_unit": "mm",
                "timezone": "GMT",
                "timeformat": "iso8601",
            },
            timeout=httpx.Timeout(4.0, connect=1.5),
        )
        response.raise_for_status()
        body = response.json()
        units = body["current_units"]
        if (
            body["utc_offset_seconds"] != 0
            or units["time"] != "iso8601"
            or units["interval"] != "seconds"
            or any(units[name] != unit for name, unit in CURRENT_UNITS.items())
        ):
            raise ValueError("Unexpected provider units or time zone.")
        current = body["current"]
        observed_at = datetime.fromisoformat(current["time"])
        if observed_at.tzinfo is not None and observed_at.utcoffset() != timedelta(0):
            raise ValueError("Expected a UTC timestamp.")
        return WeatherObservation(
            observed_at=observed_at.replace(tzinfo=UTC),
            temperature_c=current["temperature_2m"],
            apparent_temperature_c=current["apparent_temperature"],
            relative_humidity_pct=current["relative_humidity_2m"],
            precipitation_mm=current["precipitation"],
            precipitation_interval_seconds=current["interval"],
            wind_speed_kmh=current["wind_speed_10m"],
            wind_gusts_kmh=current["wind_gusts_10m"],
            weather_code=current["weather_code"],
        )
