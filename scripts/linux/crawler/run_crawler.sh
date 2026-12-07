#!/usr/bin/env bash
set -euo pipefail

fail() {
    printf 'Crawler startup failed: %s\n' "$*" >&2
    exit 1
}

# Keep launches that use the original explicit CLI, including help.
for argument in "$@"; do
    case "$argument" in
        -token-file|--token-file|-token-file=*|--token-file=*|-h|--h|-help|--help)
            exec /app/crawler "$@"
            ;;
        --)
            break
            ;;
    esac
done

credentials=/app/credentials
cert="$credentials/server.crt"
[[ -f "$cert" && -r "$cert" && -s "$cert" ]] || fail "Missing, unreadable or empty certificate: $cert"

shopt -s nullglob
tokens=("$credentials"/crawler-[0-9][0-9][0-9].token)
(( ${#tokens[@]} == 1 )) || fail "Expected one crawler-XXX.token in $credentials. Found ${#tokens[@]}."
token=${tokens[0]}
[[ -f "$token" && -r "$token" && -s "$token" ]] || fail "Unreadable or empty token file: $token"
id=${token##*/}
id=${id%.token}

if ! subject_alt_name=$(openssl x509 -in "$cert" -noout -ext subjectAltName); then
    fail "Could not read the certificate at $cert."
fi

# The WordCount server certificate lists loopback and its deployment IPv4 address.
mapfile -t server_addresses < <(
    printf '%s\n' "$subject_alt_name" |
        tr ',' '\n' |
        sed -nE 's/^[[:space:]]*IP Address:([0-9]{1,3}(\.[0-9]{1,3}){3})[[:space:]]*$/\1/p' |
        sed -E '/^127\./d; /^0\.0\.0\.0$/d' |
        sort -u
)

(( ${#server_addresses[@]} == 1 )) ||
    fail "Expected one non-loopback IPv4 address in the certificate SAN. Found ${#server_addresses[@]}."

exec /app/crawler \
    -id "$id" \
    -server "${server_addresses[0]}:50051" \
    -tls-cert "$cert" \
    -token-file "$token" \
    "$@"
