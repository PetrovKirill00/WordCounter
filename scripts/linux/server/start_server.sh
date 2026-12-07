#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $EUID == 0 ]] || { echo 'Run as root' >&2; exit 1; }
base=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
root=$(dirname "$base")
env="$root/.env.local"
exec 9>"$root/.start.lock"
flock 9
if [[ ! -f $env ]]; then
    if docker volume inspect wordcount_postgres_data >/dev/null 2>&1; then
        echo 'Database volume exists but .env.local is missing. Restore the original password.' >&2; exit 1
    fi
    ip=$(cat "$root/server-address")
    [[ $ip =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || { echo 'Expected public IPv4 address' >&2; exit 1; }
    IFS=. read -r -a octets <<< "$ip"
    for octet in "${octets[@]}"; do (( 10#$octet <= 255 )) || exit 1; done
    password=$(docker run --rm --entrypoint openssl wordcount-server:local rand -hex 32)
    [[ $password =~ ^[0-9a-f]{64}$ ]] || exit 1
    tmp=$(mktemp "$root/.env.XXXXXX")
    trap 'rm -f -- "$tmp"' EXIT
    printf 'POSTGRES_PASSWORD=%s\nWORDCOUNT_SERVER_IP=%s\nWORDCOUNT_BIND_IP=0.0.0.0\n' "$password" "$ip" > "$tmp"
    mv "$tmp" "$env"
    trap - EXIT
fi
chmod 600 "$env"
docker compose --env-file "$env" -f "$base/compose.yaml" up -d --no-build --wait
