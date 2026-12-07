#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /app
id=${1:-}
[[ $id =~ ^crawler-[0-9]{3}$ && $# == 1 ]] || { echo 'Usage: generate_crawler.sh crawler-XXX' >&2; exit 1; }
exec 9>tokens/.generate.lock
flock 9
token="tokens/$id.token"
hash="token_hashes/$id.sha256"
if [[ ! -e $token && ! -e $hash ]]; then
    output=$(./bin/linux-amd64/gentoken -id "$id")
    value=$(printf '%s\n' "$output" | sed -n 's/^Token: //p')
    [[ $value =~ ^[0-9a-f]{64}$ ]] || { echo 'Unexpected gentoken output; inspect registration' >&2; exit 1; }
    (set -o noclobber; printf '%s\n' "$value" > "$token")
fi
[[ -f $token && -f $hash ]] || { echo 'Incomplete credential pair; restore from backup' >&2; exit 1; }
value=$(cat "$token")
[[ $value =~ ^[0-9a-f]{64}$ ]] || exit 1
actual=$(printf '%s' "$value" | sha256sum | cut -d ' ' -f1)
[[ $actual == "$(cat "$hash")" ]] || { echo 'Hash mismatch' >&2; exit 1; }
printf 'Credential pair ready: %s\n' "$id"
