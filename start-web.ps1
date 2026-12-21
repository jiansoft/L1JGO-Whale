$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

# 要顯示道具圖示：設定 L1JGO_CLIENT_DIR，或加參數 -client-dir "客戶端目錄"
# 一律先編譯再執行，避免執行到過期的 exe
go build -o l1jgo-web.exe ./cmd/l1jgo-web
if ($LASTEXITCODE -ne 0) {
    Read-Host "編譯失敗，按 Enter 結束"
    exit $LASTEXITCODE
}

& (Join-Path $PSScriptRoot "l1jgo-web.exe") @args
if ($LASTEXITCODE -ne 0) {
    Read-Host "Web 伺服器異常結束 (exit $LASTEXITCODE)，按 Enter 結束"
    exit $LASTEXITCODE
}
