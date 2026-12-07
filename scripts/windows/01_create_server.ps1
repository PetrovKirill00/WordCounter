[CmdletBinding()]
param(
    [Parameter(Mandatory, Position=0)]
    [ValidatePattern('^[a-zA-Z0-9][a-zA-Z0-9.-]*$')]
    [string]$ServerAddress
)
$ErrorActionPreference = 'Stop'
$installer = @'
address="$1"
set -euo pipefail
. /etc/os-release
if [[ $ID != debian || ${VERSION_ID:-} != 13 ]]; then
    echo "Expected Debian 13, found $PRETTY_NAME" >&2
    exit 1
fi

if ! command -v dockerd >/dev/null || ! docker compose version >/dev/null 2>&1; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install -y ca-certificates curl
    install -d -m 0755 /etc/apt/keyrings
    key=$(mktemp)
    trap 'rm -f -- "$key"' EXIT
    curl -fsSL https://download.docker.com/linux/debian/gpg -o "$key"
    install -m 0644 "$key" /etc/apt/keyrings/docker.asc
    cat > /etc/apt/sources.list.d/docker.sources <<'REPO'
Types: deb
URIs: https://download.docker.com/linux/debian
Suites: trixie
Components: stable
Signed-By: /etc/apt/keyrings/docker.asc
REPO
    apt-get update
    apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi

systemctl enable --now docker
docker version --format 'Docker Engine {{.Server.Version}}'
docker compose version
image=ghcr.io/petrovkirill00/wordcount-server:dev
docker pull --platform linux/amd64 "$image"
docker tag "$image" wordcount-server:local
install -d -m 700 /opt/wordcount /opt/wordcount/current
cid=$(docker create wordcount-server:local)
trap 'docker rm "$cid" >/dev/null' EXIT
docker cp "$cid:/app/deploy/." /opt/wordcount/current/
chmod 700 /opt/wordcount/current/start_server.sh
printf '%s\n' "$address" > /opt/wordcount/server-address
chmod 600 /opt/wordcount/server-address
'@
# Send ASCII base64 so Windows PowerShell line endings cannot alter the shell script.
$payload = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($installer.Replace("`r`n", "`n")))
& ssh.exe -T -o PreferredAuthentications=keyboard-interactive,password -o PubkeyAuthentication=no -o ConnectTimeout=15 "root@$ServerAddress" "echo '$payload' | base64 -d | bash -se -- '$ServerAddress'"
exit $LASTEXITCODE
