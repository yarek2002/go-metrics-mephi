[CmdletBinding()]
param(
    [ValidateRange(1,600)][int]$Seconds = 10,
    [ValidateRange(1024,65535)][int]$HttpPort = 18080,
    [ValidateRange(1024,65535)][int]$RedisPort = 16379
)
$ErrorActionPreference = 'Stop'
if ($HttpPort -eq $RedisPort) { throw 'HTTP and Redis ports must differ.' }

Push-Location (Join-Path $PSScriptRoot '..')
$redis = $null
$app = $null
$buildDir = $null
$oldHttp = $env:HTTP_ADDR
$oldRedis = $env:REDIS_ADDR
try {
    foreach ($command in 'go','docker','python') { Get-Command $command | Out-Null }
    $evidence = New-Item -ItemType Directory -Force -Path ('evidence/local-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
    $buildDir = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ('go-metrics-' + [guid]::NewGuid()))
    $binary = Join-Path $buildDir.FullName 'go-metrics.exe'
    go build -o $binary .
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed.' }

    $redis = docker run --detach --rm --publish "127.0.0.1:${RedisPort}:6379" redis:7-alpine
    if ($LASTEXITCODE -ne 0 -or !$redis) { throw 'Docker could not start the Redis container.' }
    $pong = $null
    for ($i = 0; $i -lt 30; $i++) {
        $pong = docker exec $redis redis-cli ping 2>$null
        if ($pong -eq 'PONG') { break }
        Start-Sleep -Milliseconds 250
    }
    if ($pong -ne 'PONG') { throw 'Redis did not become ready.' }
    $pong | Set-Content (Join-Path $evidence.FullName 'redis-ping.txt')

    $env:HTTP_ADDR = "127.0.0.1:$HttpPort"
    $env:REDIS_ADDR = "127.0.0.1:$RedisPort"
    $app = Start-Process -FilePath $binary -WindowStyle Hidden -PassThru -RedirectStandardError (Join-Path $evidence.FullName 'service.log')
    $base = "http://127.0.0.1:$HttpPort"
    $ready = $false
    for ($i = 0; $i -lt 30; $i++) {
        if ($app.HasExited) { throw 'Go service exited. See service.log.' }
        try {
            $ready = (Invoke-WebRequest -UseBasicParsing -Uri "$base/healthz" -TimeoutSec 1).StatusCode -eq 204
        } catch { Start-Sleep -Milliseconds 200 }
        if ($ready) { break }
    }
    if (!$ready) { throw 'Go service did not become ready.' }

    $body = '{"timestamp":"2026-12-27T12:00:00Z","cpu":50,"rps":500}'
    Invoke-WebRequest -UseBasicParsing -Uri "$base/events" -Method Post -ContentType 'application/json' -Body $body | Out-Null
    Start-Sleep -Milliseconds 100
    $first = Invoke-WebRequest -UseBasicParsing -Uri "$base/analyze"
    $second = Invoke-WebRequest -UseBasicParsing -Uri "$base/analyze"
    @("first=$($first.Headers['X-Cache'])", "second=$($second.Headers['X-Cache'])", $second.Content) |
        Tee-Object -FilePath (Join-Path $evidence.FullName 'cache.txt')
    if ($first.Headers['X-Cache'] -ne 'MISS' -or $second.Headers['X-Cache'] -ne 'HIT') {
        throw 'Expected a Redis cache MISS followed by a HIT.'
    }

    python scripts/load.py --port $HttpPort --rps 500 --seconds $Seconds |
        Tee-Object -FilePath (Join-Path $evidence.FullName 'load-500.json')
    if ($LASTEXITCODE -ne 0) { throw 'The benchmark did not complete successfully.' }
    Invoke-RestMethod "$base/analyze" | ConvertTo-Json -Depth 4 |
        Set-Content (Join-Path $evidence.FullName 'analyze.json')
    Write-Host "Evidence saved to $($evidence.FullName)"
} finally {
    if ($app -and !$app.HasExited) { Stop-Process -Id $app.Id -ErrorAction SilentlyContinue }
    if ($redis) { docker stop $redis | Out-Null }
    if ($buildDir) { Remove-Item -LiteralPath (Join-Path $buildDir.FullName 'go-metrics.exe') -ErrorAction SilentlyContinue; Remove-Item -LiteralPath $buildDir.FullName -ErrorAction SilentlyContinue }
    $env:HTTP_ADDR = $oldHttp
    $env:REDIS_ADDR = $oldRedis
    Pop-Location
}
