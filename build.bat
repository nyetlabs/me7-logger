@echo off
setlocal EnableExtensions
cd /d "%~dp0"

set "VERSION="
for /f "delims=" %%v in ('git describe --tags --match "v[0-9]*" --always 2^>nul') do set "VERSION=%%v"
if /i "%VERSION:~0,1%"=="v" set "VERSION=%VERSION:~1%"

if not exist build mkdir build
go build -ldflags "-X main.version=%VERSION%" -o build\me7info.exe .\cmd\me7info
if errorlevel 1 exit /b 1
go build -ldflags "-X main.version=%VERSION%" -o build\me7logger.exe .\cmd\me7logger
if errorlevel 1 exit /b 1
go build -ldflags "-X main.version=%VERSION%" -o build\me7parity.exe .\cmd\me7parity
if errorlevel 1 exit /b 1

robocopy config build\config /MIR /XF *.go .DS_Store /NFL /NDL /NJH /NJS /NP >nul
if errorlevel 8 exit /b 1
copy /Y log\groups\groups.yaml build\config\groups.yaml >nul
if errorlevel 1 exit /b 1
exit /b 0
