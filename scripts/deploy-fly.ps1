# Deploys Pingr to Fly.io: coordinator (public, iad) + worker app cloned
# into iad/ams/sin (private, reachable only over the org private network).
#
# Prereqs: fly CLI installed + `fly auth login` done. Run from repo root.
#   irm https://fly.io/install.ps1 | iex   (or scoop install flyctl)
#
# Costs (pay-as-you-go, ~per 30 days): 4 x shared-cpu-1x 256mb machines.

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not (Get-Command fly -ErrorAction SilentlyContinue)) {
    throw "fly CLI not found. Install it first: https://fly.io/docs/flyctl/install/"
}

$coordinatorApp = 'pingr-coordinator'
$workerApp = 'pingr-worker'
$workerRegions = @('iad', 'ams', 'sin')

# --- coordinator -------------------------------------------------------------
if (-not (fly apps list 2>$null | Select-String " $coordinatorApp ")) {
    fly apps create $coordinatorApp
}
fly deploy --config deploy/fly.coordinator.toml
fly scale show -a $coordinatorApp | Out-Null

# --- worker ------------------------------------------------------------------
if (-not (fly apps list 2>$null | Select-String " $workerApp ")) {
    fly apps create $workerApp
}
fly deploy --config deploy/fly.worker.toml

# Clone the primary-region machine into the remaining regions so the
# coordinator can fan out over <region>.pingr-worker.internal.
$machine = fly machines list --config deploy/fly.worker.toml --json 2>$null |
    ConvertFrom-Json | Select-Object -First 1
if (-not $machine) {
    throw "no worker machine found after deploy"
}
foreach ($region in $workerRegions) {
    if ($region -eq 'iad') { continue }
    $present = fly machines list --config deploy/fly.worker.toml --json 2>$null |
        ConvertFrom-Json | Where-Object { $_.region -eq $region }
    if (-not $present) {
        fly machines clone $machine.id --config deploy/fly.worker.toml --region $region
    }
}

Write-Output ""
Write-Output "Done. Coordinator: https://$coordinatorApp.fly.dev"
Write-Output "Workers: $workerRegions (private .internal)"
Write-Output "Next: verify with scripts/smoke-multiregion.ps1 once the frontend-origin is set."
