@echo off
setlocal
cd /d "%~dp0"
if not exist "screen-share-server.exe" (
  echo [ERROR] screen-share-server.exe not found. Please run build.bat first.
  pause
  exit /b 1
)
start "screen-share-server" "screen-share-server.exe" --port 5678
powershell -NoProfile -Command "Start-Sleep -Seconds 2" >nul 2>&1
start "" "http://127.0.0.1:5678/"
echo Server started in a separate window (port 5678). Close that window to stop sharing.
exit /b 0
