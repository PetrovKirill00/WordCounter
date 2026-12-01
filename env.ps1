$envFile = Join-Path $PSScriptRoot ".env.local"

foreach ($line in Get-Content -LiteralPath $envFile -ErrorAction Stop) {
    if ($line -match '^\s*(#|$)') {
        continue
    }

    $parts = $line -split '=', 2

    if ($parts.Count -ne 2) {
        throw "Invalid environment variable declaration"
    }

    $name = $parts[0].Trim()
    $value = $parts[1].Trim()

    [System.Environment]::SetEnvironmentVariable(
        $name,
        $value,
        "Process"
    )
}

Write-Host "WordCount environment loaded" -ForegroundColor Green