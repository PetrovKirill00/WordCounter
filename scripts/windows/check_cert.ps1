[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [ValidatePattern('\A[a-zA-Z0-9][a-zA-Z0-9.-]*\z')]
    [string]$ServerAddress
)

$ErrorActionPreference = 'Stop'
$check = @'
set -euo pipefail

cert=/app/certs/server.crt
key=/app/certs/server.key
missing=0

for file in "$cert" "$key"; do
    if [[ ! -f "$file" || ! -s "$file" ]]; then
        printf 'Missing or empty file: %s\n' "$file" >&2
        missing=1
    fi
done

if (( missing )); then
    exit 1
fi

openssl x509 -in "$cert" -noout -dates
'@

# Send ASCII base64 so Windows line endings cannot alter the shell script.
$payload = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($check.Replace("`r`n", "`n")))
$sshOptions = @(
    '-T'
    '-o', 'PreferredAuthentications=keyboard-interactive,password'
    '-o', 'PubkeyAuthentication=no'
    '-o', 'ConnectTimeout=15'
)
$command = "echo '$payload' | base64 -d | docker exec -i wordcount-server-1 bash -se"
& ssh.exe @sshOptions "root@$ServerAddress" $command
exit $LASTEXITCODE
