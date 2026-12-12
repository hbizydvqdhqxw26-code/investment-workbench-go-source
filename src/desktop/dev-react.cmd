@echo off
setlocal
REM Keep the Wails development profile separate from the installed profile.
cd /d "%~dp0"
set "GO_STOCK_INSTANCE=guanlan-dev"
set "GOTOOLCHAIN=local"
set "GOWORK=off"
for %%P in ("%~dp0..\..") do set "WB_PROJECT=%%~fP"
set "GO_STOCK_ROOT_DIR=%WB_PROJECT%\scratch\desktop-dev"
set "GUANLAN_MCP_CONFIG_DIR=%GO_STOCK_ROOT_DIR%\mcp"
if not defined WB_SNAPSHOT_CONFIG set "WB_SNAPSHOT_CONFIG=%WB_PROJECT%\output\desktop\snapshot-link.json"

where go >nul 2>nul
if errorlevel 1 goto missing_tools
where node >nul 2>nul
if errorlevel 1 goto missing_tools
where npm.cmd >nul 2>nul
if errorlevel 1 goto missing_tools

if not exist "%GUANLAN_MCP_CONFIG_DIR%" mkdir "%GUANLAN_MCP_CONFIG_DIR%"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0..\marketdata\scripts\build-release.ps1" -OutputDir "%GO_STOCK_ROOT_DIR%\marketdata-release" -InstallTo "%GUANLAN_MCP_CONFIG_DIR%\guanlan-data.exe"
if errorlevel 1 goto build_failed

go run github.com/wailsapp/wails/v2/cmd/wails@v2.15.0 dev -skipbindings -m -nosyncgomod -tags "custom,reactui" -devserver 127.0.0.1:34125
exit /b %ERRORLEVEL%

:missing_tools
echo Development requires Go, Node.js and npm on PATH.
exit /b 1

:build_failed
echo Failed to build the development MCP companion.
exit /b %ERRORLEVEL%
