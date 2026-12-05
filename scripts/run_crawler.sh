#!/usr/bin/env bash
set -euo pipefail

fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }
[[ $EUID -eq 0 ]] || fail 'Run as root.'
[[ $# -le 1 ]] || fail 'Usage: run_crawler.sh [duration]'
base=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
[[ $(stat -c '%u:%a' -- "$base") == 0:700 ]] || fail "Deployment directory $base must be owned by root and have mode 700."
duration=${1:-0}
server=${WORDCOUNT_SERVER:-95.84.196.140:50051}
image=ghcr.io/petrovkirill00/wordcount-crawler:dev
# Accept typical Go duration strings, e.g. 30m, 1h30m, 0.5h, or 0.
[[ $duration =~ ^(0|([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+)$ ]] || fail 'Invalid duration. Examples: 30m, 10h, 1h30m, 0.'

# Identify this crawler by the token file next to the script.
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
command -v docker >/dev/null || fail 'Docker is not installed. Run install_docker.sh first.'
docker info >/dev/null || fail 'Docker daemon is unavailable.'

# Prevent concurrent launches of this script on the same host.
exec 9>"$base/.wordcount-run.lock"
flock -n 9 || fail 'Another setup or launch invocation is active.'
status=missing
if docker container inspect "$id" >/dev/null 2>&1; then
    status=$(docker container inspect --format '{{.State.Status}}' "$id")
    case "$status" in
        running|restarting|paused) echo "Container $id already exists ($status); no new container started."; exit 0 ;;
        exited|created|dead) ;;
        *) fail "Unexpected container state: $status" ;;
    esac
fi

# The installer configures the permissions; this script only verifies them.
[[ $(stat -c '%u:%g:%a' -- "$token") == 65532:65532:600 ]] || fail 'Unexpected token ownership or permissions. Run install_docker.sh first.'
[[ $(stat -c '%a' -- "$cert") == 644 ]] || fail 'Unexpected certificate permissions. Run install_docker.sh first.'

# Check TCP before pulling or replacing a previous container.
[[ $server =~ ^([a-zA-Z0-9.-]+):([0-9]{1,5})$ ]] || fail 'WORDCOUNT_SERVER must be host:port.'
host=${BASH_REMATCH[1]}
port=${BASH_REMATCH[2]}
(( 10#$port >= 1 && 10#$port <= 65535 )) || fail 'Invalid server port.'
timeout 5 bash -c 'true > /dev/tcp/$1/$2' _ "$host" "$port" || fail "Cannot connect to $server. Check the central server."

docker pull "$image"

# Preserve logs before removing a stopped container. Never forcibly remove a live one.
if [[ $status != missing ]]; then
    umask 077
    logfile=$(mktemp "$base/${id}-$(date +%F_%H%M%S)-XXXXXX.log")
    docker logs "$id" > "$logfile" 2>&1 || fail "Could not save logs to $logfile; old container retained."
    echo "Previous logs saved: $logfile"
    docker rm "$id" >/dev/null
fi

# Detached mode; no --rm and no automatic restart.
docker run -d --name "$id" \
    --log-driver json-file --log-opt max-size=20m --log-opt max-file=5 \
    --mount "type=bind,source=$cert,target=/app/server.crt,readonly" \
    --mount "type=bind,source=$token,target=/app/crawler.token,readonly" \
    "$image" \
    -id "$id" \
    -server "$server" \
    -tls-cert /app/server.crt \
    -token-file /app/crawler.token \
    -max-pages 0 \
    -max-duration "$duration" \
    -request-delay 5s \
    -log-level info
printf 'Container %s created (duration=%s). Check its logs:\n' "$id" "$duration"
printf 'docker logs -f %s\n' "$id"
