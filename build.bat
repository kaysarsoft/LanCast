@echo off
rem Build screen-share-server for Windows (pure Go, no C compiler needed).
rem Usage: build.bat [goos] [goarch]
rem   build.bat                 -> screen-share-server.exe (windows/amd64)
rem   build.bat windows arm64   -> screen-share-server-windows-arm64.exe
setlocal
cd /d "%~dp0"
set "GOOS=%~1"
if "%GOOS%"=="" set "GOOS=windows"
set "GOARCH=%~2"
if "%GOARCH%"=="" set "GOARCH=amd64"
set "OUT=screen-share-server.exe"
if /I not "%GOOS%"=="windows" set "OUT=screen-share-server-%GOOS%-%GOARCH%"
if /I not "%GOARCH%"=="amd64" if /I "%GOOS%"=="windows" set "OUT=screen-share-server-windows-%GOARCH%.exe"
set "CGO_ENABLED=0"
echo Building %OUT% (GOOS=%GOOS% GOARCH=%GOARCH% CGO_ENABLED=0) ...
go build -trimpath -ldflags "-s -w" -o "%OUT%" .
if errorlevel 1 (
  echo Build failed.
  exit /b 1
)
echo Build OK: %CD%\%OUT%
endlocal
