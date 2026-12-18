"""Server-side Amazon Location place lookup for a published walking area."""

from __future__ import annotations

import logging
from dataclasses import dataclass
from typing import Any

from botocore.exceptions import BotoCoreError, ClientError

from backend.app.metros import CityArea

LOGGER = logging.getLogger(__name__)


class PlaceSearchUnavailable(RuntimeError):
    pass


@dataclass(frozen=True, slots=True)
class PlaceMatch:
    place_id: str
    name: str
    address: str | None
    lat: float
    lng: float


class PlaceSearch:
    def __init__(self, client: Any) -> None:
        self._client = client

    def search(self, area: CityArea, query: str) -> list[PlaceMatch]:
        try:
            response = self._client.search_text(
                QueryText=query,
                Filter={"BoundingBox": list(area.bounds), "IncludeCountries": ["IND"]},
                IntendedUse="SingleUse",
                MaxResults=8,
            )
        except (BotoCoreError, ClientError) as exc:
            LOGGER.warning("Place search failed for %s (%s)", area.id, type(exc).__name__)
            raise PlaceSearchUnavailable("Place search is temporarily unavailable. You can still choose points on the map.") from exc

        matches: list[PlaceMatch] = []
        seen: set[str] = set()
        for item in response.get("ResultItems", []):
            position = item.get("Position")
            place_id = item.get("PlaceId")
            name = item.get("Title")
            if not position or len(position) != 2 or not place_id or not name or place_id in seen:
                continue
            lng, lat = position
            if not area.contains(lat, lng):
                continue
            seen.add(place_id)
            matches.append(PlaceMatch(place_id, name, item.get("Address", {}).get("Label"), lat, lng))
        return matches
