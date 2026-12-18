# Metro walking coverage

WarmRoute serves a city only when its walking graph appears in the configured release. The map outlines the supported area for each city. The 19 entries and place-search smoke cases live in [the city registry](../data_pipeline/metro_areas.json). Routes connect points in one city coverage area and use distance along the mapped walk network.

## Build a release

Use Python 3.12 in the project virtual environment and install [osmium-tool](https://osmcode.org/osmium-tool/) for cropping. On Windows, use WSL for the crop or pass previously cropped extracts with `--city-pbfs`. Run the project setup script if the virtual environment is missing. Update existing virtual environments with `.venv/bin/python -m pip install -r backend/requirements.txt -r data_pipeline/requirements.txt` or the corresponding Windows interpreter.

Download a dated [Geofabrik India PBF](https://download.geofabrik.de/asia/india/index.html) and verify its published checksum. Pass the extract to the builder from the repository root. This command writes a new local release.

```bash
.venv/bin/python -m data_pipeline.build_metros --input cache/metros/india.osm.pbf --output cache/metros/local
```

For a smaller local trial, add `--city hyderabad`. A directory passed to `--city-pbfs` must contain a file named `<city-id>.osm.pbf` for each city in the build. GeoJSON coordinates and walking-area bounds use longitude before latitude. The builder keeps intermediate walking nodes for precise endpoint snapping and preserves unknown OpenStreetMap lighting and sidewalk tags.

Set `METRO_DATA_SOURCE=cache/metros/local` when starting the API. Metro graphs load on demand, and their first request can take longer than subsequent requests. Set `METRO_GRAPH_CACHE_SIZE` to match the backend host's available memory. Set `AWS_PLACES_ENABLED=true` with an AWS role permitted to call `geo-places:SearchText` in `AWS_REGION` to enable online search. A release configured in S3 also requires `s3:GetObject` on its data prefix. With search disabled, users can select endpoints on the map.

## Validate and publish

Run the API with the new local release and AWS place search enabled. Run `python -m scripts.smoke_metros` through the project virtual environment to verify two place-to-place walks per metro. Open the frontend and verify that changing cities moves the map, displays the coverage outline, and renders the selected ranked route.

```bash
.venv/bin/python -m data_pipeline.build_metros --release cache/metros/local --publish s3://your-bucket/warmroute --promote
```

Use your bucket and prefix in the command. The publish role needs `s3:PutObject` at that prefix. The API can follow the promoted manifest at `METRO_DATA_SOURCE=s3://your-bucket/warmroute` and checks for a new release every five minutes when requests arrive. For rollback, point the API at the earlier version directory or restore its promotion manifest. A failing refresh leaves the previous snapshot active.

The monthly GitHub workflow runs when the repository variables `METRO_PUBLISH_ROLE_ARN` and `METRO_S3_URI` are set. Its federated role needs both the staging search and publishing permissions. The workflow validates live lookup and walking routes before promoting a release.

## Nighttime crime coverage

Launch cities use mapped infrastructure until a city has a verified nighttime source. Approved feeds must document reuse permission, the geographic area and observation window, and incident occurrence times and locations. Citywide totals, synthetic incidents, and unverified community hazards are excluded from nighttime crime scoring.

Place a reviewed `<city-id>.json` in the directory passed to `--crime-dir`. Each file has `verified: true`, a human-readable `source`, ISO dates `window_start` and `window_end` for a 12-month window, and `cells` with integer `x`, `y`, and `incident_count`. Use 500 m cells indexed from the registry center, with x increasing east and y increasing north. Count relevant reported serious public-space incidents occurring between 8 p.m. and 6 a.m. IST. Include a zero only for an explicitly covered cell. The API exposes route-level coverage and source dates. The score uses history through the source date and the app expires the input after 90 days.
