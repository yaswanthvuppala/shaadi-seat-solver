"""Versioned walking coverage and lazy local or S3 graph loading."""

from __future__ import annotations

import json
import logging
import math
import re
from collections import OrderedDict
from dataclasses import dataclass, field
from pathlib import Path
from threading import Lock
from time import monotonic
from typing import Any

from botocore.exceptions import BotoCoreError, ClientError
from ijson.common import JSONError

from backend.app.core.dynamic import EdgeReportIndex
from backend.app.core.night_crime import CrimeGrid
from backend.app.graph import OutOfBoundsError, PedestrianGraph, _load_json_s3, load_graph

LOGGER = logging.getLogger(__name__)
PILOT_ID = "madhapur"
METRO_SNAP_DISTANCE_M = 300.0


class MetroDataError(RuntimeError):
    """A city is published but its walking data could not be loaded."""


@dataclass(frozen=True, slots=True)
class CityArea:
    id: str
    name: str
    center: tuple[float, float]
    bounds: tuple[float, float, float, float]
    crime: bool = False

    def contains(self, lat: float, lng: float) -> bool:
        west, south, east, north = self.bounds
        return south <= lat <= north and west <= lng <= east

    @classmethod
    def from_payload(cls, payload: dict[str, Any]) -> CityArea:
        city_id = payload["id"]
        lat, lng = map(float, payload["center"])
        west, south, east, north = map(float, payload["bounds"])
        if (
            not re.fullmatch(r"[a-z]+(?:-[a-z]+)*", city_id)
            or city_id == PILOT_ID
            or not all(math.isfinite(value) for value in (lat, lng, west, south, east, north))
            or not (-180 <= west < lng < east <= 180 and -90 <= south < lat < north <= 90)
            or not str(payload["name"]).strip()
        ):
            raise ValueError("Invalid metro coverage.")
        return cls(city_id, str(payload["name"]).strip(), (lat, lng), (west, south, east, north), payload.get("crime") is True)


@dataclass(slots=True)
class CityNetwork:
    graph: PedestrianGraph
    crime: CrimeGrid | None = None
    _report_index: EdgeReportIndex | None = field(init=False, default=None, repr=False)
    _report_lock: Lock = field(init=False, default_factory=Lock, repr=False)

    @property
    def report_index(self) -> EdgeReportIndex:
        if self._report_index is None:
            with self._report_lock:
                if self._report_index is None:
                    self._report_index = EdgeReportIndex(self.graph)
        return self._report_index


class CityCatalog:
    def __init__(
        self, pilot: PedestrianGraph, source: str = "", s3_client: Any = None, cache_size: int = 2,
        *, manifest: dict[str, Any] | None = None, pilot_network: CityNetwork | None = None,
    ) -> None:
        self.source = source.rstrip("/")
        self.s3_client = s3_client
        if cache_size < 1:
            raise ValueError("METRO_GRAPH_CACHE_SIZE must be at least 1.")
        self._cache_size = cache_size
        self._cache: OrderedDict[str, CityNetwork] = OrderedDict()
        self._lock = Lock()
        south, west, north, east = pilot.bounds
        area = CityArea(PILOT_ID, "Madhapur demo", ((south + north) / 2, (west + east) / 2), (west, south, east, north))
        self.areas = {PILOT_ID: area}
        self.pilot = pilot_network or CityNetwork(pilot)
        self.graph_source = self.source
        self.version: str | None = None

        if self.source:
            if manifest is None:
                manifest = self._read_json(self.source, "manifest.json")
            prefix = manifest.get("data_prefix")
            if prefix is not None:
                if not isinstance(prefix, str) or not re.fullmatch(r"[A-Za-z0-9_-]+", prefix):
                    raise ValueError("Invalid metro graph release prefix.")
                self.graph_source = f"{self.source}/{prefix}"
            self.version = manifest["version"]
            if not isinstance(self.version, str) or not self.version.strip() or not manifest["cities"]:
                raise ValueError("Metro manifest requires a version and at least one city.")
            for item in manifest["cities"]:
                area = CityArea.from_payload(item)
                if area.id in self.areas:
                    raise ValueError(f"Duplicate city {area.id!r} in metro manifest.")
                self.areas[area.id] = area

    def _read_json(self, directory: str, filename: str) -> Any:
        if directory.startswith("s3://"):
            return _load_json_s3(directory, filename, self.s3_client)
        with (Path(directory) / filename).open(encoding="utf-8") as handle:
            return json.load(handle)

    def find(self, points: tuple[tuple[float, float], ...], city_id: str | None) -> CityArea:
        if city_id is not None:
            area = self.areas.get(city_id)
            if area is None:
                raise OutOfBoundsError("This city is outside the network coverage area.")
            if city_id == PILOT_ID or all(area.contains(*point) for point in points):
                return area
            raise OutOfBoundsError(f"Choose points within the walking coverage for {area.name}.")

        for area in self.areas.values():
            if all(area.contains(*point) for point in points):
                return area
        if len(self.areas) == 1:
            return self.areas[PILOT_ID]
        raise OutOfBoundsError("Choose points within one supported city's walking coverage.")

    def network(self, area: CityArea) -> CityNetwork:
        if area.id == PILOT_ID:
            return self.pilot
        with self._lock:
            cached = self._cache.get(area.id)
            if cached is not None:
                self._cache.move_to_end(area.id)
                return cached

            folder = f"{self.graph_source}/{area.id}"
            try:
                graph = load_graph(folder, s3_client=self.s3_client, stream=True)
                if not graph.edges:
                    raise ValueError("City graph has no pedestrian edges.")
            except (OSError, ValueError, KeyError, TypeError, BotoCoreError, ClientError, JSONError) as exc:
                LOGGER.warning("Could not load walking graph for %s", area.id, exc_info=True)
                raise MetroDataError(f"Walking data for {area.name} is temporarily unavailable.") from exc

            crime = None
            if area.crime:
                try:
                    crime = CrimeGrid.from_payload(self._read_json(folder, "crime.json"), area.center)
                except (OSError, ValueError, KeyError, TypeError, BotoCoreError, ClientError):
                    LOGGER.warning("Could not load verified crime data for %s", area.id, exc_info=True)

            network = CityNetwork(graph, crime)
            self._cache[area.id] = network
            if len(self._cache) > self._cache_size:
                self._cache.popitem(last=False)
            return network

    def refreshed(self) -> CityCatalog:
        manifest = self._read_json(self.source, "manifest.json")
        if manifest["version"] == self.version:
            return self
        return CityCatalog(
            self.pilot.graph, self.source, self.s3_client, self._cache_size,
            manifest=manifest, pilot_network=self.pilot,
        )


class CityCatalogProvider:
    """Adopt new published manifests while in-flight requests keep their old snapshot."""

    def __init__(self, catalog: CityCatalog, refresh_seconds: float = 300.0) -> None:
        self._catalog = catalog
        self._refresh_seconds = refresh_seconds
        self._refresh_at = monotonic() + refresh_seconds
        self._lock = Lock()

    def current(self) -> CityCatalog:
        if not self._catalog.source or monotonic() < self._refresh_at:
            return self._catalog
        if not self._lock.acquire(blocking=False):
            return self._catalog
        try:
            if monotonic() >= self._refresh_at:
                self._refresh_at = monotonic() + self._refresh_seconds
                try:
                    self._catalog = self._catalog.refreshed()
                except (OSError, ValueError, KeyError, TypeError, BotoCoreError, ClientError):
                    LOGGER.warning("Metro refresh failed. Serving the current release.", exc_info=True)
            return self._catalog
        finally:
            self._lock.release()
