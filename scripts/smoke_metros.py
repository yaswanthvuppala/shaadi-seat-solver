"""Check live metro place search and two walking trips per published city."""

from __future__ import annotations

import argparse

import httpx

from data_pipeline.build_metros import load_areas


def smoke(base_url: str) -> None:
    with httpx.Client(base_url=base_url, timeout=240) as api:
        coverage = api.get("/api/v1/coverage").raise_for_status().json()
        if not coverage["search_available"]:
            raise RuntimeError("Live place search is required for the metro smoke test.")
        published = {city["id"] for city in coverage["cities"]}
        for city in load_areas():
            city_id = city["id"]
            if city_id not in published:
                raise RuntimeError(f"Missing published coverage for {city['name']}.")
            points = []
            for query in city["smoke_places"]:
                result = api.post("/api/v1/places/search", json={"city_id": city_id, "query": query})
                places = result.raise_for_status().json()["places"]
                if not places:
                    raise RuntimeError(f"No match for {query!r} in {city['name']}.")
                points.append({key: places[0][key] for key in ("lat", "lng")})

            for origin, destination in zip(points, points[1:]):
                result = api.post("/api/v1/route", json={
                    "city_id": city_id,
                    "origin": origin,
                    "destination": destination,
                    "night_walk": True,
                    "preferences": {"weather_aware": False},
                })
                if result.is_error:
                    raise RuntimeError(f"{city['name']} route failed with {result.status_code}: {result.text}")
                route = result.json()["ranked_routes"][0]["route"]
                if route["distance_m"] <= 0 or route["estimated_time_min"] <= 0:
                    raise RuntimeError(f"{city['name']} returned no measurable walking trip.")
            print(f"{city['name']}: both walking trips passed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", default="http://127.0.0.1:8000")
    smoke(parser.parse_args().base_url)
