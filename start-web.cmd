@echo off
setlocal
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
rem 要顯示道具圖示：設定 L1JGO_CLIENT_DIR，或加參數 -client-dir "客戶端目錄"
if not exist "%~dp0l1jgo-web.exe" (
    go build -o l1jgo-web.exe ./cmd/l1jgo-web
    if errorlevel 1 (
        pause
        exit /b 1
    )
)
"%~dp0l1jgo-web.exe" %*
if errorlevel 1 pause
