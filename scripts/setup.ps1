param(
    [switch]$RebuildData
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

Write-Host "=== WarmRoute Windows Environment Setup ===" -ForegroundColor Cyan

# 1. Locate Python 3.12+
$PythonCmd = $null
if (Get-Command py -ErrorAction SilentlyContinue) {
    try {
        & py -3.12 --version *> $null
        if ($LASTEXITCODE -eq 0) { $PythonCmd = @("py", "-3.12") }
    } catch {}
}
if (-not $PythonCmd -and (Get-Command python -ErrorAction SilentlyContinue)) {
    $PythonCmd = @("python")
}
if (-not $PythonCmd) {
    throw "Python 3.12 is required but was not found on PATH."
}

# 2. Create .venv if missing
$VenvPython = Join-Path $RepoRoot ".venv\Scripts\python.exe"
$VenvPip = Join-Path $RepoRoot ".venv\Scripts\pip.exe"
$VenvPytest = Join-Path $RepoRoot ".venv\Scripts\pytest.exe"

if (-not (Test-Path $VenvPython)) {
    Write-Host "[1/5] Creating Python virtual environment at .venv..." -ForegroundColor Yellow
    if ($PythonCmd.Count -eq 2) {
        & $PythonCmd[0] $PythonCmd[1] -m venv .venv
    } else {
        & $PythonCmd[0] -m venv .venv
    }
    if ($LASTEXITCODE -ne 0) { throw "Failed to create .venv" }
} else {
    Write-Host "[1/5] Using existing .venv." -ForegroundColor Green
}

# 3. Install Python dependencies into .venv
Write-Host "[2/5] Installing backend and data_pipeline Python dependencies..." -ForegroundColor Yellow
& $VenvPython -m pip install --upgrade pip
if ($LASTEXITCODE -ne 0) { throw "Failed to upgrade pip" }

& $VenvPip install -r backend/requirements.txt -r data_pipeline/requirements.txt
if ($LASTEXITCODE -ne 0) { throw "Failed to install Python requirements" }

# 4. Install frontend dependencies
if (-not (Get-Command npm -ErrorAction SilentlyContinue)) {
    throw "Node.js and npm are required for frontend/ but 'npm' was not found on PATH."
}
Write-Host "[3/5] Installing frontend npm dependencies..." -ForegroundColor Yellow
Push-Location (Join-Path $RepoRoot "frontend")
try {
    npm install
    if ($LASTEXITCODE -ne 0) { throw "npm install failed" }
} finally {
    Pop-Location
}

# 5. Ensure Phase 1 data exists (or rebuild if requested)
$RequiredData = @(
    "data/nodes.json",
    "data/edges.json",
    "data/facilities.json"
)
$MissingData = $RequiredData | Where-Object { -not (Test-Path (Join-Path $RepoRoot $_)) }

if ($RebuildData -or $MissingData.Count -gt 0) {
    Write-Host "[4/5] Building Madhapur OSM dataset via data_pipeline.build_graph..." -ForegroundColor Yellow
    & $VenvPython -m data_pipeline.build_graph
    if ($LASTEXITCODE -ne 0) { throw "data_pipeline.build_graph failed" }
} else {
    Write-Host "[4/5] Phase 1 data files already present in data/." -ForegroundColor Green
}

# 6. Verify tests
Write-Host "[5/5] Running verification tests..." -ForegroundColor Yellow
& $VenvPytest tests/ backend/tests/ -v
if ($LASTEXITCODE -ne 0) { throw "Verification tests failed" }

Write-Host "=== WarmRoute setup complete! ===" -ForegroundColor Cyan
