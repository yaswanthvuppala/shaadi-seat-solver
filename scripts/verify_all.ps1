$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $RepoRoot

$VenvPython = Join-Path $RepoRoot ".venv\Scripts\python.exe"
$VenvPytest = Join-Path $RepoRoot ".venv\Scripts\pytest.exe"

if (-not (Test-Path $VenvPython)) {
    throw "Virtual environment missing at .venv. Run .\scripts\setup.ps1 first."
}

$TempDbPath = Join-Path ([System.IO.Path]::GetTempPath()) ("warmroute_verify_" + [System.Guid]::NewGuid().ToString("N") + ".sqlite3")
$ServerProc = $null
$PrevReportsDb = $env:REPORTS_DB_PATH
$PrevPythonPath = $env:PYTHONPATH

try {
    Write-Host "=== WarmRoute Full Local Integration Verification ===" -ForegroundColor Cyan

    # 1. Start FastAPI in background with isolated temporary reports SQLite DB
    $env:REPORTS_DB_PATH = $TempDbPath
    $env:PYTHONPATH = $RepoRoot
    Write-Host "[1/4] Starting FastAPI server on http://127.0.0.1:8000..." -ForegroundColor Yellow
    $ServerProc = Start-Process -FilePath $VenvPython `
        -ArgumentList "-m", "uvicorn", "backend.app.main:app", "--host", "127.0.0.1", "--port", "8000" `
        -WorkingDirectory $RepoRoot `
        -PassThru `
        -WindowStyle Hidden

    # 2. Wait for /health and run live HTTP + CORS + contract smoke checks
    Write-Host "[2/4] Waiting for /health and running live API & CORS smoke checks..." -ForegroundColor Yellow
    & $VenvPython (Join-Path $RepoRoot "scripts\smoke_check.py")
    if ($LASTEXITCODE -ne 0) { throw "Live API smoke checks failed" }

    # 3. Run backend pytest suite
    Write-Host "[3/4] Running backend pytest suite (backend/tests/)..." -ForegroundColor Yellow
    & $VenvPytest backend/tests/ -v
    if ($LASTEXITCODE -ne 0) { throw "backend/tests/ failed" }

    # 4. Run frontend unit tests and production build
    Write-Host "[4/4] Running frontend tests (npm test) and production build (npm run build)..." -ForegroundColor Yellow
    Push-Location (Join-Path $RepoRoot "frontend")
    try {
        npm test
        if ($LASTEXITCODE -ne 0) { throw "frontend npm test failed" }

        npm run build
        if ($LASTEXITCODE -ne 0) { throw "frontend npm run build failed" }
    } finally {
        Pop-Location
    }

    Write-Host "=== All backend + frontend integration checks passed! ===" -ForegroundColor Green
} finally {
    if ($ServerProc -and -not $ServerProc.HasExited) {
        Write-Host "Stopping background FastAPI server (PID $($ServerProc.Id))..." -ForegroundColor Yellow
        Stop-Process -Id $ServerProc.Id -Force -ErrorAction SilentlyContinue
        Wait-Process -Id $ServerProc.Id -Timeout 5 -ErrorAction SilentlyContinue
    }
    $env:REPORTS_DB_PATH = $PrevReportsDb
    $env:PYTHONPATH = $PrevPythonPath
    if (Test-Path $TempDbPath) {
        Remove-Item $TempDbPath -Force -ErrorAction SilentlyContinue
    }
}
