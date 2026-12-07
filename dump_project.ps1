$outputFile = "project_dump.txt"

$textExtensions = @(
    ".go",
    ".mod",
    ".sum",
    ".txt",
    ".sql",
    ".yaml",
    ".yml",
    ".json",
    ".md",
    ".gitignore",
	".server",
	".crawler",
	".ci"
	".dockerignore"
)

$excludeDirs = @(
    ".git",
    ".idea",
    "vendor"
)

$excludeFiles = @(
    $outputFile,
    "WordCounter.exe",
    "allWords.txt"
)

if (Test-Path $outputFile) {
    Remove-Item $outputFile
}

Get-ChildItem -Path "." -Recurse -File |
    Where-Object {
        $file = $_

        foreach ($dir in $excludeDirs) {
            if ($file.FullName -match "\\$([regex]::Escape($dir))\\") {
                return $false
            }
        }

        if ($excludeFiles -contains $file.Name) {
            return $false
        }

        if ($file.Name -eq ".gitignore") {
            return $true
        }

        return $textExtensions -contains $file.Extension
    } |
    Sort-Object FullName |
    ForEach-Object {
        $relativePath = Resolve-Path -Relative $_.FullName

        Add-Content -Path $outputFile -Value "${relativePath}:"
        Add-Content -Path $outputFile -Value ""

        Get-Content -Path $_.FullName -Raw |
            Add-Content -Path $outputFile

        Add-Content -Path $outputFile -Value ""
        Add-Content -Path $outputFile -Value ("=" * 80)
        Add-Content -Path $outputFile -Value ""
    }

Write-Host "Created $outputFile"