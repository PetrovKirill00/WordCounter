[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [ValidatePattern('\A[a-zA-Z0-9][a-zA-Z0-9.-]*\z')]
    [string]$ServerAddress
)

$ErrorActionPreference = 'Stop'
$listCredentials = @'
set -euo pipefail
cd /app
umask 077

for directory in tokens token_hashes; do
    if [[ ! -d "$directory" || ! -r "$directory" || ! -x "$directory" ]]; then
        printf 'Credential directory unavailable: /app/%s\n' "$directory" >&2
        exit 1
    fi
done

# Use the generator's lock so a credential being created is not reported as incomplete.
exec 9>>tokens/.generate.lock
if ! flock -s -w 10 9; then
    printf 'Could not acquire the credential lock. Try again after generation finishes.\n' >&2
    exit 1
fi

shopt -s nullglob
found=0
incomplete=0

for token_file in tokens/*.token; do
    [[ -f "$token_file" ]] || continue
    id=${token_file##*/}
    id=${id%.token}
    found=1

    if [[ -f "token_hashes/$id.sha256" ]]; then
        printf '%q\tOK (token + hash)\n' "$id"
    else
        printf '%q\tTOKEN WITHOUT HASH\n' "$id"
        incomplete=1
    fi
done

for hash_file in token_hashes/*.sha256; do
    [[ -f "$hash_file" ]] || continue
    id=${hash_file##*/}
    id=${id%.sha256}

    if [[ ! -f "tokens/$id.token" ]]; then
        printf '%q\tHASH WITHOUT TOKEN\n' "$id"
        found=1
        incomplete=1
    fi
done

if (( ! found )); then
    printf 'No crawler credentials found.\n'
fi

exit "$incomplete"
'@

# Send ASCII base64 so Windows line endings cannot alter the shell script.
$payload = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($listCredentials.Replace("`r`n", "`n")))
$sshOptions = @(
    '-T'
    '-o', 'PreferredAuthentications=keyboard-interactive,password'
    '-o', 'PubkeyAuthentication=no'
    '-o', 'ConnectTimeout=15'
)
$command = "echo '$payload' | base64 -d | docker exec -i wordcount-server-1 bash -se"
& ssh.exe @sshOptions "root@$ServerAddress" $command
exit $LASTEXITCODE
