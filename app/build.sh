#!/bin/sh
# Builds the desktop app: bin/Shellkeep.app (macOS). UI is built and embedded automatically.
set -e
cd "$(dirname "$0")"
export PATH="$PATH:$HOME/go/bin"
wails3 package
echo "app: $(pwd)/bin/Shellkeep.app"
