# Verifies a live multi-region probe against a deployed coordinator:
# POST /api/probe, then read the /ws stream and confirm one result per region.
#
# Usage: .\scripts\smoke-multiregion.ps1 [-BaseUrl https://pingr-coordinator.fly.dev] [-Url https://example.com]

param(
    [string]$BaseUrl = 'https://pingr-coordinator.fly.dev',
    [string]$Url = 'https://example.com'
)

Add-Type -AssemblyName System.Net.WebSockets

$body = @{ url = $Url } | ConvertTo-Json -Compress
$acc = Invoke-RestMethod -Uri "$BaseUrl/api/probe" -Method Post -Body $body -ContentType 'application/json'
Write-Output "probe id: $($acc.id)"

$ws = New-Object System.Net.WebSockets.ClientWebSocket
$ct = [System.Threading.CancellationToken]::None
$ws.ConnectAsync([Uri]("$BaseUrl/ws?id=$($acc.id)" -replace '^http', 'ws'), $ct).GetAwaiter().GetResult()

$regions = [System.Collections.Generic.List[string]]::new()
for ($i = 0; $i -lt 10; $i++) {
    $buffer = New-Object byte[] 8192
    $seg = [ArraySegment[byte]]::new($buffer)
    $res = $ws.ReceiveAsync($seg, $ct).GetAwaiter().GetResult()
    if ($res.MessageType -eq 'Close') { break }
    $text = [System.Text.Encoding]::UTF8.GetString($buffer, 0, $res.Count)
    Write-Output $text
    if ($text -match '"type":"region"') {
        $m = $text | ConvertFrom-Json
        [void]$regions.Add($m.region)
    }
    if ($text -match '"type":"done"') { break }
}
$ws.CloseAsync([System.Net.WebSockets.WebSocketCloseStatus]::NormalClosure, 'done', $ct).GetAwaiter().GetResult()

Write-Output ""
Write-Output "regions seen: $($regions -join ', ')"
if ($regions.Count -lt 2) {
    Write-Output "WARNING: expected 2+ regions, got $($regions.Count)."
    exit 1
}
Write-Output "multi-region smoke OK"
