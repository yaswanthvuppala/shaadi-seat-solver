# WarmRoute

WarmRoute recommends pedestrian routes using mapped infrastructure, area weather, and unverified community observations. The bundled demo covers Madhapur, Hyderabad. Versioned data releases expand walking and place search to 19 Indian metros.

See the [metro release guide](docs/metro_release.md) for building coverage, enabling Amazon Location search, and publishing updates.

## Local setup

Use Python 3.12 and Node.js 20+ with npm. Run the commands below from the repository root on Windows.

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\setup.ps1
.\.venv\Scripts\python.exe -m uvicorn backend.app.main:app --reload --port 8000
```

On macOS or Linux, run `bash scripts/setup.sh` and use `./.venv/bin/python` in place of the Windows interpreter path. Setup uses the committed Madhapur data. Full setup details are in [SETUP.md](SETUP.md).

Open [Swagger UI](http://127.0.0.1:8000/docs) to try the route, weather, report, and nearby-place endpoints. The default reports database is `data/reports.sqlite3`. For optional settings, copy [.env.example](.env.example) to `.env` and add `--env-file .env` to the server command.

Run the Phase 1, 2, and 3 tests together.

```powershell
.\.venv\Scripts\python.exe -m pytest tests/ backend/tests/ -v
```

See the [Phase 3 report](docs/phase3_report.md) for the API contract, scoring, verification, and performance results.
