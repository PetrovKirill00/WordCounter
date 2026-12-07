[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$bin = Join-Path $root 'bin'
$programs = @('crawler', 'gentoken', 'server')
$targets = @('windows', 'linux')
$go = (Get-Command go -CommandType Application -ErrorAction Stop).Source

# Preserve the caller's environment, including variables that were unset.
$oldGOOS = $env:GOOS
$oldGOARCH = $env:GOARCH
$oldCGO = $env:CGO_ENABLED

# Compile into a temporary directory first; keep existing binaries if a build fails.
New-Item -ItemType Directory -Force -Path $bin | Out-Null
$stage = Join-Path $bin ('.build-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
Push-Location $root
try {
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'

    foreach ($os in $targets) {
        $env:GOOS = $os
        $targetDir = Join-Path $stage "$os-amd64"
        New-Item -ItemType Directory -Path $targetDir | Out-Null

        foreach ($program in $programs) {
            $name = $program
            if ($os -eq 'windows') { $name += '.exe' }
            $output = Join-Path $targetDir $name
            Write-Host "Building $program for $os/amd64..."
            & $go build -trimpath -o $output "./cmd/$program"
            if ($LASTEXITCODE -ne 0) {
                throw "Build failed: $program ($os/amd64), exit code $LASTEXITCODE."
            }
        }
    }

    # Publish only after all six compilations succeed.
    foreach ($os in $targets) {
        $sourceDir = Join-Path $stage "$os-amd64"
        $destinationDir = Join-Path $bin "$os-amd64"
        New-Item -ItemType Directory -Force -Path $destinationDir | Out-Null
        foreach ($program in $programs) {
            $name = $program
            if ($os -eq 'windows') { $name += '.exe' }
            Copy-Item -LiteralPath (Join-Path $sourceDir $name) `
                -Destination (Join-Path $destinationDir $name) -Force
        }
    }
    Write-Host "Build complete: $bin"
} finally {
    $env:GOOS = $oldGOOS
    $env:GOARCH = $oldGOARCH
    $env:CGO_ENABLED = $oldCGO
    Pop-Location
    Remove-Item -LiteralPath $stage -Recurse -Force
}
