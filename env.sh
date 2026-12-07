#!/usr/bin/env bash

# Source this script to load .env.local into the current shell.
# Do not execute .env.local as Bash code.
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    printf 'Usage: source env.sh\n' >&2
    exit 1
fi

_wordcount_load_env() {
    local _wc_file _wc_line _wc_name _wc_value _wc_number=0
    _wc_file="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/.env.local" || return 1

    if [[ ! -f $_wc_file || ! -r $_wc_file ]]; then
        printf 'Cannot read %s\n' "$_wc_file" >&2
        return 1
    fi

    while IFS= read -r _wc_line || [[ -n $_wc_line ]]; do
        _wc_number=$((_wc_number + 1))

        # Support UTF-8 BOM and Windows CRLF files.
        if [[ $_wc_number == 1 ]]; then
            _wc_line=${_wc_line#$'\xEF\xBB\xBF'}
        fi

        # Ignore empty lines and comments.
        [[ $_wc_line =~ ^[[:space:]]*(#|$) ]] && continue

        if [[ $_wc_line != *=* ]]; then
            printf 'Invalid environment declaration at line %s\n' "$_wc_number" >&2
            return 1
        fi

        # Split on the first "=" only.
        _wc_name=${_wc_line%%=*}
        _wc_value=${_wc_line#*=}

        # Trim leading and trailing whitespace, as env.ps1 does.
        _wc_name="${_wc_name#"${_wc_name%%[![:space:]]*}"}"
        _wc_name="${_wc_name%"${_wc_name##*[![:space:]]}"}"
        _wc_value="${_wc_value#"${_wc_value%%[![:space:]]*}"}"
        _wc_value="${_wc_value%"${_wc_value##*[![:space:]]}"}"

        if [[ ! $_wc_name =~ ^[a-zA-Z_][a-zA-Z0-9_]*$ || $_wc_name == _wc_* ]]; then
            printf 'Invalid variable name at line %s\n' "$_wc_number" >&2
            return 1
        fi

        # Export the literal value, without eval or command substitution.
        export "$_wc_name=$_wc_value" || return 1
    done < "$_wc_file"

    printf 'WordCount environment loaded\n'
}

if _wordcount_load_env; then
    unset -f _wordcount_load_env
else
    unset -f _wordcount_load_env
    return 1
fi
