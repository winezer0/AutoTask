@echo off

:: AutoTask Build Script (Windows)
set APP_NAME=autotask
set BUILD_DIR=build
set CMD_DIR=cmd

:: Check Go environment
go version >nul 2>&1
if errorlevel 1 (
    echo Error: Go not found
    exit /b 1
)

:: Create build directory
if not exist %BUILD_DIR% mkdir %BUILD_DIR%

:: Clean old build files
if exist %BUILD_DIR%\*.exe del /q %BUILD_DIR%\*.exe
if exist %BUILD_DIR%\autotask del /q %BUILD_DIR%\autotask

:: Build Windows x64
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -ldflags "-s -w" -o %BUILD_DIR%\%APP_NAME%_windows_x64.exe %CMD_DIR%\main.go
if errorlevel 1 exit /b 1

:: Build Linux x64
set GOOS=linux
set GOARCH=amd64
set CGO_ENABLED=0
go build -ldflags "-s -w" -o %BUILD_DIR%\%APP_NAME%_linux_x64 %CMD_DIR%\main.go
if errorlevel 1 exit /b 1

echo Build completed
