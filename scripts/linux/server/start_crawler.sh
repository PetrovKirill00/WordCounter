#!/usr/bin/env bash
set -euo pipefail

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

id=${1:-}
host=${2:-}
[[ $# == 2 && $id =~ ^crawler-[0-9]{3}$ && $host =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]*$ ]] ||
    fail 'Usage: start_crawler.sh crawler-XXX CRAWLER_VDS_IP'

cd /app
token="tokens/$id.token"
hash="token_hashes/$id.sha256"
cert=certs/server.crt
[[ -s $token && -s $hash && -s $cert ]] || fail 'Missing credentials or certificate.'
value=$(cat -- "$token")
[[ $value =~ ^[0-9a-f]{64}$ ]] || fail "Invalid token for $id."
actual=$(printf '%s' "$value" | sha256sum | cut -d ' ' -f1)
[[ $actual == "$(cat -- "$hash")" ]] || fail "Token hash mismatch for $id."

target="root@$host"
control_dir=$(mktemp -d /tmp/wordcount-ssh.XXXXXXXX)
socket="$control_dir/control"
session_options=(-o "ControlPath=$socket" -o ControlMaster=no -o BatchMode=yes)
stage=

cleanup() {
    if [[ -n $stage ]]; then
        ssh -T "${session_options[@]}" "$target" "rm -rf -- '$stage'" >/dev/null 2>&1 || true
    fi
    ssh -S "$socket" -O exit "$target" >/dev/null 2>&1 || true
    rm -rf -- "$control_dir"
}
trap cleanup EXIT

# SSH commands and SCP reuse this authenticated connection.
ssh -fNT -o ControlMaster=yes -o ControlPersist=no -o "ControlPath=$socket" "$target"
remote_stage=$(ssh -T "${session_options[@]}" "$target" 'bash -se' <<'REMOTE'
umask 077
install -d -m 0700 /root/wordcount
mktemp -d /root/wordcount/.crawler.XXXXXXXX
REMOTE
)
[[ $remote_stage =~ ^/root/wordcount/\.crawler\.[a-zA-Z0-9]{8}$ ]] || fail 'Unexpected remote staging path.'
stage=$remote_stage

scp "${session_options[@]}" "$token" "$cert" "$target:$stage/"

ssh -T "${session_options[@]}" "$target" "bash -se -- '$id' '$stage'" <<'REMOTE'
set -euo pipefail
id=$1
stage=$2
destination="/root/wordcount/$id"
repository=ghcr.io/petrovkirill00/wordcount-crawler
image="$repository:dev"
files=$stage

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

# Serialize Docker installation and container creation on this VDS.
umask 077
exec 9>/root/wordcount/.start-crawler.lock
flock 9

if [[ -e $destination || -L $destination ]]; then
    [[ -d $destination && ! -L $destination ]] || {
        printf 'Invalid credential directory: %s\n' "$destination" >&2
        exit 1
    }
    for name in "$id.token" server.crt; do
        if [[ ! -f $destination/$name || -L $destination/$name ]] ||
            ! cmp -s -- "$stage/$name" "$destination/$name"; then
            printf 'Existing credentials differ or are incomplete in %s.\n' "$destination" >&2
            exit 1
        fi
    done
    files=$destination
fi

if ! command -v docker >/dev/null || ! command -v dockerd >/dev/null; then
    . /etc/os-release
    case "${ID:-}" in
        debian|ubuntu) ;;
        *) fail "Automatic Docker installation requires Debian or Ubuntu. Found: ${PRETTY_NAME:-unknown}." ;;
    esac

    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    packages=(docker.io ca-certificates)
    if apt-cache show docker-cli >/dev/null 2>&1; then
        packages+=(docker-cli)
    fi
    apt-get install -y --no-remove "${packages[@]}"
    systemctl enable --now docker
fi

unset DOCKER_CONTEXT
export DOCKER_HOST=unix:///var/run/docker.sock
if ! docker info >/dev/null 2>&1; then
    systemctl start docker
    docker info >/dev/null
fi

container=$(docker container ls --all --filter "name=^/$id$" --no-trunc --format '{{.ID}}')
state=
container_image=
if [[ -n $container ]]; then
    details=$(docker container inspect --format '{{.State.Status}} {{.Image}} {{.Config.Image}}' "$container")
    read -r state container_image image_ref <<< "$details"
    case "$image_ref" in
        "$repository":*|"$repository"@sha256:*) ;;
        *) fail "The name $id is already used by a different image: $image_ref." ;;
    esac

    case "$state" in
        running|restarting)
            printf 'Crawler %s is already %s.\n' "$id" "$state"
            exit 0
            ;;
        paused)
            docker unpause "$id" >/dev/null
            printf 'Crawler %s resumed.\n' "$id"
            exit 0
            ;;
        created|exited|dead) ;;
        *) fail "Crawler $id cannot be started while its state is $state." ;;
    esac
fi

docker pull "$image"
latest_image=$(docker image inspect --format '{{.Id}}' "$image")

chmod 0600 "$files/$id.token"
chown 65532:65532 "$files/$id.token"
chmod 0644 "$files/server.crt"

if [[ $files == "$stage" ]]; then
    mv -T --no-clobber -- "$stage" "$destination"
    if [[ -d $stage ]]; then
        printf 'Credential directory was created concurrently. Run the command again.\n' >&2
        exit 1
    fi
fi

if [[ $container_image == "$latest_image" && $state != dead ]]; then
    docker start "$id" >/dev/null
else
    if [[ -n $container ]]; then
        previous="$id-old-${container:0:12}"
        docker rename "$id" "$previous"
        printf 'Previous container saved as %s.\n' "$previous"
    fi

    docker run -d --name "$id" \
        --mount "type=bind,source=$destination/server.crt,target=/app/credentials/server.crt,readonly" \
        --mount "type=bind,source=$destination/$id.token,target=/app/credentials/$id.token,readonly" \
		--log-driver json-file \
		--log-opt max-size=10m \
		--log-opt max-file=3 \
        "$image" >/dev/null
fi

sleep 1
if [[ $(docker container inspect --format '{{.State.Running}}' "$id") != true ]]; then
    docker logs --tail 20 "$id" >&2
    fail "Crawler $id stopped during launch."
fi
printf 'Crawler %s is running. Logs: docker logs -f %s\n' "$id" "$id"
REMOTE
