# Builds the Windows client into desktop/bin:
#   TougeMom-<version>-windows-setup.exe  installer for x64 and ARM64 Windows 10 and 11
#   TougeMom-<version>-windows-amd64.exe  the same program, run without installing
#   TougeMom-<version>-windows-arm64.exe  the ARM64 program; with the x64 one, what
#                                         the in-app update swaps in (desktop/update)
# Needs Go 1.27, Node.js, NSIS 3 and the Wails CLI:
#
#   go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
#   pwsh desktop/build/windows/package.ps1
[CmdletBinding()]
param(
    [string]$Wails = 'wails3',
    [string]$MakeNsis
)
$ErrorActionPreference = 'Stop'

# Invoke-Tool runs a program with the rest of the arguments and stops the
# build when it fails.
function Invoke-Tool {
    $executable, $arguments = $args
    & $executable @arguments
    if ($LASTEXITCODE -ne 0) { throw "$executable failed (exit code $LASTEXITCODE)" }
}

$desktop = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..'))
$root = Split-Path -Parent $desktop
$assets = Join-Path $desktop 'build\windows'
$version = (Get-Content -LiteralPath (Join-Path $root 'VERSION') -Raw).Trim()
$commit = (& git -C $root rev-parse --short HEAD).Trim()
$bin = Join-Path $desktop 'bin'
$work = Join-Path $bin 'windows'
if (-not $MakeNsis) {
    $found = Get-Command makensis -ErrorAction SilentlyContinue
    $MakeNsis = if ($found) { $found.Source } else { Join-Path ${env:ProgramFiles(x86)} 'NSIS\makensis.exe' }
}
if (-not (Test-Path -LiteralPath $MakeNsis)) { throw 'NSIS 3 is needed: https://nsis.sourceforge.io/Download' }

if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force }
New-Item -ItemType Directory -Force -Path $work | Out-Null

# The interface the program carries (-tags bundle): the client's, ui/dist.
Push-Location -LiteralPath $root
try {
    Invoke-Tool npm ci --ignore-scripts
    Invoke-Tool npm run ui:build
} finally {
    Pop-Location
}

# The icon, made from the brand logo, and the details the program's
# properties and Task Manager show.
$icon = Join-Path $work 'icon.ico'
Invoke-Tool $Wails generate icons -input (Join-Path $root 'web\assets\brand-logo.png') -windowsfilename $icon -macfilename (Join-Path $work 'icons.icns')
$details = [ordered]@{
    FileVersion      = $version
    ProductVersion   = $version
    CompanyName      = 'Touge Mom'
    FileDescription  = '头歌妈妈'
    ProductName      = '头歌妈妈'
    LegalCopyright   = 'GPL-3.0'
    OriginalFilename = 'TougeMom.exe'
    Comments         = 'https://github.com/RoseKhlifa/Touge-Mom'
}
$info = Join-Path $work 'info.json'
$json = [ordered]@{
    fixed = [ordered]@{ file_version = $version; product_version = $version }
    info  = [ordered]@{ '0409' = $details }
} | ConvertTo-Json -Depth 4
[IO.File]::WriteAllText($info, $json, [Text.UTF8Encoding]::new($false))

$saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
try {
    $env:GOOS = 'windows'
    $env:CGO_ENABLED = '0'
    foreach ($arch in 'amd64', 'arm64') {
        # go build links the icon, version details and manifest from the .syso
        # file it finds in the package.
        $syso = Join-Path $desktop "wails_windows_$arch.syso"
        try {
            Invoke-Tool $Wails generate syso -arch $arch -icon $icon -manifest (Join-Path $assets 'wails.exe.manifest') -info $info -out $syso
            $env:GOARCH = $arch
            Invoke-Tool go -C $desktop build -tags 'production,bundle' -trimpath -buildvcs=false `
                -ldflags "-H windowsgui -s -w -X educoder-cli.Commit=$commit" -o (Join-Path $work "TougeMom-$arch.exe") .
        } finally {
            Remove-Item -LiteralPath $syso -ErrorAction SilentlyContinue
        }
    }
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $saved.GOOS, $saved.GOARCH, $saved.CGO_ENABLED
}

Copy-Item -LiteralPath (Join-Path $work 'TougeMom-amd64.exe') -Destination (Join-Path $bin "TougeMom-$version-windows-amd64.exe") -Force
Copy-Item -LiteralPath (Join-Path $work 'TougeMom-arm64.exe') -Destination (Join-Path $bin "TougeMom-$version-windows-arm64.exe") -Force

# The installer carries Microsoft's WebView2 bootstrapper for computers
# without the runtime.
$nsis = Join-Path $assets 'nsis'
Invoke-Tool $Wails generate webview2bootstrapper -dir $nsis
Invoke-Tool $MakeNsis -V2 "-DINFO_PRODUCTVERSION=$version" `
    "-DARG_WAILS_AMD64_BINARY=$(Join-Path $work 'TougeMom-amd64.exe')" `
    "-DARG_WAILS_ARM64_BINARY=$(Join-Path $work 'TougeMom-arm64.exe')" `
    "-DARG_ICON=$icon" `
    "-DARG_OUTFILE=$(Join-Path $bin "TougeMom-$version-windows-setup.exe")" `
    (Join-Path $nsis 'project.nsi')

Get-ChildItem -LiteralPath $bin -File -Filter "TougeMom-$version-*" | Format-Table Name, Length
