#!/usr/bin/env bash
set -euo pipefail

REBUILD_DATA=false
for arg in "$@"; do
  case "$arg" in
    --rebuild-data) REBUILD_DATA=true ;;
    *)
      echo "Unknown option: $arg" >&2
      exit 1
      ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

echo "=== WarmRoute Environment Setup ==="

# 1. Locate Python
if command -v python3.12 >/dev/null 2>&1; then
  PYTHON_BIN="python3.12"
elif command -v python3 >/dev/null 2>&1; then
  PYTHON_BIN="python3"
elif command -v python >/dev/null 2>&1; then
  PYTHON_BIN="python"
else
  echo "Error: Python 3.12+ is required but was not found on PATH." >&2
  exit 1
fi

# 2. Create .venv if missing
if [ ! -f ".venv/bin/python" ]; then
  echo "[1/5] Creating Python virtual environment at .venv..."
  "$PYTHON_BIN" -m venv .venv
else
  echo "[1/5] Using existing .venv."
fi

# 3. Install Python dependencies into .venv
echo "[2/5] Installing backend and data_pipeline Python dependencies..."
.venv/bin/python -m pip install --upgrade pip
.venv/bin/pip install -r backend/requirements.txt -r data_pipeline/requirements.txt

# 4. Install frontend dependencies
if ! command -v npm >/dev/null 2>&1; then
  echo "Error: Node.js and npm are required for frontend/." >&2
  exit 1
fi
echo "[3/5] Installing frontend npm dependencies..."
(cd frontend && npm install)

# 5. Ensure Phase 1 data exists
if [ "$REBUILD_DATA" = true ] || [ ! -f "data/nodes.json" ] || [ ! -f "data/edges.json" ] || [ ! -f "data/facilities.json" ]; then
  echo "[4/5] Building Madhapur OSM dataset via data_pipeline.build_graph..."
  .venv/bin/python -m data_pipeline.build_graph
else
  echo "[4/5] Phase 1 data files already present in data/."
fi

# 6. Verify tests
echo "[5/5] Running verification tests..."
.venv/bin/pytest tests/ backend/tests/ -v

echo "=== WarmRoute setup complete! ==="
