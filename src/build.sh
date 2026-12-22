#!/bin/sh
# Rebuild bin/mttd (static arm64, no cgo) from src/main.go. Needs Go 1.24 or newer on a PC or in the cloud sandbox.
# Usage: sh src/build.sh   (run from the module folder, then re-zip the module)
set -e
cd "$(dirname "$0")"
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../bin/mttd .
echo "built ../bin/mttd"
