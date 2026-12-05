[CmdletBinding()]
param(
    [ValidateNotNullOrEmpty()]
    [string]$Listen = '0.0.0.0:50051',

    [ValidateSet('info', 'debug')]
    [string]$LogLevel = 'info'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$serverExe = Join-Path $root 'bin/windows-amd64/server.exe'
$envScript = Join-Path $root 'env.ps1'
$logFile = Join-Path $root 'server.log'

if (-not (Test-Path -LiteralPath $serverExe -PathType Leaf)) {
    throw 'server.exe is missing. Run scripts/build.ps1 first.'
}

# The server uses paths relative to the project root (certs, token_hashes).
Push-Location -LiteralPath $root
try {
    if ([string]::IsNullOrWhiteSpace($env:WORDCOUNT_DATABASE_URL)) {
        if (Test-Path -LiteralPath $envScript -PathType Leaf) {
            . $envScript
        }
    }
    if ([string]::IsNullOrWhiteSpace($env:WORDCOUNT_DATABASE_URL)) {
        throw 'WORDCOUNT_DATABASE_URL is not set. Configure env.ps1 first.'
    }

    Write-Host "Starting server (listen=$Listen, log-level=$LogLevel)..."
    Write-Host "Log file: $logFile"

    # Normal Go slog messages go to stderr, not only errors.
    $ErrorActionPreference = 'Continue'
    $PSNativeCommandUseErrorActionPreference = $false
    try {
        & $serverExe -listen $Listen -log-level $LogLevel 2>&1 |
            ForEach-Object { $_.ToString() } |
            Tee-Object -FilePath $logFile -Append -ErrorAction Stop
        $exitCode = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = 'Stop'
    }

    if ($exitCode -ne 0) {
        throw "Server exited with code $exitCode. See $logFile."
    }
} finally {
    Pop-Location
}
