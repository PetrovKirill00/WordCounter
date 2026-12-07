#!/usr/bin/env bash
set -euo pipefail
cd /app
id=${1:-}
host=${2:-}
[[ $# == 2 && $id =~ ^crawler-[0-9]{3}$ && $host =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]*$ ]] || { echo 'Usage: start_crawler.sh crawler-XXX VDS_IP' >&2; exit 1; }
[[ -s tokens/$id.token && -s token_hashes/$id.sha256 && -s certs/server.crt ]] || { echo 'Missing credentials or certificate' >&2; exit 1; }
value=$(cat "tokens/$id.token")
[[ $value =~ ^[0-9a-f]{64}$ ]] || exit 1
actual=$(printf '%s' "$value" | sha256sum | cut -d ' ' -f1)
[[ $actual == "$(cat "token_hashes/$id.sha256")" ]] || exit 1
# Dedicated private staging directory on the crawler host; refuse overwrites.
remote="/root/wordcount/$id"
ssh -t "root@$host" "umask 077; mkdir -p /root/wordcount; mkdir '$remote'"
scp "tokens/$id.token" certs/server.crt "root@$host:$remote/"
ssh -t "root@$host" "chmod 600 '$remote/$id.token'; chmod 644 '$remote/server.crt'"
printf 'Credentials transferred to %s:%s\n' "$host" "$remote"
