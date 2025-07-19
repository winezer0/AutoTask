#!/bin/bash

# AutoTask Build Script (Linux/macOS)
set -e

APP_NAME="autotask"
BUILD_DIR="build"
CMD_DIR="cmd"

# Check Go environment
if ! command -v go &> /dev/null; then
    echo "Error: Go not found"
    exit 1
fi

# Create build directory
mkdir -p "$BUILD_DIR"

# Clean old build files
rm -f "$BUILD_DIR"/${APP_NAME}_*

# Build Windows x64
export GOOS=windows
export GOARCH=amd64
export CGO_ENABLED=0
go build -ldflags "-s -w" -o "$BUILD_DIR/${APP_NAME}_windows_amd64.exe" "$CMD_DIR/main.go"

# Build Linux x64
export GOOS=linux
export GOARCH=amd64
export CGO_ENABLED=0
go build -ldflags "-s -w" -o "$BUILD_DIR/${APP_NAME}_linux_amd64" "$CMD_DIR/main.go"

# Set execute permission for Linux version
chmod +x "$BUILD_DIR/${APP_NAME}_linux_amd64"

echo "Build completed"
