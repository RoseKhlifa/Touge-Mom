# Builds the Windows client: dist-client/TougeMom-<version>-windows-<arch>.exe,
# one file with the interface, icon and version information inside.
# Needs Go and Node.js; go-winres is fetched by go run.
#
#   pwsh packaging/windows/build.ps1 [-Arch amd64|arm64]
param(
  [ValidateSet('amd64', 'arm64')] [string] $Arch = 'amd64'
)
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
Push-Location $root
try {
  $version = (Get-Content -Raw VERSION).Trim()
  $commit = (git rev-parse --short HEAD 2>$null)
  if (-not $commit) { $commit = 'unknown' }

  npm ci --ignore-scripts
  if ($LASTEXITCODE) { throw 'npm ci failed' }
  npm run build
  if ($LASTEXITCODE) { throw 'npm run build failed' }

  # Icon, version information and a manifest for a sharp per-monitor-DPI
  # window. go build links the .syso file it finds in cmd/client.
  go run github.com/tc-hib/go-winres@v0.3.3 simply --arch $Arch --out cmd/client/rsrc --manifest gui `
    --icon web/assets/brand-logo.png --product-name '头歌妈妈' --file-description '头歌妈妈' `
    --original-filename 'TougeMom.exe' --copyright 'GPL-3.0' `
    --product-version "$version.0" --file-version "$version.0"
  if ($LASTEXITCODE) { throw 'go-winres failed' }

  New-Item -ItemType Directory -Force dist-client | Out-Null
  $exe = "dist-client/TougeMom-$version-windows-$Arch.exe"
  $env:GOOS = 'windows'; $env:GOARCH = $Arch; $env:CGO_ENABLED = '0'
  go build -trimpath -tags bundle -ldflags "-H=windowsgui -s -w -X educoder-cli.Commit=$commit" -o $exe ./cmd/client
  if ($LASTEXITCODE) { throw 'go build failed' }
  Get-Item $exe | Select-Object Name, Length
} finally {
  Remove-Item cmd/client/rsrc_windows_*.syso -ErrorAction SilentlyContinue
  Pop-Location
}
