"""Weather parsing, scoring, timeout, and cache contract tests."""

from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from dataclasses import replace
from datetime import UTC, datetime, timedelta
from threading import Barrier

import boto3
import httpx
import pytest
from botocore import UNSIGNED
from botocore.config import Config
from botocore.exceptions import ClientError
from botocore.stub import Stubber

from backend.app.weather import (
    CachedWeather,
    DynamoDBWeatherCache,
    ExposureRules,
    InMemoryWeatherCache,
    WeatherObservation,
    WeatherService,
    exposure_score,
)

NOW = datetime(2026, 12, 17, 12, tzinfo=UTC)
LAT, LNG = 17.4401, 78.3922


def open_meteo_body(at=NOW, **overrides):
    return {
        "utc_offset_seconds": 0,
        "current_units": {
            "time": "iso8601", "interval": "seconds", "temperature_2m": "°C",
            "apparent_temperature": "°C", "relative_humidity_2m": "%", "precipitation": "mm",
            "wind_speed_10m": "km/h", "wind_gusts_10m": "km/h", "weather_code": "wmo code",
        },
        "current": {
            "time": at.replace(tzinfo=None).isoformat(timespec="minutes"),
            "interval": 900, "temperature_2m": 25.0, "apparent_temperature": 26.0,
            "relative_humidity_2m": 54, "precipitation": 0.0, "wind_speed_10m": 13.0,
            "wind_gusts_10m": 19.0, "weather_code": 2, **overrides,
        },
    }


def test_open_meteo_fields_units_and_grid_cache():
    requests = []

    def upstream(request):
        requests.append(request)
        return httpx.Response(200, json=open_meteo_body())

    with httpx.Client(transport=httpx.MockTransport(upstream)) as client:
        service = WeatherService(client, InMemoryWeatherCache(), clock=lambda: NOW)
        fresh = service.get(LAT, LNG)
        nearby = service.get(17.4402, 78.3923)
        other = service.get(17.46, LNG)

    assert len(requests) == 2
    params = requests[0].url.params
    assert params["temperature_unit"] == "celsius"
    assert params["wind_speed_unit"] == "kmh"
    assert params["precipitation_unit"] == "mm"
    assert params["timezone"] == "GMT"
    assert set(params["current"].split(",")) == set(open_meteo_body()["current_units"]) - {"time", "interval"}
    assert requests[0].extensions["timeout"]["connect"] == 1.5
    assert requests[0].extensions["timeout"]["read"] == 4.0
    assert fresh.status == other.status == "fresh"
    assert nearby.status == "cached"
    assert (nearby.lat, nearby.lng) == (17.4402, 78.3923)
    assert fresh.available and fresh.exposure_score == 0 and fresh.exposure_level == "low"
    assert fresh.description == "Partly cloudy"
    assert fresh.observation.model_dump() == {
        "observed_at": NOW, "temperature_c": 25.0, "apparent_temperature_c": 26.0,
        "relative_humidity_pct": 54.0, "precipitation_mm": 0.0, "precipitation_interval_seconds": 900,
        "wind_speed_kmh": 13.0, "wind_gusts_kmh": 19.0, "weather_code": 2,
    }


@pytest.fixture
def normal_observation():
    return WeatherObservation(
        observed_at=NOW, temperature_c=25, apparent_temperature_c=26,
        relative_humidity_pct=54, precipitation_mm=0, precipitation_interval_seconds=900,
        wind_speed_kmh=13, wind_gusts_kmh=19, weather_code=2,
    )


@pytest.mark.parametrize(("changes", "expected"), [
    ({}, 0),
    ({"precipitation_mm": 4.25}, 0.5),
    ({"precipitation_mm": 17, "precipitation_interval_seconds": 3600}, 0.5),
    ({"wind_speed_kmh": 45}, 0.5),
    ({"wind_gusts_kmh": 65}, 0.5),
    ({"apparent_temperature_c": 38.5}, 0.5),
    ({"apparent_temperature_c": 5}, 0.5),
    ({"weather_code": 95}, 0.85),
    ({"weather_code": 99}, 1.0),
    ({"apparent_temperature_c": -1000, "wind_speed_kmh": 5000}, 1.0),
])
def test_exposure_rules(normal_observation, changes, expected):
    assert exposure_score(normal_observation.model_copy(update=changes)) == pytest.approx(expected)


def test_configurable_exposure_rules(normal_observation):
    rules = replace(ExposureRules(), heat=(20, 32))
    assert exposure_score(normal_observation, rules) == pytest.approx(0.5)


