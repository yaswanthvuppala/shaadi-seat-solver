#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

if [ -x ".venv/bin/python" ]; then
  VENV_PYTHON=".venv/bin/python"
  VENV_PYTEST=".venv/bin/pytest"
elif [ -x ".venv/Scripts/python.exe" ]; then
  VENV_PYTHON=".venv/Scripts/python.exe"
  VENV_PYTEST=".venv/Scripts/pytest.exe"
else
  echo "Error: Virtual environment missing at .venv. Run scripts/setup.sh first." >&2
  exit 1
fi

TEMP_DB="$(mktemp -u "${TMPDIR:-/tmp}/warmroute_verify_XXXXXX.sqlite3")"
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "Stopping background FastAPI server (PID $SERVER_PID)..."
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -f "$TEMP_DB" "${TEMP_DB}-wal" "${TEMP_DB}-shm"
}
trap cleanup EXIT

echo "=== WarmRoute Full Local Integration Verification ==="

# 1. Start FastAPI in background with isolated temporary reports SQLite DB
echo "[1/4] Starting FastAPI server on http://127.0.0.1:8000..."
REPORTS_DB_PATH="$TEMP_DB" PYTHONPATH="$REPO_ROOT" \
  "$VENV_PYTHON" -m uvicorn backend.app.main:app --host 127.0.0.1 --port 8000 >/dev/null 2>&1 &
SERVER_PID=$!

# 2. Wait for /health and run live HTTP + CORS + contract smoke checks
echo "[2/4] Waiting for /health and running live API & CORS smoke checks..."
"$VENV_PYTHON" scripts/smoke_check.py

# 3. Run backend pytest suite
echo "[3/4] Running backend pytest suite (backend/tests/)..."
"$VENV_PYTEST" backend/tests/ -v

# 4. Run frontend unit tests and production build
echo "[4/4] Running frontend tests (npm test) and production build (npm run build)..."
(cd frontend && npm test && npm run build)

echo "=== All backend + frontend integration checks passed! ==="
