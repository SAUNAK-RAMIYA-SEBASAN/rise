# Rebuilds and tests the project whenever a Go file changes. Stop with Ctrl+C.
$ErrorActionPreference = 'Continue'
Set-Location (Split-Path $PSScriptRoot)
$last = ''
while ($true) {
    $now = (Get-ChildItem -Recurse -File -Include *.go, go.mod |
        Where-Object { $_.FullName -notlike '*\.agents\*' } |
        ForEach-Object { "$($_.FullName)|$($_.LastWriteTimeUtc.Ticks)" }) -join "`n"
    if ($now -ne $last) {
        $last = $now
        Write-Host "`n==== $(Get-Date -Format HH:mm:ss) checking"
        go vet ./...
        $ok = $LASTEXITCODE -eq 0
        go test ./...
        $ok = $ok -and $LASTEXITCODE -eq 0
        if ($ok) { Write-Host 'WATCH: GREEN' -ForegroundColor Green }
        else { Write-Host 'WATCH: RED' -ForegroundColor Red }
    }
    Start-Sleep -Seconds 3
}
