$ErrorActionPreference = "Stop"

Write-Host "==> [1/3] Building Vue 3 + TypeScript + AntV X6 Frontend..." -ForegroundColor Cyan
Push-Location "$PSScriptRoot\web"
try {
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
} finally {
    Pop-Location
}

# Preserve .gitkeep so git tracking remains clean
if (-not (Test-Path "$PSScriptRoot\web\dist\.gitkeep")) {
    New-Item -ItemType File -Path "$PSScriptRoot\web\dist\.gitkeep" -Force | Out-Null
}

Write-Host "==> [2/3] Running Go static analysis (go vet)..." -ForegroundColor Cyan
$previousCGOEnabled = $env:CGO_ENABLED
try {
    $env:CGO_ENABLED = "0"
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

    Write-Host "==> [3/3] Compiling single-binary lingtopo.exe (CGO_ENABLED=0)..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o "$PSScriptRoot\lingtopo.exe" ./cmd/lingtopo
    if ($LASTEXITCODE -ne 0) { throw "Go build failed" }
} finally {
    if ($null -eq $previousCGOEnabled) {
        Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    } else {
        $env:CGO_ENABLED = $previousCGOEnabled
    }
}

$sizeMB = [Math]::Round((Get-Item "$PSScriptRoot\lingtopo.exe").Length / 1MB, 2)
Write-Host "==> Build succeeded: lingtopo.exe ($sizeMB MB)" -ForegroundColor Green
