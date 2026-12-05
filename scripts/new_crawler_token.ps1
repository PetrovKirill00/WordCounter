[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^crawler-[0-9]{3}$')]
    [string]$CrawlerId
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$tokenFile = Join-Path $root "tokens/$CrawlerId.token"
$hashFile = Join-Path $root "token_hashes/$CrawlerId.sha256"
Push-Location $root
try {
    $hasToken = Test-Path -LiteralPath $tokenFile -PathType Leaf
    $hasHash = Test-Path -LiteralPath $hashFile -PathType Leaf
    if ($hasToken -xor $hasHash) {
        throw 'Only one credential file exists. Restore the matching pair manually; no token was overwritten.'
    }
    if (-not $hasToken) {
        New-Item -ItemType Directory -Force -Path (Join-Path $root 'tokens') | Out-Null
        # gentoken registers the hash and prints the token once. Capture stdout privately.
        $generatorExe = Join-Path $root 'bin/windows-amd64/gentoken.exe'
        if (-not (Test-Path -LiteralPath $generatorExe -PathType Leaf)) {
            throw 'gentoken.exe is missing. Run scripts/build.ps1 first.'
        }
        $output = & $generatorExe -id $CrawlerId
        if ($LASTEXITCODE -ne 0) { throw 'gentoken failed; check the local registration.' }
        $tokenLines = @($output | Where-Object { $_ -cmatch '^Token: [0-9a-f]{64}$' })
        if ($tokenLines.Count -ne 1) { throw 'Unexpected gentoken output. Check token registration before retrying.' }
        $token = $tokenLines[0].Substring(7)
        # CreateNew refuses to overwrite an existing token. ASCII avoids a UTF-8 BOM.
        $stream = [System.IO.File]::Open($tokenFile, [System.IO.FileMode]::CreateNew)
        try {
            $bytes = [System.Text.Encoding]::ASCII.GetBytes($token + "`n")
            $stream.Write($bytes, 0, $bytes.Length)
        } finally { $stream.Dispose() }
    }
    # Verify a new or existing pair without printing either secret or hash.
    $token = [System.IO.File]::ReadAllText($tokenFile).Trim()
    if ($token -cnotmatch '^[0-9a-f]{64}$') { throw 'Invalid token format.' }
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        $digest = [BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::ASCII.GetBytes($token))).Replace('-', '').ToLowerInvariant()
    } finally { $sha.Dispose() }
    $expected = [System.IO.File]::ReadAllText($hashFile).Trim()
    if ($digest -cne $expected) { throw 'Token does not match registered hash. No files were overwritten.' }
    Write-Host "Credential pair verified: $CrawlerId"
} finally { Pop-Location }
