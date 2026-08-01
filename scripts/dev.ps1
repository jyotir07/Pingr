<#
.SYNOPSIS
    Local dev loop: builds and starts two workers (8081, 8082) and the
    coordinator (8080), then waits for Enter to stop everything.
#>
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$bin = Join-Path $root 'bin'
New-Item -ItemType Directory -Force -Path $bin | Out-Null

Write-Host "Building binaries..."
go build -o (Join-Path $bin 'worker.exe') ./cmd/worker
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go build -o (Join-Path $bin 'coordinator.exe') ./cmd/coordinator
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$procs = @()
$saved = @{
    PINGR_ENV   = $env:PINGR_ENV
    PINGR_REGION = $env:PINGR_REGION
    PINGR_PORT  = $env:PINGR_PORT
    WORKER_HOSTS = $env:WORKER_HOSTS
}
try {
    $env:PINGR_ENV = 'dev'
    foreach ($w in @(@{ r = 'local-a'; p = 8081 }, @{ r = 'local-b'; p = 8082 })) {
        $env:PINGR_REGION = $w.r
        $env:PINGR_PORT = "$($w.p)"
        $procs += Start-Process -FilePath (Join-Path $bin 'worker.exe') -PassThru
    }
    $env:PINGR_PORT = '8080'
    $env:WORKER_HOSTS = 'http://localhost:8081,http://localhost:8082'
    $procs += Start-Process -FilePath (Join-Path $bin 'coordinator.exe') -PassThru

    Write-Host "Workers local-a (8081), local-b (8082) and coordinator (8080) started."
    Write-Host "Press Enter to stop everything."
    $null = Read-Host
}
finally {
    foreach ($p in $procs) {
        Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
    }
    $env:PINGR_ENV = $saved.PINGR_ENV
    $env:PINGR_REGION = $saved.PINGR_REGION
    $env:PINGR_PORT = $saved.PINGR_PORT
    $env:WORKER_HOSTS = $saved.WORKER_HOSTS
    Write-Host "Stopped."
}
