#!/usr/bin/env bash
# Build dependencies for the Wails v3 Linux target (GTK4 + WebKitGTK 6.0, Ubuntu 24.04 or newer).
set -euo pipefail
SUDO=""; [ "$(id -u)" -ne 0 ] && SUDO="sudo"
$SUDO apt-get update -y
$SUDO apt-get install -y --no-install-recommends \
  build-essential pkg-config \
  libgtk-4-dev libwebkitgtk-6.0-dev \
  libfuse2t64 file xz-utils ca-certificates curl git
