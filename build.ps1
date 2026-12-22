param(
    [switch]$SkipInstall,
    [switch]$Installer,
    [ValidateSet('amd64', 'arm64')][string]$Architecture = (go env GOHOSTARCH),
    [ValidatePattern('^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$')]
    [string]$Version = '0.4.2'
)
$ErrorActionPreference = 'Stop'
function Invoke-BuildStep {
    param([string]$Program)
    & $Program @args
    if ($LASTEXITCODE -ne 0) { throw "$Program failed ($LASTEXITCODE)" }
}
Push-Location $PSScriptRoot
$oldArch = $env:GOARCH
$oldCgo = $env:CGO_ENABLED
try {
    $version = $Version.TrimStart('v')
    $numeric = ($version -split '-')[0] + '.0'
    $env:GOARCH = go env GOHOSTARCH
    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force bin | Out-Null
    if (!$SkipInstall) { Invoke-BuildStep npm.cmd --prefix frontend ci }
    Invoke-BuildStep npm.cmd --prefix frontend run check
    Invoke-BuildStep npm.cmd --prefix frontend run build
    Invoke-BuildStep go test ./...
    Invoke-BuildStep wails3 generate icons -input icon.png -windowsfilename bin/icon.ico -macfilename bin/icon.icns
    $metadata = Get-Content -Raw build/info.json | ConvertFrom-Json
    $metadata.fixed.file_version = $numeric
    $metadata.fixed.product_version = $numeric
    $metadata.info.'0000'.ProductVersion = $version
    $metadata.info.'0000'.FileVersion = $version
    $metadata | ConvertTo-Json -Depth 5 | Set-Content -Encoding utf8NoBOM bin/info.json
    (Get-Content -Raw build/manticore.manifest).Replace('@VERSION@', $numeric) |
        Set-Content -Encoding utf8NoBOM bin/manticore.manifest
    Invoke-BuildStep wails3 generate syso -arch $Architecture -icon bin/icon.ico -info bin/info.json -manifest bin/manticore.manifest -out "manticore_windows_${Architecture}.syso"
    $env:GOARCH = $Architecture
    $output = if ($Installer) { "bin/Manticore-$Architecture.exe" } else { 'bin/Manticore.exe' }
    Invoke-BuildStep go build -trimpath -tags production -ldflags "-H windowsgui -s -w -X main.version=v$version" -o $output .
    Write-Host "Built $output ($Architecture)"
    if ($Installer) {
        $archive = 'bin/wintun-0.14.1.zip'
        $sha256 = '07C256185D6EE3652E09FA55C0B673E2624B565E02C4B9091C79CA7D2F24EF51'
        if (!(Test-Path -LiteralPath $archive)) {
            Invoke-WebRequest 'https://www.wintun.net/builds/wintun-0.14.1.zip' -OutFile $archive
        }
        if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $sha256) {
            throw 'Invalid Wintun archive. Check bin/wintun-0.14.1.zip.'
        }
        Expand-Archive -LiteralPath $archive -DestinationPath bin -Force
        $nsis = Get-Command makensis.exe -ErrorAction SilentlyContinue
        $compiler = if ($nsis) { $nsis.Source } else { "${env:ProgramFiles(x86)}\NSIS\makensis.exe" }
        Invoke-BuildStep $compiler /V2 "/DARCH=$Architecture" "/DVERSION=$version" "/DNUMERIC=$numeric" build/installer.nsi
        Write-Host "Built bin/Manticore-$version-windows-$Architecture-setup.exe"
    }
} finally {
    $env:GOARCH = $oldArch
    $env:CGO_ENABLED = $oldCgo
    Pop-Location
}
