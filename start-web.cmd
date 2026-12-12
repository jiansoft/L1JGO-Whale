@echo off
setlocal
cd /d "%~dp0" || exit /b 1
chcp 65001 >nul
rem 要顯示道具圖示：設定 L1JGO_CLIENT_DIR，或加參數 -client-dir "客戶端目錄"
go run ./cmd/l1jgo-web %*
if errorlevel 1 pause
