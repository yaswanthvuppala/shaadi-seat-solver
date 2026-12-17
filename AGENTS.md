# AGENTS.md — WarmRoute Engineering Guidelines

**WarmRoute** is a multi-factor, safety-aware pedestrian navigation app for Madhapur, Hyderabad, built for Winter Hacks on AWS. All agents and contributors must follow these guidelines across every phase.

## 1. Stack & Repository Structure

- `backend/` — Python 3.12 + FastAPI (REST JSON API).
- `data_pipeline/` — Python scripts (`osmnx`, etc.) to fetch and process OpenStreetMap data.
- `data/` — Static processed graph and facility datasets (`nodes.json`, `edges.json`, `facilities.json`). Use portable JSON formats only—no Python-specific binary formats (e.g., `pickle`).
- `frontend/` — Next.js (App Router) + TypeScript + Tailwind CSS.

## 2. Clean Architecture (Go-Portable Core)

- Keep HTTP route handlers thin in `backend/app/api/`.
- Put all core routing logic (Haversine snapping, edge-weight scoring, A* search) in pure Python modules under `backend/app/core/` with **zero FastAPI imports** (and no web-framework dependencies), keeping future porting to Go straightforward.
- Strictly type all API request/response payloads with Pydantic models so the JSON contract remains explicit and stable.

## 3. Data Integrity & Honesty

- Missing OSM tags (e.g., `lit`, `sidewalk`) must be represented as `"unknown"` rather than assumed unsafe.
- Frame all outputs as **safety-aware recommendations**, never as guaranteed safe routes.
- Community reports must include timestamps, severity, and expiration logic.

## 4. Testing & Scope Discipline

- Write `pytest` tests for core routing logic (`backend/app/core/`) and FastAPI endpoints (`TestClient`).
- Do not modify files outside the scope of the current phase prompt.

## 5. Environment Bootstrap (Auto-Check Before Running Code)

- On any fresh clone or new machine, before running backend code, data scripts, frontend builds, or `pytest`, automatically check whether `.venv/`, `frontend/node_modules/`, and `data/` (`nodes.json`, `edges.json`, `facilities.json`) exist.
- If `.venv/` or `frontend/node_modules/` is missing, automatically run the project setup script before proceeding:
  - Windows (PowerShell): `powershell -ExecutionPolicy Bypass -File .\scripts\setup.ps1`
  - macOS / Linux / Git Bash: `bash scripts/setup.sh`
- See [SETUP.md](SETUP.md) for manual commands. Never run global `pip install`; always install and run Python tools via `.venv/`.

