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
if ! command -v docker >/dev/null; then
    echo 'Install Docker on the crawler VDS first.' >&2
    exit 1
fi
docker info >/dev/null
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
files=$stage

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

chmod 0600 "$files/$id.token"
chown 65532:65532 "$files/$id.token"
chmod 0644 "$files/server.crt"
docker pull ghcr.io/petrovkirill00/wordcount-crawler:dev

if [[ $files == "$stage" ]]; then
    mv -T --no-clobber -- "$stage" "$destination"
    if [[ -d $stage ]]; then
        printf 'Credential directory was created concurrently. Run the command again.\n' >&2
        exit 1
    fi
fi
REMOTE

printf 'Crawler image downloaded and credentials ready at %s:/root/wordcount/%s\n' "$host" "$id"
