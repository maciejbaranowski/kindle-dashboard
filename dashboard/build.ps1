param(
    [string]$GoArm = "7,softfloat",
    [string]$Output = "kindle-dashboard"
)

$ErrorActionPreference = "Stop"

$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $go) {
    $fallback = "C:\Program Files\Go\bin\go.exe"
    if (Test-Path $fallback) {
        $go = $fallback
    } else {
        throw "Go not found in PATH or at $fallback"
    }
}

$env:GOOS = "linux"
$env:GOARCH = "arm"
$env:GOARM = $GoArm
$env:CGO_ENABLED = "0"

Write-Host "Building $Output with $go (GOOS=$env:GOOS GOARCH=$env:GOARCH GOARM=$env:GOARM CGO_ENABLED=$env:CGO_ENABLED)"
& $go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed with exit code $LASTEXITCODE" }

& $go build -trimpath -ldflags="-s -w" -o $Output .
if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }

Get-Item $Output | Select-Object Name, Length
Get-FileHash $Output -Algorithm SHA256 | Select-Object Hash
