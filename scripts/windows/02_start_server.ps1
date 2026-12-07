[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [ValidatePattern('\A[a-zA-Z0-9][a-zA-Z0-9.-]*\z')]
    [string]$ServerAddress
)

$ErrorActionPreference = 'Stop'
$starter = @'
set -euo pipefail

root=/opt/wordcount
start_script="$root/current/start_server.sh"
if [[ ! -x $start_script ]]; then
    echo "Missing or non-executable $start_script. Run 01_create_server.ps1 first." >&2
    exit 1
fi

"$start_script"

compose=(docker compose --env-file "$root/.env.local" -f "$root/current/compose.yaml")

# Compose waits for db's healthcheck. Check that the gRPC port is listening too.
for attempt in {1..15}; do
    if "${compose[@]}" exec -T server timeout 2 bash -c ': > /dev/tcp/127.0.0.1/50051' >/dev/null 2>&1; then
        "${compose[@]}" ps db server
        exit 0
    fi
    sleep 1
done

echo 'The gRPC server did not start listening on port 50051.' >&2
"${compose[@]}" ps --all db server
exit 1
'@

# Send ASCII base64 so Windows PowerShell line endings cannot alter the shell script.
$payload = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($starter.Replace("`r`n", "`n")))
$sshOptions = @(
    '-T'
    '-o', 'PreferredAuthentications=keyboard-interactive,password'
    '-o', 'PubkeyAuthentication=no'
    '-o', 'ConnectTimeout=15'
)
& ssh.exe @sshOptions "root@$ServerAddress" "echo '$payload' | base64 -d | bash -se"
exit $LASTEXITCODE
