[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateNotNullOrEmpty()]
    [string]$Duration = '0',

    [ValidatePattern('^crawler-[0-9]{3}$')]
    [string]$CrawlerId = 'crawler-001'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$crawlerExe = Join-Path $root 'bin/windows-amd64/crawler.exe'
$certFile = Join-Path $root 'certs/server.crt'
$tokenFile = Join-Path $root "tokens/$CrawlerId.token"
$logFile = Join-Path $root 'crawler.log'

if (-not (Test-Path -LiteralPath $crawlerExe -PathType Leaf)) {
    throw 'crawler.exe is missing. Run scripts/build.ps1 first.'
}
if (-not (Test-Path -LiteralPath $certFile -PathType Leaf)) {
    throw 'Missing certs/server.crt.'
}
if (-not (Test-Path -LiteralPath $tokenFile -PathType Leaf)) {
    throw "Token is missing. Run scripts/new_crawler_token.ps1 -CrawlerId $CrawlerId first."
}

Write-Host "Starting $CrawlerId (duration=$Duration)..."
Write-Host "Log file: $logFile"

# Go slog writes normal log messages to stderr. Windows PowerShell 5.1
# must not treat redirected stderr as a terminating error.
$ErrorActionPreference = 'Continue'
$PSNativeCommandUseErrorActionPreference = $false
try {
    & $crawlerExe `
        -id $CrawlerId `
        -server '127.0.0.1:50051' `
        -tls-cert $certFile `
        -token-file $tokenFile `
        -max-pages 0 `
        -max-duration $Duration `
        -request-delay 5s `
        -log-level info 2>&1 |
        ForEach-Object { $_.ToString() } |
        Tee-Object -FilePath $logFile -Append -ErrorAction Stop
    $exitCode = $LASTEXITCODE
} finally {
    $ErrorActionPreference = 'Stop'
}

if ($exitCode -ne 0) {
    throw "Crawler exited with code $exitCode. See $logFile."
}
