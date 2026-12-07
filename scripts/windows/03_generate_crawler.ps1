[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [ValidatePattern('\A[a-zA-Z0-9][a-zA-Z0-9.-]*\z')]
    [string]$ServerAddress,

    [Parameter(Mandatory, Position = 1)]
    [ValidatePattern('\Acrawler-[0-9]{3}\z')]
    [string]$CrawlerId
)

$ErrorActionPreference = 'Stop'
$sshOptions = @(
    '-T'
    '-o', 'PreferredAuthentications=keyboard-interactive,password'
    '-o', 'PubkeyAuthentication=no'
    '-o', 'ConnectTimeout=15'
)

$command = "docker exec wordcount-server-1 /app/scripts/generate_crawler.sh '$CrawlerId'"
& ssh.exe @sshOptions "root@$ServerAddress" $command
exit $LASTEXITCODE