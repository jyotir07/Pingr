param(
    [string]$Base = 'http://localhost:8080'
)

$ErrorActionPreference = 'Stop'

$targets = @(
    'http://169.254.169.254/',
    'http://localhost/',
    'http://127.0.0.1/',
    'http://[::1]/',
    'http://metadata.google.internal/',
    'http://10.0.0.5/',
    'http://172.16.0.5/',
    'http://192.168.1.1/',
    'ftp://example.com/'
)

$failed = 0
foreach ($target in $targets) {
    $body = @{ url = $target } | ConvertTo-Json -Compress
    $status = $null
    try {
        Invoke-WebRequest -Uri "$Base/api/probe" -Method Post -Body $body -ContentType 'application/json' -UseBasicParsing | Out-Null
    }
    catch {
        $status = [int]$_.Exception.Response.StatusCode
    }
    if ($status -eq 400) {
        Write-Host "OK   $target -> 400"
    }
    else {
        if ($null -eq $status) { $status = 'no response' }
        Write-Host "FAIL $target -> $status (expected 400)"
        $failed++
    }
}

if ($failed -gt 0) {
    Write-Host "$failed target(s) were not rejected." -ForegroundColor Red
    exit 1
}
Write-Host "All SSRF smoke targets rejected." -ForegroundColor Green
