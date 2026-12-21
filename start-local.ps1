$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$env:L1JGO_CONFIG = Join-Path $PSScriptRoot "config\server.local.toml"

# 一律先編譯再執行，避免執行到過期的 exe
go build -o l1jgo.exe ./cmd/l1jgo
if ($LASTEXITCODE -ne 0) {
    Read-Host "編譯失敗，按 Enter 結束"
    exit $LASTEXITCODE
}

& (Join-Path $PSScriptRoot "l1jgo.exe") @args
if ($LASTEXITCODE -ne 0) {
    Read-Host "伺服器異常結束 (exit $LASTEXITCODE)，按 Enter 結束"
    exit $LASTEXITCODE
}
