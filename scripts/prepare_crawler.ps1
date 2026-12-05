[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[0-9]{1,3}(\.[0-9]{1,3}){3}$')]
    [string]$VdsIp,
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^crawler-[0-9]{3}$')]
    [string]$CrawlerId
)
$ErrorActionPreference = 'Stop'
if (@($VdsIp.Split('.') | Where-Object { [int]$_ -gt 255 }).Count -gt 0) {
    throw 'Invalid IPv4 address.'
}
$project = Split-Path -Parent $PSScriptRoot
$cert = Join-Path $project 'certs/server.crt'
$token = Join-Path $project "tokens/$CrawlerId.token"
$generator = Join-Path $PSScriptRoot 'new_crawler_token.ps1'
$installer = Join-Path $PSScriptRoot 'install_docker.sh'
$runner = Join-Path $PSScriptRoot 'run_crawler.sh'
$target = "root@$VdsIp"
foreach ($file in @($cert, $generator, $installer, $runner)) {
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
        throw "Missing file: $file"
    }
}
Get-Command scp -ErrorAction Stop | Out-Null

# Create or verify the local credential pair; never print the token.
& $generator -CrawlerId $CrawlerId

# Stage the four files locally, normalizing shell scripts to LF and the token to ASCII.
# This also avoids Windows drive-letter paths in scp arguments.
$stage = Join-Path ([System.IO.Path]::GetTempPath()) ("wordcount-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
try {
    Copy-Item -LiteralPath $cert -Destination (Join-Path $stage 'server.crt')
    $tokenText = [System.IO.File]::ReadAllText($token).Trim()
    [System.IO.File]::WriteAllText((Join-Path $stage "$CrawlerId.token"), $tokenText + "`n", [System.Text.Encoding]::ASCII)
    $utf8 = New-Object System.Text.UTF8Encoding($false)
    foreach ($script in @($installer, $runner)) {
        $text = [System.IO.File]::ReadAllText($script).Replace("`r`n", "`n").Replace("`r", "`n")
        [System.IO.File]::WriteAllText((Join-Path $stage (Split-Path -Leaf $script)), $text, $utf8)
    }
    # New VDS only, or an existing VDS with its crawler stopped.
    # /root must already be private (root-owned, mode 700).
    # Remote checks and permissions are handled by install_docker.sh.
    Push-Location $stage
    try {
        & scp server.crt "$CrawlerId.token" install_docker.sh run_crawler.sh "${target}:/root/"
        if ($LASTEXITCODE -ne 0) { throw 'SCP failed. Retry with the same crawler ID.' }
    } finally { Pop-Location }

} finally {
    Remove-Item -LiteralPath $stage -Recurse -Force
}
Write-Host "Prepared $CrawlerId on $VdsIp. Next:"
Write-Host "ssh $target"
Write-Host 'bash /root/install_docker.sh'
Write-Host 'bash /root/run_crawler.sh'
