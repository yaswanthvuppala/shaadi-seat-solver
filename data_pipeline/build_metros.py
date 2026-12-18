"""Build versioned walking graphs from a Geofabrik India PBF extract."""

from __future__ import annotations

import argparse
import json
import logging
import math
import shutil
import subprocess
from datetime import UTC, datetime
from pathlib import Path
from tempfile import TemporaryDirectory
from typing import Any
from urllib.parse import urlparse

import boto3
import osmnx as ox
from shapely.geometry import shape

from backend.app.core.night_crime import CrimeGrid
from backend.app.metros import CityArea
from data_pipeline.build_graph import SUPPORT_AMENITIES, configure_osmnx, serialize_graph_data

AREAS_PATH = Path(__file__).with_name("metro_areas.json")
LOGGER = logging.getLogger(__name__)
GRAPH_FILES = ("nodes.json", "edges.json", "facilities.json")


def load_areas() -> list[dict[str, Any]]:
    return json.loads(AREAS_PATH.read_text(encoding="utf-8"))


def buffered_bounds(area: CityArea) -> tuple[float, float, float, float]:
    west, south, east, north = area.bounds
    lat_delta = 2 / 111.0
    lng_delta = lat_delta / math.cos(math.radians(area.center[0]))
    return west - lng_delta, south - lat_delta, east + lng_delta, north + lat_delta


def extract_area(osmium: str, source: Path, area: CityArea, output: Path) -> None:
    bounds = ",".join(str(value) for value in buffered_bounds(area))
    subprocess.run(
        [osmium, "extract", "--strategy", "smart", "--bbox", bounds, "--output", str(output), str(source)],
        check=True,
    )


def read_facilities(source: Path, area: CityArea) -> list[dict[str, Any]]:
    import osmium

    factory = osmium.geom.GeoJSONFactory()
    amenities = set(SUPPORT_AMENITIES)
    facilities: dict[str, dict[str, Any]] = {}
    west, south, east, north = buffered_bounds(area)
    for feature in osmium.FileProcessor(source).with_areas():
        category = feature.tags.get("amenity")
        if isinstance(feature, osmium.osm.Node):
            if feature.tags.get("highway") == "street_lamp":
                category = "street_lamp"
            elif category not in amenities:
                continue
            if not feature.location.valid():
                continue
            id_ = f"node_{feature.id}"
            lat, lng = feature.location.lat, feature.location.lon
        elif isinstance(feature, osmium.osm.Area) and category in amenities:
            kind = "way" if feature.from_way() else "relation"
            id_ = f"{kind}_{feature.orig_id()}"
            try:
                point = shape(json.loads(factory.create_multipolygon(feature))).representative_point()
            except (RuntimeError, ValueError):
                continue
            if point.is_empty:
                continue
            lat, lng = point.y, point.x
        else:
            continue

        if south <= lat <= north and west <= lng <= east:
            facilities[id_] = {
                "facility_id": id_,
                "category": category,
                "name": feature.tags.get("name") or None,
                "lat": round(lat, 7),
                "lng": round(lng, 7),
            }
    return [facilities[key] for key in sorted(facilities)]


def write_json(path: Path, payload: Any) -> None:
    with path.open("w", encoding="utf-8") as handle:
        json.dump(payload, handle, ensure_ascii=False, allow_nan=False, separators=(",", ":"))
        handle.write("\n")


def build_city(source: Path, output: Path, area: CityArea, crime_dir: Path | None) -> bool:
    graph = ox.graph.graph_from_pbf(source, network_type="walk", simplify=False, retain_all=True)
    graph = ox.truncate.truncate_graph_bbox(graph, buffered_bounds(area))
    nodes, edges = serialize_graph_data(graph)
    if len(nodes) < 20 or len(edges) < 20 or not any(area.contains(node["lat"], node["lng"]) for node in nodes):
        raise ValueError(f"{area.name} has insufficient walking data.")

    facilities = read_facilities(source, area)
    output.mkdir()
    for filename, dataset in zip(GRAPH_FILES, (nodes, edges, facilities), strict=True):
        write_json(output / filename, dataset)

    crime_file = crime_dir / f"{area.id}.json" if crime_dir else None
    if crime_file and crime_file.is_file():
        crime = json.loads(crime_file.read_text(encoding="utf-8"))
        if not CrimeGrid.from_payload(crime, area.center).is_current():
            raise ValueError(f"The verified crime snapshot for {area.name} is stale or future-dated.")
        write_json(output / "crime.json", crime)
    LOGGER.info("%s: %d nodes, %d edges, %d facilities", area.name, len(nodes), len(edges), len(facilities))
    return crime_file is not None and crime_file.is_file()


