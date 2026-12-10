<div align="center">

<img src="assets/logo.svg" alt="Shellkeep logo" width="112">

# Shellkeep

**Your SSH and SFTP hosts, locked in a keep.**

A desktop SSH client with an **encrypted vault**, **jump-host chains**, split terminals, SFTP, snippets, port forwarding and a **Kubernetes pane** — with optional passwordless sign-in to Azure Linux VMs through your own Azure CLI.

![Go](https://img.shields.io/badge/go-1.26%2B-00ADD8?logo=go&logoColor=white)
![Wails](https://img.shields.io/badge/Wails-v3-DF5320)
![React](https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=black)
![Platforms](https://img.shields.io/badge/macOS%20%C2%B7%20Windows%20%C2%B7%20Linux-supported-555)
![Vault](https://img.shields.io/badge/vault-Argon2id%20%2B%20XChaCha20-2EA44F)
[![CI](https://github.com/RahalAmrith/shellkeep/actions/workflows/ci.yml/badge.svg)](https://github.com/RahalAmrith/shellkeep/actions/workflows/ci.yml)

[Why](#-why) · [Features](#-features) · [Getting started](#-getting-started) · [The vault](#-the-vault) · [Azure sign-in](#-azure-linux-vms-with-no-app-registration) · [Kubernetes](#-kubernetes) · [Project structure](#-project-structure) · [Releasing](#-releasing)

</div>

> [!NOTE]
> Shellkeep is **pre-release**. It is developed and tested on macOS. Windows and Linux builds are produced by CI but have not been run on real machines yet, and the downloads are **not code-signed** (see [Installing](#install-a-release)).

---

## 🤔 Why?

Most SSH clients make you choose between convenience and safety, and fall over once a server sits behind two bastions.

| You want | Typical tools | Shellkeep |
|---|---|---|
| *Hosts and passwords kept safe* | Cloud account, or a plain config file | One **encrypted file** you own. It asks for a password on every start, locks itself when you walk away, and copies to another computer as a single file |
| *Reach a server behind a bastion* | Hand-written `ProxyJump` lines | Add jump hosts in a list, mix key / password / Azure sign-in per hop, and inherit the chain from a **group** |
| *Several servers on screen* | Many windows | **Split panes** with any host, drag a tab onto another to merge, and type into all panes at once |
| *Azure Linux VMs with Entra sign-in* | Run `az ssh vm` or `az ssh cert` by hand every hour | Shellkeep asks your local Azure CLI for a short-lived certificate when you connect. No app registration, no tokens stored |
| *Debug a Kubernetes app behind the same bastion* | `kubectl proxy` / port-forward juggling by hand | A **Kubernetes pane** next to Terminal and SFTP — pods, logs and a shell into any container, over the same jump chain or straight to a private AKS cluster via your local Azure CLI |
| *Share your hosts with a colleague* | Copy `~/.ssh/config` and hope | **Import** it straight in, or **export** your own hosts, groups and snippets to an encrypted bundle, with or without saved passwords |

---

## 🧭 How it works

```mermaid
flowchart LR
    A([Start Shellkeep]) --> B[Unlock vault file<br/>with your password]
    B --> C[Pick a host]
    C --> D[Resolve its jump chain<br/>host → group → parent group]
    D --> E[Connect hop by hop<br/>verify each host key]
    E --> F{Open}
    F --> G[/Terminal, split panes/]
    F --> H[/SFTP, two panes/]
    F --> I[/Port forward/]
    F --> J[/Kubernetes: pods, logs, shell/]
```

The vault lives in one encrypted file. While it is unlocked, a private in-memory database holds your data and every change is re-encrypted back to the file. Locking wipes the in-memory copy and the keys; plain text never touches the disk.

---

## ✨ Features

> [!IMPORTANT]
> There is **no password recovery** for the vault. Remember the password and keep a copy of the file.

| Area | What you get |
|---|---|
| 🔐 **Vault** | Password-encrypted file (Argon2id + XChaCha20-Poly1305), lock screen on every start, auto-lock after inactivity, <kbd>⌘</kbd><kbd>L</kbd> to lock now, change password |
| 🗂 **Hosts & groups** | Nested groups, tags, colours, search, duplicate a host, copy its `ssh` command. **Import hosts straight from `~/.ssh/config`**. Groups can set a default **jump chain** that hosts and subgroups inherit |
| 🔑 **Sign-in** | Password, private key — **file path (with a Browse button) or paste the key contents directly** — either way with a passphrase, `ssh-agent`, or **Azure CLI (Entra)** certificates. A pasted or browsed key's content is saved encrypted in the vault, so a copied vault file still works without the original path |
| 🪜 **Jump hosts** | Any number of hops, reorderable, each with its own sign-in. A changed host key **blocks** the connection |
| 🖥 **Terminal** | GPU-rendered xterm.js, split right or below with any host, drag a tab onto another to merge, broadcast typing to all panes, 10 colour schemes, choice of copy/paste behaviour |
| ☸️ **Kubernetes** | A pane next to Terminal and SFTP: pods, deployments, services, nodes and events with auto-refresh and resizable columns; Describe and Logs for any resource, a shell into any pod container, and a box to run any other `kubectl` command. Uses `kubectl` on the remote host when it's there — otherwise connects straight to an AKS cluster through your local Azure CLI and `kubelogin`, tunnelling through the host for a private cluster |
| 📜 **Snippets** | A side panel of saved commands that run in the active pane. `{{variable\|default}}` prompts, and risky commands (`rm -rf /`, `mkfs`, `curl \| sh` …) ask for confirmation |
| ⌨️ **Suggestions** | Command suggestions from your history as you type. History is stored encrypted and never records password prompts |
| 📁 **SFTP** | Two panes (local / remote), upload and download files and folders, drag between panes (dropping files from Finder or Explorer is wired up but not yet tested), rename, delete. Transfers **never overwrite** — a clash becomes `name (2)` |
| 🔀 **Port forwarding** | Local, remote and dynamic (SOCKS5) rules with live byte counters |
| 🕘 **History** | Every connection with its duration or failure reason, plus searchable command history |
| 🔔 **Update check** | Tells you when a new release is out and links to it. Never installs anything by itself, sends nothing about you, and can be turned off in Settings |
| 📤 **Export / import** | Share hosts, groups, snippets and forwards in an encrypted bundle — credentials only if you tick the box |

<details>
<summary><b>⚠️ Not built yet</b></summary>

<br>

- Importing an existing `known_hosts` (`~/.ssh/config` import is built — see Hosts & groups above)
- Discovering Azure **VMs** in your subscriptions (AKS **clusters** can already be browsed and connected to from the Kubernetes pane)
- Editing a remote file in place, and resuming interrupted transfers from the UI
- A choice dialog on file-name clashes (today a clash is renamed automatically)
- Code signing for Windows, and a signed macOS build until Apple credentials are added
- Dragging a file out of the app to Finder or Explorer (the app framework does not support it — use the Download button)

</details>

---

## 🚀 Getting started

### Install a release

Download the file for your system from the [latest release](https://github.com/RahalAmrith/shellkeep/releases/latest) and check it against `SHA256SUMS.txt`.

| System | Download | First launch |
|---|---|---|
| 🍎 **macOS** (Apple Silicon or Intel) | `.dmg` or `.zip` | Drag to Applications. The app is unsigned, so **right-click → Open** the first time |
| 🪟 **Windows** (x64; ARM64 is experimental) | `-setup.exe`, or `-portable.exe` | SmartScreen warns about an unknown publisher: **More info → Run anyway**. The installer adds WebView2 if it is missing |
| 🐧 **Linux** (x64; ARM64 is experimental) | `.AppImage`, `.deb` or `.rpm` | Needs GTK 4 and WebKitGTK 6.0 (Ubuntu 24.04 / Debian 13 or newer). `chmod +x` the AppImage, or install the package |

On first start choose **Create new vault**, set a password, and you are in. To use an existing vault on this computer choose **Open existing vault** and pick the file.

### Build from source

**Requirements**

- 🐹 **Go 1.26** or newer
- 🟢 **Node.js 24** or newer
- 🧱 The **Wails v3 CLI**: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`
- 🐧 Linux only: `sudo apt install build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev`

```bash
git clone https://github.com/RahalAmrith/shellkeep.git
cd shellkeep

(cd frontend && npm ci)
cd app
wails3 package          # Shellkeep.app / installer / AppImage in app/bin
```

`wails3 build` makes just the executable. The frontend is built and embedded automatically.

### Run the tests

```bash
cd app && go vet ./... && go test ./...      # vault, groups, snippets, history, forwarding
cd frontend && npx tsc --noEmit && npm test  # typecheck and the command-line tracker
```

---

## 🔐 The vault

Everything you save — hosts, groups, jump chains, snippets, forwards, trusted host keys, history — lives in a single file.

| | |
|---|---|
| **Format** | `.shellkeep` file: Argon2id key derivation (128 MiB, 3 passes) → XChaCha20-Poly1305 over a compressed snapshot, with the header authenticated |
| **Default location** | `~/Library/Application Support/Shellkeep` (macOS), `%AppData%\Shellkeep` (Windows), `~/.config/Shellkeep` (Linux). You can choose another place when creating it |
| **Saved passwords** | Also sealed individually with a random key stored *inside* the vault, so a copied vault works on any computer |
| **Auto-lock** | Never, 1, 5, 15 (default), 30 or 60 minutes of inactivity. Running sessions stay connected while the vault is locked |
| **Backup** | Each save keeps the previous version next to the file as `.shellkeep.bak` |

**Move to another computer:** copy the `.shellkeep` file, then choose **Open existing vault** there.

**Share hosts with someone else:** *Settings → Vault & security → Export…* writes a `.shellkeep-export` bundle protected by its own password. Hosts, groups, jump chains, snippets and port forwards are included; **saved passwords are included only if you tick the box**, trusted host keys are optional, and command history is never exported. *Import…* merges a bundle into your vault by id, so importing the same file twice is safe.

<details>
<summary><b>⚠️ Security notes and limits</b></summary>

<br>

- A bundle exported **with credentials** lets anyone who has the file and its password use those logins. Send the password by a different route than the file.
- A private key added by **file path** has its contents saved encrypted in the vault too (so a copied vault still works without the original path) — that copy travels with the vault, including in an export made **with credentials**.
- Locking removes the encryption keys from memory, but Go does not guarantee that every copy of a secret is wiped from the heap.
- Wrong-password attempts are slowed down, but there is no lockout. Choose a long password.

</details>

---

## ☁️ Azure Linux VMs with no app registration

Pick **Azure CLI (Entra)** as a host's sign-in method. When you connect, Shellkeep runs `az ssh cert` on your machine to get a short-lived SSH certificate (about an hour) for a key it generates in memory. Shellkeep never sees or stores an Entra token, and you need no app registration or admin consent.

1. Install the [Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli) and its `ssh` extension (`az extension add --name ssh`).
2. Run `az login`, or use **Accounts → Sign in with Azure CLI** inside Shellkeep.
3. Add the VM as a host with sign-in *Azure CLI (Entra)*. The user name comes from the certificate.

The **Accounts** page shows what is missing (CLI not found, wrong version, extension, or not signed in) and fixes it with one button where it can. Hosts that use other sign-in methods work without the Azure CLI.

---

## ☸️ Kubernetes

Open **Kubernetes** on any host — it sits next to Terminal and SFTP as its own pane.

1. **`kubectl` is already on the remote host** — Shellkeep runs it over the SSH connection you already have. Works immediately, nothing to install locally.
2. **No `kubectl` on the host, but it's an AKS cluster** — choose **Connect via Azure CLI** and pick the cluster from your signed-in subscriptions. Shellkeep talks to it directly through your local Azure CLI and [`kubelogin`](https://aka.ms/aks/kubelogin), tunnelling through the host you're connected to when the cluster's API server has no public endpoint.

Either way you get the same pane: pods, deployments, services, nodes and events, with auto-refresh and resizable columns. Describe and Logs work for any resource (a full shell into any pod's containers too), and a command box lets you run anything else `kubectl` supports.

---

## 🧩 Project structure

```text
shellkeep/
├── app/                     # Desktop app: Go + Wails v3
│   ├── main.go              # Window, services, streams
│   ├── engine.go            # Vault lifecycle: create, unlock, lock, autosave, change password
│   ├── vaultfile.go         # Encrypted container and snapshot format
│   ├── vaultservice.go      # What the UI calls: unlock, export, import, file pickers
│   ├── store.go, schema.go  # Hosts, secrets sealing, in-memory database
│   ├── groups.go            # Nested groups and jump-chain inheritance
│   ├── ssh.go               # Connect through a jump chain, verify host keys
│   ├── sshconfig.go         # Import hosts from ~/.ssh/config
│   ├── term.go, sftp.go     # Terminal and SFTP streams (with flow control)
│   ├── forward.go           # Local, remote and SOCKS5 forwards
│   ├── kube.go, kubeexec.go         # Kubernetes pane, tier 1: kubectl over the SSH connection
│   ├── kubeazure.go, kubeazureexec.go # Kubernetes pane, tier 2: direct via Azure CLI + kubelogin
│   ├── snippets.go, history.go
│   ├── internal/azcli/      # Azure CLI certificate provider
│   └── build/               # Icons and installer / bundle configuration
├── frontend/                # React 19 + TypeScript + Vite
│   └── src/                 # App shell, terminal sessions, SFTP, Kubernetes pane, vault screens
├── assets/                  # Logo
├── .github/                 # CI, release workflow and packaging scripts
├── spikes/                  # Early throw-away experiments (not part of the app)
└── RELEASING.md             # How releases are cut
```

Terminal connections live in a registry outside the UI components, which is why you can split, move and merge panes without dropping a running shell.

---

## 📦 Releasing

Pushing a tag builds every platform and publishes a GitHub Release:

```bash
git tag v1.2.3
git push origin v1.2.3        # use v1.2.3-rc.1 for a pre-release
```

See [RELEASING.md](RELEASING.md) for the platform matrix, code-signing secrets and the checklist for renaming the product.

---

## 🔒 Security

- Your vault, keys and Azure sign-in stay on your machine. Shellkeep talks only to the SSH servers you connect to, and to your local `az` command when you use Azure sign-in.
- Host keys are **verified**: an unknown key asks you to confirm its fingerprint, and a *changed* key blocks the connection. There is no "accept anything" option.
- Names sent by a server are never trusted for file paths, so a hostile server cannot make a download land outside the folder you chose.
- `.gitignore` excludes vault files and exports (`*.shellkeep`, `*.shellkeep-export`). Never commit them.

Found a security problem? Please open a private security advisory on the repository instead of a public issue.

## 🗺 Roadmap

Next up: importing `known_hosts`, an Azure VM browser, an in-app file editor for remote files, and code signing for every platform. Ideas and requests are welcome — open an issue.

---

<div align="center">

Made by [@RahalAmrith](https://github.com/RahalAmrith)

</div>
