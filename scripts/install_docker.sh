#!/usr/bin/env bash
set -euo pipefail

image=ghcr.io/petrovkirill00/wordcount-crawler:dev
[[ $EUID -eq 0 ]] || { echo 'Run as root.' >&2; exit 1; }
[[ $(uname -m) == x86_64 ]] || { echo 'The published image requires Linux amd64.' >&2; exit 1; }

# The four deployment files live next to this script, normally in /root.
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }
base=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
[[ $(stat -c '%u:%a' -- "$base") == 0:700 ]] || fail "Deployment directory $base must be owned by root and have mode 700."
shopt -s nullglob
tokens=("$base"/crawler-*.token)
(( ${#tokens[@]} == 1 )) || fail "Expected exactly one crawler-XXX.token in $base; found ${#tokens[@]}."
token=${tokens[0]}
id=$(basename -- "$token" .token)
[[ $id =~ ^crawler-[0-9]{3}$ ]] || fail "Invalid crawler ID: $id"
cert="$base/server.crt"
[[ -f $cert && -s $cert && ! -L $cert ]] || fail 'Missing or invalid server.crt.'
[[ -f $token && -s $token && ! -L $token ]] || fail 'Missing or invalid token file.'
[[ $(tr -d '\r\n' < "$token") =~ ^[0-9a-f]{64}$ ]] || fail 'Invalid token format.'
[[ -f $base/run_crawler.sh && ! -L $base/run_crawler.sh ]] || fail 'Missing or invalid run_crawler.sh.'

# Coordinate with run_crawler.sh so setup and launch cannot overlap.
exec 9>"$base/.wordcount-run.lock"
flock -n 9 || fail 'Another setup or launch invocation is active.'

if ! command -v docker >/dev/null 2>&1; then
    . /etc/os-release
    case "$ID" in
        debian) suite=${VERSION_CODENAME:-} ;;
        ubuntu) suite=${UBUNTU_CODENAME:-${VERSION_CODENAME:-}} ;;
        *) echo "Unsupported distribution: $ID. Install Docker Engine manually." >&2; exit 1 ;;
    esac
    [[ -n $suite ]] || { echo 'Missing distribution codename.' >&2; exit 1; }
    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install -y ca-certificates curl
    install -m 0755 -d /etc/apt/keyrings
    curl -fsSL "https://download.docker.com/linux/$ID/gpg" -o /etc/apt/keyrings/docker.asc
    chmod a+r /etc/apt/keyrings/docker.asc
    cat > /etc/apt/sources.list.d/docker.sources <<SOURCES
Types: deb
URIs: https://download.docker.com/linux/$ID
Suites: $suite
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
SOURCES
    apt-get update
    apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
else
    echo 'Docker CLI is already installed.'
fi

systemctl enable --now docker
docker info >/dev/null
# Do not change files while the named crawler is running.
if docker container inspect "$id" >/dev/null 2>&1; then
    status=$(docker container inspect --format '{{.State.Status}}' "$id")
    case "$status" in
        exited|created|dead) ;;
        *) fail "Container $id is $status. Stop it before running setup." ;;
    esac
fi

# Standard rootful Docker Engine, without user namespace remapping.
chmod 644 "$cert"
chown 65532:65532 "$token"
chmod 600 "$token"
chmod 700 "$base/install_docker.sh" "$base/run_crawler.sh"
printf 'File permissions configured for %s.\n' "$id"
docker pull "$image"
docker version
printf '\nReady. Run: bash /root/run_crawler.sh [duration]\n'
