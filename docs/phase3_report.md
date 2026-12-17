# WarmRoute Phase 3

Phase 3 adds current area weather and expiring community hazard reports to the three existing Madhapur route profiles. The API gives a future client route geometry, weighted factor costs, report observations, weather freshness, and static OSM tag coverage.

## Architecture

```mermaid
flowchart LR
    API[FastAPI] --> E[Request routing snapshot]
    E --> W[Weather service]
    W --> WC[Memory or DynamoDB cache]
    W --> OM[Open-Meteo on cache miss]
    E --> R[Reports service]
    R --> RS[SQLite, memory, or DynamoDB]
    E --> I[Match active reports to indexed edge geometry]
    I --> A[A* or Dijkstra for all three profiles]
    A --> O[GeoJSON, costs, and data availability]
```

The FastAPI lifespan initializes the graph, the metric edge index, and shared service instances. Weather routing samples the midpoint of the snapped endpoints. The application retrieves weather and reads reports before pathfinding, then reuses the immutable inputs across all profiles. A* and Dijkstra use pure Python under `backend/app/core/` with in-memory access inside the search loop. The public `backend/app/routing.py` import path remains available.

## Weather

The service requests the seven current Open-Meteo variables using explicit Celsius, km/h, millimeter, and GMT ISO 8601 parameters. It validates the provider's units, timestamp, and numeric fields. Temperature and apparent temperature are in °C, relative humidity is in percent, precipitation is the amount in millimeters over the reported interval, and wind speed and gusts are in km/h. The weather code uses the provider's WMO code descriptions. Open-Meteo supplies model-derived current conditions. [Open-Meteo forecast documentation](https://open-meteo.com/en/docs)

The MVP exposure score is a heuristic. Each ramp starts at zero at the first threshold, reaches one at the second, and clamps outside the range. The score is the maximum of the ramps and any severe condition floor. Precipitation totals are scaled to an equivalent 15-minute interval for this calculation.

| Factor | Start | Saturation |
| --- | ---: | ---: |
| High apparent temperature | 32 °C | 45 °C |
| Low apparent temperature | 10 °C | 0 °C |
| Precipitation | 0.5 mm/15 min | 8 mm/15 min |
| Sustained wind | 25 km/h | 65 km/h |
| Wind gusts | 40 km/h | 90 km/h |
| Thunderstorm, WMO 95 | Score floor 0.85 | |
| Heavy thunderstorm or hail, WMO 96, 97, 99 | Score floor 1.00 | |

`ExposureRules` configures these thresholds. Scores below 0.30 are low, scores from 0.30 to below 0.70 are moderate, and higher scores are high. Unavailable observations have level `unknown`, a neutral additive score of 0, and null measurement fields.

The grid uses configurable WGS84 cells, 0.01° by default. The request uses the cell center and returns the caller's coordinates. The local cache keeps up to 1,024 cells and reuses observations for 600 seconds from retrieval by default. Concurrent requests for the same cell share the in-flight fetch within a process. A newly fetched observation up to 30 minutes old is `fresh`, and reuse within its fresh window is `cached`. An older usable observation or a retained observation after a refresh failure is `stale`. Observations age out after one hour, and the service rejects provider times more than 15 minutes ahead of the server. Errors with no usable observations return `unavailable`. HTTPX uses a 1.5-second connection timeout and 4 seconds for the other timeout phases.

The optional DynamoDB cache uses string partition key `grid_key`, an observation JSON value containing the UTC time and measurements, a numeric `fresh_until` epoch, and a numeric `ttl` epoch in whole seconds. The service checks stored TTL on reads. Stale retention lasts through the observation's hard expiry and the normal refresh window is independent. [AWS DynamoDB TTL documentation](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/TTL.html)

## Community reports

The server assigns each report a UUID and UTC timestamps. It sets `expires_at` to seven days after `reported_at`. Requests contain a supported category, integer severity from 1 through 5, a finite WGS84 point in the graph's rectangular coverage and within 1 km of a mapped node, and a description of 1 to 500 characters after trimming. Report records are unverified. The request schema collects no identity or contact fields.

- `streetlight_not_working`
- `broken_pavement`
- `waterlogging`
- `obstructed_footpath`
- `isolated_path`

SQLite persists local reports and indexes their expiry. The in-memory implementation supports isolated verification. DynamoDB stores string `report_id` as the partition key and numeric UTC epoch seconds in `reported_at` and `expires_at`. Configure table TTL on `expires_at`. The repository follows `LastEvaluatedKey`, including on empty filtered pages, and validates expiry after reading. The pilot caps reads at 40 pages of up to 250 evaluated items each. Hitting the cap returns a storage failure so callers can identify partial availability. [AWS DynamoDB scan documentation](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Scan.html)

Nearby queries use Haversine distance and a default radius of 500 m with a maximum of 2,000 m. Results are ordered by actual distance, then report ID. Active report reads use the strict condition `expires_at > now`. Routing also checks expiry when creating the snapshot.

## Routing and search

```text
C(e) = w_d D(e) + w_l L(e) + w_p P(e) + w_w S(e) + w_r T(e)
     + w_weather W(e) + w_reports R(e)
```

The static terms are distance, lighting, support facility isolation, sidewalk, and road type. The weights retain their Phase 2 meanings. Unknown OSM lighting and sidewalk tags receive neutral uncertainty penalties.

`W(e) = distance_m(e) × area exposure score`. A longer edge increases time outdoors at the same walking speed. The current graph supports this distance proxy. The service applies the same area score across the request, so relative route costs can move with distance and uniform weather may leave the selected path unchanged.

A local equirectangular projection anchored at the graph center converts report and polyline coordinates into meters. A static grid indexes the bounds of each segment. Candidate matching calculates the closest point on every relevant segment, including interior points of long and curved edges. Reversed copies of a geometry yield the same distance. Parallel paths are evaluated by their individual geometry.

For report severity `s`, distance `d` from the edge, and radius `r`, the report factor is `(s / 5) × max(0, 1 − d / r)`. `R(e)` is the edge length times the strongest factor among active reports, with report ID as a stable tiebreaker. The maximum caps the edge penalty at its length and keeps duplicate reports from stacking. A report may contribute to several edges within range. Edge summaries list distinct contributing observations along the selected geometry.

| Profile | `w_d` | `w_l` | `w_p` | `w_w` | `w_r` | `w_weather` | `w_reports` |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `fastest` | 1 | 0 | 0 | 0 | 0 | 0 | 0 |
| `balanced` | 1 | 0.5 | 0.35 | 0.45 | 0.40 | 0.55 | 1.25 |
| `infrastructure_preferred` | 1 | 1.5 | 0.8 | 1.5 | 1.2 | 0.75 | 2.0 |

The fastest profile always minimizes distance. Custom dynamic weights set the balanced profile, and the infrastructure-preferred profile uses 1.5 times each custom dynamic weight. Defaults apply independently when an override is omitted. `weather_aware: false` skips the weather lookup and sets both safety-aware weather weights to zero. Static preference resolution retains Phase 2 behavior, including infrastructure-preferred static weight floors.

A* computes a lower bound `m = min(C_static(e) / Haversine(source, target))` over edges with nonzero geometric separation. It uses `h(n) = m × Haversine(n, goal)`. The geographical triangle inequality gives `h(u) ≤ C_static(u,v) + h(v) ≤ C_dynamic(u,v) + h(v)`. This makes the heuristic admissible and consistent even for short stored edge lengths and zero weights. If there is no positive bound, the heuristic can be zero. The algorithms share the same edge-cost function and snapshot. The benchmark checks unrounded search costs to an absolute tolerance of `1e-8`, and automated tests compare the public costs to `0.001` cost units. Same-node routes have zero distance and cost, and disconnected routes return HTTP 404.

## API

| Method | Path | Response |
| --- | --- | --- |
| GET | `/health` | Liveness and service name |
| POST | `/api/v1/route` | GeoJSON geometry and metadata for all three profiles |
| GET | `/api/v1/weather?lat=17.4408895&lng=78.3922742` | Area conditions, scores, and freshness, including fallback |
| GET | `/api/v1/places/nearby` | Nearby mapped support facilities |
| POST | `/api/v1/reports` | HTTP 201 with the created observation |
| GET | `/api/v1/reports/nearby` | Search center, radius, count, and active reports with distances |
| GET | `/docs`, `/openapi.json` | Interactive documentation and machine-readable schemas |

### Create and list a report

```json
{
  "category": "waterlogging",
  "severity": 4,
  "lat": 17.4408895,
  "lng": 78.3922742,
  "description": "Water accumulated on the pedestrian path."
}
```

The HTTP 201 response includes the submitted fields, server-issued `report_id`, `reported_at`, `expires_at`, and `verified: false`. An example nearby response for `GET /api/v1/reports/nearby?lat=17.4408895&lng=78.3922742&radius_m=500` follows.

```json
{
  "center": {"lat": 17.4408895, "lng": 78.3922742},
  "radius_m": 500,
  "count": 1,
  "reports": [{
    "report_id": "30fd230f-a235-4ea6-95ff-8c2afc1edfca",
    "category": "waterlogging",
    "severity": 4,
    "lat": 17.4408895,
    "lng": 78.3922742,
    "description": "Water accumulated on the pedestrian path.",
    "reported_at": "2026-12-17T10:55:00Z",
    "expires_at": "2026-12-24T10:55:00Z",
    "verified": false,
    "distance_m": 0
  }]
}
```

Invalid inputs return HTTP 422. Report creation outside coverage returns HTTP 400. An unavailable report store returns HTTP 503 on report endpoints. Route requests continue with `reports_available: false` and zero report cost. When the store is available, an empty result indicates zero matching reports in the snapshot.

### Request a route

```json
{
  "origin": {"lat": 17.4408895, "lng": 78.3922742},
  "destination": {"lat": 17.450236, "lng": 78.379548},
  "preferences": {"weather_aware": true, "w_weather": 0.55, "w_reports": 1.25},
  "algorithm": "astar"
}
```

The response retains the request coordinates, snapped nodes, and `routes.fastest`, `routes.balanced`, and `routes.infrastructure_preferred`. Each profile adds `active_reports`, `community_report_penalty`, `weather_penalty`, and a weighted `cost_breakdown` with `distance`, `lighting`, `support_facilities`, `sidewalk`, `road_type`, `weather`, and `reports`. The factor values sum to `route_cost` up to its 0.001-unit rounding. The fastest profile can show observations on its geometry while recording zero report cost. `data_confidence` still measures distance-weighted OSM tag coverage. It uses 40% lighting, 40% sidewalk, and 20% road type.

The response adds shared weather and report availability. This excerpt shows disabled weather awareness.

```json
{
  "weather": {"status": "disabled", "available": false, "exposure_score": null, "observed_at": null},
  "reports_available": true,
  "disclaimer": "Safety-aware recommendations based on available data. Routes are not guaranteed to be safe."
}
```

### Weather response

This response was observed during the live test at the route origin.

```json
{
  "lat": 17.4408895,
  "lng": 78.3922742,
  "status": "fresh",
  "available": true,
  "exposure_score": 0.0,
  "exposure_level": "low",
  "description": "Overcast",
  "observed_at": "2026-12-17T10:45:00Z",
  "temperature_c": 30.2,
  "apparent_temperature_c": 28.9,
  "relative_humidity_pct": 28.0,
  "precipitation_mm": 0.0,
  "precipitation_interval_seconds": 900,
  "wind_speed_kmh": 8.1,
  "wind_gusts_kmh": 20.9,
  "weather_code": 3
}
```

## Setup and configuration

Install with the repository setup script and start the backend from the repository root. A blank `.env` is sufficient for local defaults. To use a customized `.env`, copy `.env.example`, edit values, and pass `--env-file .env`. Environment variables set in the shell also work.

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\setup.ps1
.\.venv\Scripts\python.exe -m uvicorn backend.app.main:app --reload --port 8000
.\.venv\Scripts\python.exe -m pytest backend/tests/ -v
.\.venv\Scripts\python.exe -m pytest tests/ -v
```

| Variable | Default or activation |
| --- | --- |
| `DATA_SOURCE` | Repository `data/`. Supports a directory, file URI, or S3 prefix |
| `CORS_ORIGINS` | `*`. Accepts comma-separated origins |
| `AWS_ENV` | `false`. Set to `true` with a weather table to activate DynamoDB weather caching |
| `AWS_REGION` | SDK region resolution. Example uses `ap-south-1` |
| `REPORTS_TABLE_NAME` | Blank. A configured value selects the DynamoDB report repository |
| `WEATHER_CACHE_TABLE_NAME` | Blank. Together with `AWS_ENV=true`, selects the DynamoDB weather cache |
| `REPORTS_DB_PATH` | Repository `data/reports.sqlite3` |
| `WEATHER_CACHE_TTL_SECONDS` | `600` seconds, positive integer |
| `WEATHER_GRID_SIZE` | `0.01` degrees, valid range 0.0001 to 1 |
| `REPORT_INFLUENCE_RADIUS_M` | `25` m, positive and at most 2,000 m |

Local mode uses the committed graph and needs no AWS credentials. A future AWS environment can supply table names, TTL configuration, and an IAM execution role. The SDK uses its normal credential chain.

## Verification

Baseline and final runs used Windows, Python 3.12.13, and the committed Madhapur datasets. External HTTP and AWS calls were stubbed in all automated tests. Report and weather expiry tests use controlled clocks.

| Suite | Baseline passed | Final passed |
| --- | ---: | ---: |
| Phase 1 data | 19 | 19 |
| Phase 2 backend and health | 23 | 23 |
| Phase 3 | | 93 |
| Total | 42 | 135 |

The suite has zero failures and zero skips. The dependency versions used emit a Starlette TestClient/httpx deprecation warning, which was also present in the baseline.

### Synthetic demonstration

The 425 m path A was selected by the balanced profile before a severity 5 report. With the report active in A's middle, the balanced and infrastructure-preferred profiles selected the 480 m path B, and fastest still selected A. At expiry, balanced selected A again. Separate cases exercised a curved edge, reverse copies, a parallel edge, duplicate submissions, and exact expiry.

### Live Madhapur demonstration

Uvicorn ran on port 8000 with reload and an isolated SQLite database. The graph contained 1,938 nodes, 5,116 directed edges, and 40 facilities. All eight documented paths were exercised, with HTTP 201 for report creation and HTTP 200 for the other operations. The nearby places search returned 13 facilities. Live weather was fresh on the first route and cached on the second. The test used origin `(17.4408895, 78.3922742)` and destination `(17.450236, 78.379548)`.

The severity 5 test report was placed at `(17.4493592, 78.38280275)` on the initial balanced route. Eight directed edges matched it. The balanced cost of edge `12718110827_6150060853_0` increased from 542.841 to 943.757 with the same weather score. The nearby report count moved from zero to one, then returned to zero after setting the test record's expiry in the past.

| Profile | Before m / min / cost | Active report m / min / cost | After expiry m / min / cost | Observed path |
| --- | --- | --- | --- | --- |
| Fastest | 1975.15 / 25.32 / 1975.152 | 1975.15 / 25.32 / 1975.152 | 1975.15 / 25.32 / 1975.152 | Same geometry throughout |
| Balanced | 1999.01 / 25.63 / 3324.368 | 2007.15 / 25.73 / 3516.178 | 1999.01 / 25.63 / 3324.368 | Changed while active, then restored |
| Infrastructure-preferred | 2191.41 / 28.09 / 5866.838 | 2155.83 / 27.64 / 6220.462 | 2191.41 / 28.09 / 5866.838 | Changed while active, then restored |

The selected balanced and infrastructure-preferred paths still included report costs of 136.286 and 218.058 while the report was active. A* and Dijkstra produced identical public optimal costs for each profile with the same active snapshot. Automated smoke tests also exercised explicit fallback and storage unavailability.

## Performance

Measurements used `perf_counter_ns` on one Windows machine with Python 3.12.13. The Phase 2 engine was loaded from commit `a676c84`. Both versions used the same loaded real graph and two origin/destination pairs. There were 30 interleaved iterations per pair. The second pair was `(17.4362542, 78.3971552)` to `(17.4536303, 78.3793830)`. Route measurements include snapping and building all three profiles. The Phase 3 measurements additionally include a warmed weather lookup and SQLite report lookup, with the live-test hazard present in the active case. Weather input was a deterministic normal observation with score zero. P95 uses the nearest-rank method.

| Measurement | Samples | Median ms | P95 ms |
| --- | ---: | ---: | ---: |
| Phase 2, three profiles | 60 | 61.18 | 73.32 |
| Phase 3, three profiles, empty report store | 60 | 34.90 | 42.38 |
| Phase 3, three profiles, one active report | 60 | 36.17 | 43.39 |
| Phase 3 A* search, including lower-bound scan | 180 | 9.15 | 13.50 |
| Phase 3 Dijkstra search | 180 | 6.14 | 9.40 |
| Phase 3 snapshot with one active report | 60 | 0.81 | 1.13 |
| SQLite nearby report lookup | 120 | 0.47 | 0.75 |
| In-memory weather cache hit | 120 | 0.028 | 0.037 |
| Weather cache miss with stubbed HTTP | 120 | 0.312 | 0.464 |
| Weather cache miss with live Open-Meteo | 12 | 425.02 | 1065.52 |

Adding one active report increased median Phase 3 time by 1.27 ms and p95 by 1.01 ms. A cache hit took about one-eleventh the median time of a miss through the stubbed HTTP path. All 12 live misses returned fresh observations over a reused client. Those calls were measured apart from routing.

Early measurements showed a roughly 20% median regression from additional edge-cost work. The final implementation skips unused dynamic factors during search, avoids constructing a penalty record at each expansion, and directly handles known single-value OSM road types. The initial full-graph lower-bound scan explains why A* took longer than Dijkstra on these pilot samples.

## Limitations and Phase 4 handoff

- The weather score is a hackathon heuristic using one area observation per route request. The OSM dataset lacks coverage for features such as shade, shelter, and verified flooding.
- Community reports are unverified. Report absence carries no positive safety confidence. Multiple nearby paths can receive the same observation in dense areas.
- SQLite is intended for single-host use and retains expired records on disk. DynamoDB scans consume capacity as the table grows. A future version could partition reports by geohash or another spatial cell, query nearby cells, and filter candidates by distance and expiry.
- Weather request coalescing is per application process. Separate processes can refresh an expired DynamoDB grid cell concurrently.
- Live AWS resource access, IAM permissions, and service-managed TTL deletion still require a deployment-stage verification. Phase 3 checks DynamoDB serialization, filtering, pagination, and environment selection using stubs.

Phase 4 can consume the documented route, weather, and community report endpoints. The OpenAPI schemas include the data availability flags and the distance-minimizing baseline for comparison in the map UI.
