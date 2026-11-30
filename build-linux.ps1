# Build script — produces self-contained Linux (amd64) executables, one per frontend brand.
# Usage: .\build-linux.ps1
# Output: dist\linux\savicar\savicar  and  dist\linux\badencar\badencar
#
# Same flow as build.ps1 (frontend dist is embedded via //go:embed dist), but cross-compiles
# for Linux. The Windows tray icon / browser launcher are excluded by build tags
# (desktop_windows.go / desktop_other.go), so no CGO is needed.

$ErrorActionPreference = "Stop"
$apiDir = "$PSScriptRoot\savicar-api"
$outDir = "$PSScriptRoot\dist\linux"

function Restore-Placeholder {
    Remove-Item -Recurse -Force "$apiDir\dist" -ErrorAction SilentlyContinue
    New-Item -ItemType Directory -Force "$apiDir\dist" | Out-Null
    Set-Content "$apiDir\dist\index.html" "<!doctype html><html><body>build placeholder</body></html>"
}

try {
    Write-Host "==> Building savicar-web frontend..."
    Push-Location "$PSScriptRoot\savicar-web"; npm run build | Out-Null; if ($LASTEXITCODE) { throw "savicar-web build failed" }; Pop-Location

    Write-Host "==> Building badencar-web frontend..."
    Push-Location "$PSScriptRoot\badencar-web"; npm run build | Out-Null; if ($LASTEXITCODE) { throw "badencar-web build failed" }; Pop-Location

    $env:GOOS = "linux"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"

    foreach ($brand in @("savicar", "badencar")) {
        Write-Host "==> Packaging $brand (linux/amd64)..."
        Remove-Item -Recurse -Force "$apiDir\dist" -ErrorAction SilentlyContinue
        Copy-Item -Recurse "$PSScriptRoot\$brand-web\dist" "$apiDir\dist"

        New-Item -ItemType Directory -Force "$outDir\$brand" | Out-Null
        Push-Location $apiDir
        go build -ldflags "-s -w" -o "$outDir\$brand\$brand" .
        if ($LASTEXITCODE) { throw "go build failed for $brand" }
        Pop-Location
    }
}
finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Restore-Placeholder
}

Write-Host ""
Write-Host "Done!"
Get-ChildItem $outDir -Recurse -File | Select-Object FullName, @{N="MB";E={[math]::Round($_.Length/1MB,1)}}
