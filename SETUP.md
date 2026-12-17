# WarmRoute — Teammate Setup Guide

Follow this guide when cloning **WarmRoute** on a new machine before starting Phase 2+.

## Prerequisites

- **Python 3.12** (`python --version` or `py -3.12 --version`)
- **Node.js 20+** and **npm** (`node --version`, `npm --version`)

## One-Command Setup

### Windows (PowerShell)

```powershell
.\scripts\setup.ps1
```

If PowerShell blocks script execution, run:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\setup.ps1
```

### macOS / Linux / Git Bash

```bash
bash scripts/setup.sh
```

> Pass `-RebuildData` (PowerShell) or `--rebuild-data` (Bash) if you want to re-download the Madhapur OSM data from Overpass API. Otherwise, if `data/nodes.json`, `data/edges.json`, and `data/facilities.json` are already committed in the repo, setup skips the slow Overpass download.

## What Setup Does

1. Creates a project virtual environment at `.venv/` (never installs packages globally).
2. Installs `backend/requirements.txt` and `data_pipeline/requirements.txt` into `.venv/`.
3. Installs Node dependencies inside `frontend/` (`npm install`).
4. Verifies `data/nodes.json`, `data/edges.json`, and `data/facilities.json` exist (and runs `python -m data_pipeline.build_graph` if missing).
5. Runs `pytest tests/ backend/tests/ -v` to confirm everything works on your machine.

## Useful Commands After Setup

- **Run all tests:**
  - Windows: `.\.venv\Scripts\pytest.exe tests/ backend/tests/ -v`
  - macOS/Linux: `./.venv/bin/pytest tests/ backend/tests/ -v`
- **Start FastAPI backend (dev):**
  - Windows: `.\.venv\Scripts\uvicorn.exe backend.app.main:app --reload`
  - macOS/Linux: `./.venv/bin/uvicorn backend.app.main:app --reload`
- **Start Next.js frontend (dev):**
  - Copy `frontend/.env.example` to `frontend/.env.local` (defaults `NEXT_PUBLIC_API_BASE_URL=http://localhost:8000`)
  - `cd frontend && npm run dev`
- **Verify frontend tests, types, lint, and build:**
  - `cd frontend && npm test && npm run typecheck && npm run lint && npm run build`
- **Rebuild OSM data (optional):**
  - Windows: `.\.venv\Scripts\python.exe -m data_pipeline.build_graph`
  - macOS/Linux: `./.venv/bin/python -m data_pipeline.build_graph`
