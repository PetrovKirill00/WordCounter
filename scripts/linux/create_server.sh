#!/usr/bin/env bash
set -euo pipefail

if (( $# != 1 )); then
    printf 'Usage: %s <VDS IPv4 address>\n' "${0##*/}" >&2
    exit 2
fi

server_address=$1
if [[ ! $server_address =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]*$ ]]; then
    printf 'Invalid server address: %s\n' "$server_address" >&2
    exit 2
fi

exec ssh -T \
    -o PreferredAuthentications=keyboard-interactive,password \
    -o PubkeyAuthentication=no \
    -o ConnectTimeout=15 \
    "root@$server_address" "bash -se -- '$server_address'" <<'REMOTE'
set -euo pipefail
address=$1

. /etc/os-release
if [[ $ID != debian || ${VERSION_ID:-} != 13 ]]; then
    printf 'Expected Debian 13, found %s\n' "${PRETTY_NAME:-$ID}" >&2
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
    rm -f -- "$key"
    trap - EXIT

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
local_image=wordcount-server:local
deploy_root=/opt/wordcount
deploy_dir="$deploy_root/current"

docker pull --platform linux/amd64 "$image"
docker tag "$image" "$local_image"
install -d -m 0700 "$deploy_root" "$deploy_dir"

container_id=$(docker create "$local_image")
trap 'docker rm "$container_id" >/dev/null' EXIT
docker cp "$container_id:/app/deploy/." "$deploy_dir/"
chmod 700 "$deploy_dir/start_server.sh"
printf '%s\n' "$address" > "$deploy_root/server-address"
chmod 600 "$deploy_root/server-address"
REMOTE