@pytest.mark.parametrize("failure", [
    "timeout", "http_error", "invalid_json", "incomplete", "nan", "wrong_units", "old", "future",
    "invalid_interval", "bad_shape",
])
def test_weather_fallback_without_measurements(failure):
    def upstream(request):
        if failure == "timeout":
            raise httpx.ReadTimeout("timed out", request=request)
        if failure == "http_error":
            return httpx.Response(502)
        if failure == "invalid_json":
            return httpx.Response(200, content=b"{")
        if failure == "bad_shape":
            return httpx.Response(200, json=[1, 2])
        body = open_meteo_body()
        if failure == "incomplete":
            del body["current"]["wind_gusts_10m"]
        elif failure == "wrong_units":
            body["current_units"]["wind_speed_10m"] = "mph"
        elif failure == "invalid_interval":
            body["current"]["interval"] = 0
        elif failure == "old":
            body = open_meteo_body(NOW - timedelta(hours=4))
        elif failure == "future":
            body = open_meteo_body(NOW + timedelta(hours=4))
        elif failure == "nan":
            return httpx.Response(
                200, content=httpx.Response(200, json=body).content.replace(b"25.0", b"NaN")
            )
        return httpx.Response(200, json=body)

    with httpx.Client(transport=httpx.MockTransport(upstream)) as client:
        result = WeatherService(client, InMemoryWeatherCache(), clock=lambda: NOW).get(LAT, LNG)
    assert result.status == "unavailable"
    assert result.observation is None
    assert result.exposure_score == 0
    assert result.exposure_level == "unknown"
    assert not result.available


def test_ten_minute_refresh_and_bounded_stale_on_error():
    now = NOW
    healthy = True
    requests = 0

    def upstream(_):
        nonlocal requests
        requests += 1
        return httpx.Response(200, json=open_meteo_body(now)) if healthy else httpx.Response(502)

    with httpx.Client(transport=httpx.MockTransport(upstream)) as client:
        service = WeatherService(client, InMemoryWeatherCache(), clock=lambda: now)
        assert service.get(LAT, LNG).status == "fresh"
        now += timedelta(seconds=599)
        assert service.get(LAT, LNG).status == "cached"
        now += timedelta(seconds=1)
        assert service.get(LAT, LNG).status == "fresh"
        assert requests == 2
        now += timedelta(minutes=10)
        healthy = False
        stale = service.get(LAT, LNG)
        assert stale.status == "stale"
        assert stale.observation.observed_at == NOW + timedelta(minutes=10)
        now += timedelta(minutes=50)
        assert service.get(LAT, LNG).status == "unavailable"


def test_old_but_usable_provider_data_is_labeled_stale():
    body = open_meteo_body(NOW - timedelta(minutes=40))
    with httpx.Client(transport=httpx.MockTransport(lambda _: httpx.Response(200, json=body))) as client:
        result = WeatherService(client, InMemoryWeatherCache(), clock=lambda: NOW).get(LAT, LNG)
    assert result.status == "stale" and result.available


def test_simultaneous_requests_in_the_same_grid_only_fetch_once():
    barrier = Barrier(8, timeout=5)
    requests = []

    def upstream(request):
        requests.append(request)
        return httpx.Response(200, json=open_meteo_body())

    with httpx.Client(transport=httpx.MockTransport(upstream)) as client:
        service = WeatherService(client, InMemoryWeatherCache(), clock=lambda: NOW)

        def get(index):
            barrier.wait()
            return service.get(LAT + index / 10_000, LNG)

        with ThreadPoolExecutor(max_workers=8) as pool:
            results = list(pool.map(get, range(8)))
    assert len(requests) == 1
    assert all(result.available for result in results)


@pytest.fixture
def dynamodb():
    with closing(boto3.client(
        "dynamodb", region_name="ap-south-1", config=Config(signature_version=UNSIGNED),
    )) as client:
        yield client


def test_mocked_dynamodb_cache_round_trip_and_explicit_hard_expiry(dynamodb, normal_observation):
    cache = DynamoDBWeatherCache(dynamodb, "weather")
    now = int(NOW.timestamp())
    entry = CachedWeather(normal_observation, now + 600, now + 3600)
    key = {"grid_key": {"S": "test"}}
    item = {
        **key, "observation": {"S": normal_observation.model_dump_json()},
        "fresh_until": {"N": str(now + 600)}, "ttl": {"N": str(now + 3600)},
    }
    get = {"TableName": "weather", "Key": key, "ConsistentRead": True}
    with Stubber(dynamodb) as stub:
        stub.add_response("put_item", {}, {"TableName": "weather", "Item": item})
        stub.add_response("get_item", {"Item": item}, get)
        stub.add_response("get_item", {"Item": item}, get)
        stub.add_response("get_item", {}, get)
        cache.put("test", entry)
        assert cache.get("test", now + 599) == entry
        assert cache.get("test", now + 3600) is None
        assert cache.get("test", now) is None
        stub.assert_no_pending_responses()


def test_unavailable_aws_cache_still_allows_weather():
    class UnavailableCache:
        def get(self, *_):
            raise ClientError({"Error": {"Code": "ServiceUnavailable"}}, "GetItem")

        def put(self, *_):
            raise ClientError({"Error": {"Code": "ServiceUnavailable"}}, "PutItem")

    with httpx.Client(transport=httpx.MockTransport(
        lambda _: httpx.Response(200, json=open_meteo_body())
    )) as client:
        result = WeatherService(client, UnavailableCache(), clock=lambda: NOW).get(LAT, LNG)
    assert result.status == "fresh" and result.available
