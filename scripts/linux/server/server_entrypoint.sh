#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /app
ip=${WORDCOUNT_SERVER_IP:?Set WORDCOUNT_SERVER_IP}
[[ $ip =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || { echo 'Expected an IPv4 address.' >&2; exit 1; }
IFS=. read -r -a octets <<< "$ip"
for octet in "${octets[@]}"; do
    (( 10#$octet <= 255 )) || { echo 'Invalid IPv4 address.' >&2; exit 1; }
done
cert=certs/server.crt
key=certs/server.key
if [[ ! -e $cert && ! -e $key ]]; then
    stage=$(mktemp -d certs/.new.XXXXXX)
    trap 'rm -rf -- "$stage"' EXIT
    san='DNS:localhost,IP:127.0.0.1'
    if [[ $ip != 127.0.0.1 ]]; then san+=",IP:$ip"; fi
    openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 365 \
        -subj '/CN=WordCount' -addext "subjectAltName=$san" \
        -keyout "$stage/server.key" -out "$stage/server.crt"
    mv "$stage/server.key" "$key"
    mv "$stage/server.crt" "$cert"
    rmdir "$stage"
    trap - EXIT
fi
[[ -s $cert && -s $key ]] || { echo 'Incomplete TLS pair. Restore it from backup.' >&2; exit 1; }
openssl verify -CAfile "$cert" -verify_ip "$ip" "$cert" >/dev/null
exec ./bin/linux-amd64/server "$@"
