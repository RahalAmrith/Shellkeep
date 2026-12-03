#!/usr/bin/env bash
# Package the desktop app for the current OS and collect release assets into ./dist
# usage: package.sh <platform-id> <version>      e.g. package.sh macos-arm64 1.2.3
# env:   APP_NAME (default Shellkeep)  — must match productName in app/build/config.yml
#        optional macOS signing: APPLE_CERT_P12_BASE64 APPLE_CERT_PASSWORD APPLE_SIGN_IDENTITY
#                                APPLE_ID APPLE_TEAM_ID APPLE_APP_PASSWORD (notarization)
set -euo pipefail
PLATFORM="${1:?platform id}"; VERSION="${2:?version}"; APP="${APP_NAME:-Shellkeep}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"; DIST="$ROOT/dist"; mkdir -p "$DIST"
cd "$ROOT/app"
node "$ROOT/.github/scripts/set-version.mjs" build/config.yml "$VERSION"
wails3 task common:update:build-assets
export GIT_COMMITTER_NAME="${GIT_COMMITTER_NAME:-$APP release}" GIT_COMMITTER_EMAIL="${GIT_COMMITTER_EMAIL:-release@localhost}"
export APPIMAGE_EXTRACT_AND_RUN=1
GOARCH="$(go env GOARCH)"; export GOARCH   # nfpm reads it for the .deb/.rpm Architecture field
OUT="$APP-$VERSION-$PLATFORM"

pick() { # exactly one file matching a glob (relative to app/)
  local -a m
  shopt -s nullglob
  # shellcheck disable=SC2206  # intentional glob expansion
  m=( $1 )
  [ "${#m[@]}" -eq 1 ] || { echo "expected exactly one match for $1, got ${#m[@]}: ${m[*]:-none}" >&2; exit 1; }
  echo "${m[0]}"
}

case "$PLATFORM" in
  macos-*)
    wails3 package
    APPDIR="bin/$APP.app"
    if [ -n "${APPLE_CERT_P12_BASE64:-}" ] && [ -n "${APPLE_SIGN_IDENTITY:-}" ]; then
      echo "Signing with Developer ID"
      KC="$RUNNER_TEMP/release.keychain-db"; KP="$(uuidgen)"
      echo "$APPLE_CERT_P12_BASE64" | base64 --decode > "$RUNNER_TEMP/cert.p12"
      security create-keychain -p "$KP" "$KC"; security set-keychain-settings -lut 21600 "$KC"; security unlock-keychain -p "$KP" "$KC"
      security import "$RUNNER_TEMP/cert.p12" -P "$APPLE_CERT_PASSWORD" -A -t cert -f pkcs12 -k "$KC"
      security set-key-partition-list -S apple-tool:,apple: -k "$KP" "$KC" >/dev/null
      security list-keychains -d user -s "$KC" login.keychain-db
      codesign --force --deep --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$APPDIR"
      codesign --verify --deep --strict "$APPDIR"
      if [ -n "${APPLE_ID:-}" ] && [ -n "${APPLE_TEAM_ID:-}" ] && [ -n "${APPLE_APP_PASSWORD:-}" ]; then
        ditto -c -k --keepParent "$APPDIR" "$RUNNER_TEMP/notarize.zip"
        xcrun notarytool submit "$RUNNER_TEMP/notarize.zip" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" --wait
        xcrun stapler staple "$APPDIR"
      fi
      rm -f "$RUNNER_TEMP/cert.p12"
    else
      echo "No Apple signing secrets: shipping the ad-hoc signed app (Gatekeeper will warn on first open)"
    fi
    ditto -c -k --keepParent "$APPDIR" "$DIST/$OUT.zip"
    STAGE="$(mktemp -d)"; cp -R "$APPDIR" "$STAGE/"; ln -s /Applications "$STAGE/Applications"
    hdiutil create -volname "$APP" -srcfolder "$STAGE" -ov -format UDZO "$DIST/$OUT.dmg" >/dev/null
    ;;
  windows-*)
    wails3 package
    ARCH="${PLATFORM#windows-}"
    cp "bin/$APP-$ARCH-installer.exe" "$DIST/$OUT-setup.exe"
    cp "bin/$APP.exe" "$DIST/$OUT-portable.exe"
    ;;
  linux-*)
    wails3 package
    cp "$(pick 'bin/*.AppImage')" "$DIST/$OUT.AppImage"
    cp "$(pick 'bin/*.deb')" "$DIST/$OUT.deb"
    cp "$(pick 'bin/*.rpm')" "$DIST/$OUT.rpm"
    ;;
  *) echo "unknown platform $PLATFORM" >&2; exit 2 ;;
esac
ls -la "$DIST"
