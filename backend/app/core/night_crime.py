"""Read verified city aggregates and measure covered portions of routes."""

from __future__ import annotations

import math
from dataclasses import dataclass
from datetime import date, datetime, timedelta, timezone
from typing import Any

from backend.app.core.geo import EARTH_RADIUS_M, haversine_m

INDIA_TIME = timezone(timedelta(hours=5, minutes=30))
CELL_SIZE_M = 500.0
HIGH_INCIDENT_COUNT = 5
MIN_COMPARABLE_COVERAGE = 0.80
MAX_DATA_AGE = timedelta(days=90)


def night_walk_now(now: datetime | None = None) -> bool:
    hour = (now or datetime.now(INDIA_TIME)).astimezone(INDIA_TIME).hour
    return hour >= 20 or hour < 6


@dataclass(frozen=True, slots=True)
class CrimeExposure:
    covered_fraction: float
    high_incidence_m: float
    burden: float


@dataclass(frozen=True, slots=True)
class CrimeGrid:
    """Explicitly covered cells, including any confirmed zero-report cells."""

    source: str
    window_end: date
    center: tuple[float, float]
    counts: dict[tuple[int, int], int]

    @classmethod
    def from_payload(cls, payload: dict[str, Any], center: tuple[float, float]) -> CrimeGrid:
        if payload.get("verified") is not True:
            raise ValueError("Crime aggregates require a verified source.")
        source = payload["source"]
        window_start = date.fromisoformat(payload["window_start"])
        window_end = date.fromisoformat(payload["window_end"])
        if not isinstance(source, str) or not source.strip() or not 364 <= (window_end - window_start).days <= 366:
            raise ValueError("Crime aggregates require a named source and a 12-month observation window.")

        counts: dict[tuple[int, int], int] = {}
        for cell in payload["cells"]:
            x, y, count = cell["x"], cell["y"], cell["incident_count"]
            if any(type(value) is not int for value in (x, y, count)) or count < 0 or (x, y) in counts:
                raise ValueError("Crime cells must have unique integer indices and nonnegative counts.")
            counts[x, y] = count
        if not counts:
            raise ValueError("Crime aggregates contain no covered cells.")
        return cls(source.strip(), window_end, center, counts)

    def is_current(self, today: date | None = None) -> bool:
        age = (today or datetime.now(INDIA_TIME).date()) - self.window_end
        return timedelta(0) <= age <= MAX_DATA_AGE

    def exposure(self, coordinates: list[list[float]]) -> CrimeExposure:
        lat0, lng0 = self.center
        lat_scale = math.radians(1) * EARTH_RADIUS_M / CELL_SIZE_M
        lng_scale = lat_scale * math.cos(math.radians(lat0))
        total = covered = high = weighted = 0.0
        for (lng1, lat1), (lng2, lat2) in zip(coordinates, coordinates[1:]):
            length = haversine_m(lat1, lng1, lat2, lng2)
            total += length
            x1, y1 = (lng1 - lng0) * lng_scale, (lat1 - lat0) * lat_scale
            x2, y2 = (lng2 - lng0) * lng_scale, (lat2 - lat0) * lat_scale
            cuts = sorted({0.0, 1.0, *_cell_crossings(x1, x2), *_cell_crossings(y1, y2)})
            for start, end in zip(cuts, cuts[1:]):
                midpoint = (start + end) / 2
                cell = (math.floor(x1 + midpoint * (x2 - x1)), math.floor(y1 + midpoint * (y2 - y1)))
                count = self.counts.get(cell)
                if count is None:
                    continue
                segment_m = length * (end - start)
                covered += segment_m
                weighted += segment_m * min(count / HIGH_INCIDENT_COUNT, 1.0)
                if count >= HIGH_INCIDENT_COUNT:
                    high += segment_m
        return CrimeExposure(min(covered / total, 1.0) if total else 0.0, high, weighted / covered if covered else 0.0)


def _cell_crossings(start: float, end: float) -> list[float]:
    low, high = sorted((start, end))
    return [
        (boundary - start) / (end - start)
        for boundary in range(math.floor(low) + 1, math.ceil(high))
    ]
