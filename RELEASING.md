# Releasing

Releases are fully automated by `.github/workflows/release.yml`.

## Cut a release

```bash
git tag v1.2.3          # or v1.2.3-rc.1 for a pre-release (published as "Pre-release")
git push origin v1.2.3
```

The workflow then: validates the tag → runs the test gate → builds every platform in parallel →
creates a **draft** release, uploads all files, and only then publishes it (users never see a half-uploaded release).
Release notes are generated from merged PRs/commits. Re-running a failed workflow on the same tag is safe
(existing release assets are replaced).

| Platform | Runner | Files |
|---|---|---|
| macOS Apple Silicon | `macos-15` | `.dmg`, `.zip` |
| macOS Intel | `macos-15-intel` | `.dmg`, `.zip` |
| Windows x64 | `windows-2025` | `-setup.exe` (NSIS, installs WebView2 if missing), `-portable.exe` |
| Windows ARM64 | `windows-11-arm` | same — **experimental** (a failure does not block the release) |
| Linux x64 | `ubuntu-24.04` | `.AppImage`, `.deb`, `.rpm` |
| Linux ARM64 | `ubuntu-24.04-arm` | same — **experimental** |

Every release also contains `SHA256SUMS.txt`. Linux needs GTK4 + WebKitGTK 6.0 (Ubuntu 24.04 / Debian 13 or newer).

## Signing (optional, off until you add secrets)

Without secrets the files are **unsigned**: macOS shows a Gatekeeper warning on first open (right-click → Open) and
Windows SmartScreen warns. To sign macOS builds add these repository secrets; the packaging step signs and notarizes
automatically when they are present:

`APPLE_CERT_P12_BASE64` (Developer ID Application cert, base64 of the .p12) · `APPLE_CERT_PASSWORD` ·
`APPLE_SIGN_IDENTITY` (e.g. `Developer ID Application: Name (TEAMID)`) · `APPLE_ID` · `APPLE_TEAM_ID` · `APPLE_APP_PASSWORD` (app-specific password).

Windows signing is not wired yet (needs a code-signing certificate or a signing service) — add a step after
`package.sh` for the `.exe` files when you have one.

## Versioning

The tag is the single source of truth: `.github/scripts/set-version.mjs` stamps it into `app/build/config.yml`, then
`wails3 task common:update:build-assets` regenerates the macOS plist, Windows installer/exe metadata and Linux package metadata.
The committed `config.yml` version is only a development placeholder.

## Rebranding checklist (one place each) — last used 2026-12-04 for the move to Shellkeep

1. `app/build/config.yml` — `productName`, `productIdentifier`, `companyName`, `description`, `copyright`
2. `app/Taskfile.yml` — `APP_NAME`
3. `.github/workflows/release.yml` — `env.APP_NAME` (artifact names)
4. `app/main.go` — window title / app name
5. `app/build/appicon.png` + `app/build/appicon.svg`, then `wails3 generate icons -input build/appicon.png -macfilename build/darwin/icons.icns -windowsfilename build/windows/icon.ico`
6. Then run `wails3 task common:update:build-assets` in `app/` and rebuild.

## Go toolchain and vulnerability scans

Both workflows install `go-version: "1.26"` with `check-latest: true`, i.e. always the newest 1.26 patch, and `app/go.mod`
requires `go 1.26.11` or newer. Do not pin an old patch: the Go standard library ships security fixes in patch releases and
every release binary embeds it. CI runs `govulncheck` on the app packages (`. ./internal/...`); a failure there almost always
means "update Go", so first check the `Found in: …@go1.26.x` lines. When a new minor Go version appears, bump the `1.26` in both
workflows and `go` in `go.mod` together.

## Recommended repository settings

* Protect `main` (require the **CI** workflow to pass) and protect the `v*` tag pattern so only maintainers can create release tags.
* Settings → Actions → General → Workflow permissions: "Read repository contents" (the release job requests `contents: write` itself).
* Dependabot (`.github/dependabot.yml`) keeps Actions, Go and npm dependencies current. Consider pinning third-party actions to commit SHAs.

## What has been verified (and what has not)

Verified locally: both workflows pass `actionlint`; `package.sh` passes `shellcheck`; the macOS arm64 packaging run produced a
signed `.app` (version stamped), `.zip` and `.dmg`; the Windows amd64/arm64 binaries cross-compile and vet; Linux (arm64) packaging was
run end to end in an Ubuntu 24.04 container and produced `.AppImage`, `.deb` and `.rpm` (the `.deb` metadata was inspected). **Not verified (cannot be run outside GitHub):** the workflows themselves on
GitHub runners, the NSIS installer step, Windows/macOS-Intel/ARM runner behaviour, notarization, and the `gh release` step.
Do a first dry run with a pre-release tag (e.g. `v0.1.0-rc.1`) and delete it afterwards if anything needs fixing.

## Update check and website

- **Update check.** The app reads its own version from `app/version.txt` (stamped from the tag by `set-version.mjs`) and asks `api.github.com/repos/RahalAmrith/shellkeep/releases/latest` once a day. Drafts and pre-releases are ignored, so testers on a `-rc` build see updates only once a stable release exists. It only opens the release page; it never downloads or installs. If the repository is renamed, change `releaseRepo` in `app/update.go`.
- **Website.** `site/` is plain HTML deployed by `.github/workflows/pages.yml` on every push to `main` that touches it. One-time setup: repository **Settings → Pages → Build and deployment → Source: GitHub Actions**. The download buttons read the latest release from the GitHub API, so the site needs no change per release. Asset names must keep the `Shellkeep-<version>-<platform>-<arch>…` pattern that `package.sh` produces.
