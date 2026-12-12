@echo off
setlocal
REM Build the React desktop candidate without changing the installed profile.
cd /d "%~dp0"
set "GOTOOLCHAIN=local"
set "GOWORK=off"
for %%P in ("%~dp0..\..\output\candidate") do set "WB_BUILD_DIR=%%~fP"
set "ALLOW_BEHIND_PROD="
if /i "%~1"=="/allow-behind-prod" (
  set "ALLOW_BEHIND_PROD=-AllowBehindProd"
  shift
)
set "DATA_RELEASE_DIR=%WB_BUILD_DIR%\marketdata-release"
set "DATA_RELEASE_VERIFY="
if /i "%~1"=="/data-release" (
  if "%~2"=="" exit /b 2
  set "DATA_RELEASE_DIR=%~f2"
  set "DATA_RELEASE_VERIFY=-VerifyOnly"
)

where go >nul 2>nul
if errorlevel 1 goto missing_tools
where node >nul 2>nul
if errorlevel 1 goto missing_tools
where npm.cmd >nul 2>nul
if errorlevel 1 goto missing_tools

powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\source-revision.ps1" -CheckProdAncestor %ALLOW_BEHIND_PROD%
if errorlevel 1 exit /b 1

pushd frontend-react
if not exist node_modules\typescript\bin\tsc call npm.cmd ci --prefer-offline
if errorlevel 1 goto frontend_failed
call npm.cmd run typecheck
if errorlevel 1 goto frontend_failed
call node_modules\.bin\vite.cmd build --configLoader runner
if errorlevel 1 goto frontend_failed
popd

set "WB_BUILD_VERSION=0.1.0"
if exist VERSION set /p "WB_BUILD_VERSION="<VERSION
set "WB_BUILD_REV=development"
for /f "delims=" %%R in ('powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\source-revision.ps1"') do set "WB_BUILD_REV=%%R"
if "%WB_BUILD_REV%"=="development" exit /b 1
set "CGO_ENABLED=0"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0..\marketdata\scripts\build-release.ps1" -OutputDir "%DATA_RELEASE_DIR%" -Version "v%WB_BUILD_VERSION%" -InstallTo "%~dp0build\bin\guanlan-data.exe" %DATA_RELEASE_VERIFY%
if errorlevel 1 exit /b 1
go run github.com/wailsapp/wails/v2/cmd/wails@v2.15.0 build -m -nosyncgomod -skipbindings -s -tags "desktop,production,custom,reactui" -ldflags "-X main.Version=v%WB_BUILD_VERSION% -X main.VersionCommit=%WB_BUILD_REV%" -webview2 embed -o guanlan.exe
if errorlevel 1 exit /b 1

if not exist "%WB_BUILD_DIR%\" mkdir "%WB_BUILD_DIR%"
if errorlevel 1 exit /b 1
copy /Y "build\bin\guanlan.exe" "%WB_BUILD_DIR%\guanlan.exe" >nul
if errorlevel 1 exit /b 1
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0..\marketdata\scripts\build-release.ps1" -OutputDir "%DATA_RELEASE_DIR%" -VerifyOnly -InstallTo "%WB_BUILD_DIR%\guanlan-data.exe"
if errorlevel 1 exit /b 1
echo Candidate built in "%WB_BUILD_DIR%".
exit /b 0

:frontend_failed
popd
exit /b 1

:missing_tools
echo Build requires Go, Node.js and npm on PATH.
exit /b 1