def publish_release(output: Path, destination: str, *, promote: bool = False) -> None:
    manifest = json.loads((output / "manifest.json").read_text(encoding="utf-8"))
    version = manifest["version"]
    cities = manifest["cities"]
    expected = {entry["id"] for entry in load_areas()}
    actual = {CityArea.from_payload(city).id for city in cities}
    if expected != actual or len(cities) != len(expected):
        raise ValueError("S3 releases must include all 19 metros.")
    if not valid_version(version):
        raise ValueError("Invalid metro release version.")
    target = urlparse(destination)
    if target.scheme != "s3" or not target.netloc or target.query or target.fragment:
        raise ValueError("--publish requires an S3 bucket URI.")
    root = target.path.strip("/")
    prefix = "/".join(part for part in (root, version) if part)
    s3 = boto3.client("s3")
    try:
        for city in cities:
            city_id = city["id"]
            names = (*GRAPH_FILES, "crime.json") if city["crime"] else GRAPH_FILES
            for filename in names:
                s3.upload_file(str(output / city_id / filename), target.netloc, f"{prefix}/{city_id}/{filename}")
        # Publish the release index after all referenced city objects exist.
        s3.upload_file(str(output / "manifest.json"), target.netloc, f"{prefix}/manifest.json")
        if promote:
            manifest["data_prefix"] = version
            manifest_key = f"{root}/manifest.json" if root else "manifest.json"
            s3.put_object(
                Bucket=target.netloc, Key=manifest_key, ContentType="application/json",
                Body=json.dumps(manifest, ensure_ascii=False, allow_nan=False).encode("utf-8"),
            )
    finally:
        s3.close()
    LOGGER.info("Published metro release at s3://%s/%s/", target.netloc, prefix)


def valid_version(value: str) -> bool:
    return isinstance(value, str) and value.isascii() and value.replace("-", "").replace("_", "").isalnum()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--input", type=Path, help="India OSM PBF file. Requires osmium-tool.")
    source.add_argument("--city-pbfs", type=Path, help="Directory of previously extracted <city-id>.osm.pbf files.")
    source.add_argument("--release", type=Path, help="Use an existing, verified local release.")
    parser.add_argument("--output", type=Path, help="New release directory.")
    parser.add_argument("--city", action="append", help="Build only this city ID. Repeat for multiple cities.")
    parser.add_argument("--crime-dir", type=Path, help="Directory of reviewed <city-id>.json aggregates.")
    parser.add_argument("--version", default=datetime.now(UTC).strftime("%Y%m%dT%H%M%SZ"))
    parser.add_argument("--publish", help="Upload the validated release under this S3 URI.")
    parser.add_argument("--promote", action="store_true", help="Update the S3 root manifest after uploading.")
    args = parser.parse_args()
    if args.promote and not (args.release and args.publish):
        parser.error("--promote requires --release and --publish for a verified local release.")
    if args.release:
        if not args.publish or args.output or args.city or args.crime_dir:
            parser.error("--release requires --publish and reuses the manifest and dataset.")
        publish_release(args.release, args.publish, promote=args.promote)
        return
    if not args.output:
        parser.error("A new build requires --output.")
    if not valid_version(args.version):
        parser.error("--version must contain only ASCII letters, digits, hyphens, or underscores.")
    entries = load_areas()
    all_ids = {entry["id"] for entry in entries}
    if args.city and not set(args.city) <= all_ids:
        parser.error("Unknown city ID.")
    if args.publish and args.city:
        parser.error("S3 releases must include all 19 cities.")

    osmium = shutil.which("osmium") if args.input else None
    if args.input and (not args.input.is_file() or osmium is None):
        parser.error("--input requires an existing PBF file and osmium-tool on PATH.")
    args.output.mkdir(parents=True, exist_ok=False)
    configure_osmnx()
    cities = []
    with TemporaryDirectory(dir=args.output) as temporary:
        for entry in entries:
            if args.city and entry["id"] not in args.city:
                continue
            area = CityArea.from_payload(entry)
            if args.input:
                city_source = Path(temporary) / f"{area.id}.osm.pbf"
                extract_area(osmium, args.input, area, city_source)
            else:
                city_source = args.city_pbfs / f"{area.id}.osm.pbf"
            has_crime = build_city(city_source, args.output / area.id, area, args.crime_dir)
            cities.append({key: entry[key] for key in ("id", "name", "center", "bounds")} | {"crime": has_crime})
            if args.input:
                city_source.unlink()

    write_json(args.output / "manifest.json", {"version": args.version, "cities": cities})
    if args.publish:
        publish_release(args.output, args.publish)


if __name__ == "__main__":
    main()
