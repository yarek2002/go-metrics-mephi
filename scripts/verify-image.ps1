$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
$container = $null
try {
    $directory = New-Item -ItemType Directory -Force -Path ('evidence/image-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
    docker build -t go-metrics:local . | Tee-Object -FilePath (Join-Path $directory.FullName 'build.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Docker image build failed.' }

    $size = docker image inspect go-metrics:local --format '{{.Size}}'
    if ($LASTEXITCODE -ne 0) { throw 'Docker image inspection failed.' }
    "image_size_bytes=$size" | Tee-Object -FilePath (Join-Path $directory.FullName 'image.txt')
    if ([long]$size -le 0 -or [long]$size -ge 300000000) { throw 'Image must be below 300 MB.' }

    $container = docker run --detach --rm --publish '127.0.0.1::8080' go-metrics:local
    if ($LASTEXITCODE -ne 0 -or !$container) { throw 'Docker could not start the Go container.' }
    $binding = docker port $container 8080/tcp
    if ($LASTEXITCODE -ne 0 -or $binding -notmatch '^127\.0\.0\.1:\d+$') { throw 'No localhost port binding was assigned.' }
    $ready = $false
    for ($i = 0; $i -lt 20; $i++) {
        try {
            $health = Invoke-WebRequest -UseBasicParsing -Uri "http://$binding/healthz" -TimeoutSec 1
            $ready = $health.StatusCode -eq 204
        } catch { Start-Sleep -Milliseconds 250 }
        if ($ready) { break }
    }
    if (!$ready) { throw 'The container health check failed.' }
    "health_http_status=$($health.StatusCode)" | Tee-Object -FilePath (Join-Path $directory.FullName 'health.txt')
    Write-Host "Evidence saved to $($directory.FullName)"
} finally {
    if ($container) { docker stop $container | Out-Null }
    Pop-Location
}
