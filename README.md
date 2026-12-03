<p align="center">
  <img src="assets/banner.jpg" alt="nook — Disposable dev containers from your terminal" width="100%" />
</p>

<p align="center">
  <strong>Disposable, preconfigured Docker dev containers from your terminal.</strong><br />
  Drop into an isolated shell for any language in seconds—keep your host spotless, and save environments to <code>.nook.yaml</code> when you want to come back.
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.22+" />
  <img src="https://img.shields.io/badge/Docker-24+-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker 24+" />
  <img src="https://img.shields.io/badge/Platform-Linux%20%7C%20macOS%20%7C%20WSL2-334155?style=flat-square" alt="Platforms" />
  <img src="https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square" alt="License: MIT" />
</p>

---

## What is nook?

**nook** is a single, statically compiled Go binary that orchestrates Docker to give you instant, throwaway development environments from any directory.

Type `nook python` or `nook c` in a folder and you land in an interactive container with:
- Your current directory mounted at `/workspace`
- Host **UID/GID mapping** so created files are owned by you, not `root`
- **Persistent package caches** (`pip`, `npm`, `cargo`, Go modules) so repeat runs stay fast
- **Automatic cleanup** when you exit—zero leftover containers, zero clutter on your host

When an environment turns into a real project, save it with `--save` or `nook save`. nook captures the pinned image digest, variables (with secrets automatically masked), and installed packages into `.nook.yaml`. Next time, just run `nook`.

### Highlights

- **Zero runtime dependencies** — One static Go binary (`CGO_ENABLED=0`); just bring Docker.
- **Built-in language profiles** — Ships embedded profiles for `python`, `c`, `cpp`, `go`, `node`, `rust`, and `java`.
- **Version pinning on the fly** — Run `nook python:3.11` or `nook node:20` without editing any config.
- **Composable YAML profiles** — Define personal profiles in `~/.config/nook/profiles.yaml` with inheritance (`extends:`) and strict schema validation.
- **Reproducible project files** — Save and restore full environments via `.nook.yaml` in `replay` or local `image` commit mode.
- **Safe by default** — No privileged mode, no Docker socket mounting, optional `--read-only` and `--network none`, and automatic secret filtering.
- **Script & CI ready** — Run one-off commands (`nook go -- go test ./...`), pipe stdin/stdout cleanly, and rely on documented exit codes.

---

## Quick Start

```bash
# Drop into a disposable Python 3 shell with the current directory mounted
nook python

# Pin a specific version tag on the fly
nook python:3.11
nook node:20 -P 3000:3000

# Run a single command and exit (great for scripts and CI)
nook c -- gcc --version
nook go -- go test ./...
echo 'print(2 + 2)' | nook python -- python -

# Launch a custom profile, install packages during the session, and save to .nook.yaml
nook -p python-ml -e DEBUG=1 -P 8888:8888 --save

# Come back later and recreate the exact environment with one command
nook

# Preview the exact Docker command without starting a container
nook python --dry-run
```

---

## Installation

### Prerequisites

- **Docker Engine 24+** or **Docker Desktop** running locally (on Linux, ensure your user is in the `docker` group so Docker works without `sudo`).
- **OS:** Linux (primary), macOS, or Windows (via WSL2).

### Install with Go

```bash
go install github.com/Minesto23/Nook/cmd/nook@latest
```

`go install` places the `nook` binary in `$(go env GOPATH)/bin` (by default `~/go/bin`). If your shell reports `command not found` or `Unknown command: nook`, make sure that directory is in your `PATH`:

```bash
# Bash (add to ~/.bashrc)
export PATH="$(go env GOPATH)/bin:$PATH"

# Zsh (add to ~/.zshrc)
export PATH="$(go env GOPATH)/bin:$PATH"

# Fish (persists automatically)
fish_add_path ~/go/bin
# Or, if you use a custom GOPATH:
fish_add_path (go env GOPATH)/bin
```

### Build from source

```bash
git clone https://github.com/Minesto23/Nook.git
cd Nook
go build -ldflags "-X main.version=dev" -o nook ./cmd/nook
```

### Verify your setup

```bash
nook doctor
```

If `nook doctor` reports **`Your user lacks permission to access the Docker socket`** on Linux, your user is not yet in the `docker` group (which owns `/var/run/docker.sock`). Grant access without `sudo`:

```bash
# Add your user to the docker group
sudo usermod -aG docker $USER

# Apply the change: log out and back in (recommended),
# or reload your group in the current shell:
newgrp docker

# If the Docker daemon is not running yet:
sudo systemctl enable --now docker

# Re-run diagnostics
nook doctor
```

### Shell completions

nook supports dynamic autocomplete for commands, flags, and profile names:

```bash
# Bash
source <(nook completion bash)

# Zsh
source <(nook completion zsh)

# Fish
nook completion fish | source

# PowerShell
nook completion powershell | Out-String | Invoke-Expression
```

> Prebuilt binaries for Linux, macOS, and Windows (`amd64` / `arm64`) and a Homebrew tap are planned for the `v1.0.0` release via GoReleaser.

---

## Built-in Profiles

nook embeds ready-to-use profiles directly in the binary—no external config files required:

| Profile | Default Image | Persistent Cache / Notes |
| :--- | :--- | :--- |
| `python` | `python:3-slim` | `nook-pip` cache volume |
| `c` | `gcc:latest` | `gcc`, `make` (`gdb` optional via `setup`) |
| `cpp` | `gcc:latest` | `g++` (`cmake` optional via `setup`) |
| `go` | `golang:latest` | `nook-gomod` module + build cache volumes |
| `node` | `node:lts` | `nook-npm` cache volume |
| `rust` | `rust:latest` | `nook-cargo` registry cache volume |
| `java` | `eclipse-temurin:21` | Maven/Gradle caches optional |

Override any tag inline using `<tech>:<tag>` (e.g., `nook python:3.12`, `nook rust:1.80`). If a profile's image does not include `bash` (such as Alpine-based images), nook automatically falls back to `sh`.

---

## Custom Profiles

Define reusable profiles in `~/.config/nook/profiles.yaml` (XDG-compliant):

```yaml
profiles:
  python-ml:
    description: Python with data science tools
    extends: python
    image: python:3.12
    env:
      PYTHONUNBUFFERED: "1"
    cache_volumes:
      - nook-pip:/root/.cache/pip
    setup:
      - pip install numpy pandas
    snapshot:
      pip: pip freeze
    ports:
      - "8888:8888"
```

### Resolution & Inheritance

1. **Lookup precedence:** Project (`.nook.yaml`) → User (`~/.config/nook/profiles.yaml`) → Built-in.
2. **Inheritance (`extends`):** Scalars override parent values, maps (`env`, `snapshot`) merge, and lists (`ports`, `volumes`, `setup`) replace. Circular `extends` chains are caught and reported.
3. **Strict validation:** Unknown YAML fields fail fast with file and line numbers.
4. **Environment variable precedence:** CLI `-e` flag → `.nook.yaml` → Profile → Image default.

### Managing Profiles

```bash
# List all available profiles (built-in, user, project; shadowed profiles marked with *)
nook -l

# Launch a named profile
nook -p python-ml

# Create, inspect, edit, remove, or share profiles
nook profile new python-ml
nook profile show python-ml
nook profile edit python-ml
nook profile rm python-ml
nook profile export python-ml > python-ml.yaml
nook profile import python-ml.yaml
```

---

## Project Environment File (`.nook.yaml`)

Run `nook init` to scaffold a `.nook.yaml`, or pass `--save` during a session to record the resolved environment automatically.

```yaml
version: 1
profile: python-ml
image: python:3.12
image_digest: sha256:<digest>   # pinned on first save
shell: bash
restore: replay                 # replay (default) | image
env:
  PYTHONUNBUFFERED: "1"
  API_TOKEN: ${API_TOKEN}       # secret: value is never written to disk
ports:
  - "8888:8888"
cache_volumes:
  - nook-pip:/root/.cache/pip
setup:
  - apt-get update && apt-get install -y libpq-dev
packages:
  pip:
    - numpy==1.26.4
    - pandas==2.2.2
  apt:
    - libpq-dev
```

### Save & Restore Modes

- **`replay` (default):** Starts a fresh container from the pinned `image_digest`, runs `setup`, and reinstalls the captured `packages` (`pip`, `npm`, `cargo`, `apt`). Packages are captured as a **diff against the base image baseline**, keeping `.nook.yaml` small and readable.
- **`image` (Phase 6):** Commits the finished container to a local image (`nook/<project>:<hash>`) for instant, exact restores, falling back to `replay` if the local image is unavailable.

### Secret Protection

Before writing `.nook.yaml`, nook scans environment variable names (case-insensitive) for `TOKEN`, `KEY`, `SECRET`, or `PASSWORD` and stores them as `${NAME}` placeholders instead of literal values. At launch, placeholders are expanded from your host environment. If you configure `env_file: .nook.env`, nook warns you if it is missing from `.gitignore`.

---

## CLI Reference

### Usage

```text
nook [command]
nook <tech>[:<version>] [flags] [-- <command> [args...]]
nook -p <profile> [flags] [-- <command> [args...]]
nook                                  # launches from .nook.yaml in current directory
nook -f <file>                        # launches from an explicit project file
```

### Commands

| Command | Description |
| :--- | :--- |
| `nook list` / `nook -l` | List available profiles with source (`builtin`, `user`, `project`), image, and description |
| `nook profile <subcommand>` | Manage user profiles (`new`, `show`, `edit`, `rm`, `export`, `import`) |
| `nook init` | Generate a commented `.nook.yaml` template in the current directory |
| `nook save` | Write or update `.nook.yaml` (`--dry-run` previews output without writing) |
| `nook pull [tech...]` | Pre-download images (`--all` pulls every built-in profile image) |
| `nook prune` | Remove `nook=1`-labeled cache volumes, leftovers, and committed images (`--yes` skips confirmation) |
| `nook doctor` | Check Docker CLI, daemon reachability, permissions, and config/project file validity |
| `nook completion <shell>` | Output completion script for `bash`, `zsh`, `fish`, or `powershell` |
| `nook version` | Print version, commit, and build date |

### Runtime Flags

| Flag | Purpose |
| :--- | :--- |
| `-h, --help` | Show commands, flags, and examples |
| `-p, --profile <name>` | Launch a named profile |
| `-l, --list` | List available profiles and exit |
| `-f, --file <path>` | Launch from an explicit `.nook.yaml` path |
| `--save` / `--no-save` | Save, or skip saving, settings to `.nook.yaml` when the session ends |
| `--restore replay\|image` | Choose how a saved environment is restored |
| `--strict` | Abort and clean up if a pinned digest or package fails during restore |
| `-P, --publish <host:container>` | Publish a container port (e.g., `-P 8080:8080`) |
| `-e, --env KEY=VAL` | Set an environment variable (overrides project file & profile) |
| `-v, --volume src:dst[:ro]` | Add an extra bind mount |
| `--no-mount` | Do not mount the current directory |
| `--read-only` | Mount `/workspace` read-only |
| `--network none\|host\|bridge` | Set Docker network mode |
| `--root` | Run as `root` instead of mapping host UID/GID |
| `--keep` | Keep the container after exit for inspection |
| `--pull` | Force a fresh image pull |
| `--dry-run` | Print the equivalent `docker` command and exit |
| `--verbose` | Print resolved profile and Docker operations (also `NOOK_LOG=debug`) |

### Exit Codes

In interactive and one-off modes, nook propagates the container process's own exit code. For failures before the container starts:

| Code | Meaning |
| :---: | :--- |
| `0` | Success |
| `1` | General error |
| `2` | Usage error (bad flags, unknown profile) |
| `3` | Docker unavailable or daemon not running |
| `4` | Invalid configuration or `.nook.yaml` |
| `130` | Interrupted |

---

## How It Works

nook sits between your terminal and the Docker Engine with no background daemon of its own:

```mermaid
flowchart LR
    User["Developer Terminal"] --> CLI["nook CLI (parse flags and resolve profile)"]
    subgraph Sources["Profile Resolution"]
        direction TB
        Proj[".nook.yaml (project)"]
        Usr["profiles.yaml (user)"]
        Built["Embedded YAML (built-in)"]
    end
    Sources --> CLI
    CLI --> Spec["RunSpec (image, UID/GID, mounts, env, ports)"]
    Spec --> Docker["Docker Engine"]
    subgraph Container["Ephemeral Container (label: nook=1)"]
        direction TB
        Shell["Interactive Shell or One-off Cmd (TTY, resize, exit code)"]
        WS["/workspace (host CWD mount)"]
        Cache["Cache Volumes (nook-pip, nook-gomod, nook-cargo, nook-npm)"]
    end
    Docker --> Container
    Container -->|"--save: baseline diff + secret masking"| Save[".nook.yaml (atomic write)"]
    Container -->|"Always on exit / SIGTERM / SIGHUP"| Cleanup["Remove Container"]
```

### Project Layout

```text
nook/
├── cmd/nook/main.go            # Entry point
├── internal/
│   ├── cli/                    # Cobra commands and flag parsing
│   ├── profile/                # Profile model, loading, extends merging, resolution
│   │   └── builtin/            # Embedded built-in YAML profiles (go:embed)
│   ├── state/                  # .nook.yaml read/write, package snapshots, secret masking
│   ├── runtime/                # Runtime interface + Docker CLI / SDK backends
│   ├── config/                 # XDG paths and project file discovery
│   ├── doctor/                 # Environment diagnostics
│   └── ui/                     # Tables, colors (NO_COLOR aware), prompts
├── configs/                    # Example configurations
├── assets/                     # README artwork
├── .goreleaser.yaml
└── Makefile
```

---

## Roadmap

| Milestone | Target | Deliverable |
| :--- | :---: | :--- |
| **M1 (MVP)** | `v0.1.0` | `nook python\|c\|go` via `docker run`, CWD mount, UID/GID mapping, `--rm`, `--dry-run`, `-h` |
| **M2** | `v0.2.0` | Embedded + user + project YAML profiles, `extends`, `-p`, `-l`, `profile` subcommands, `init`, version tags |
| **M3** | `v0.3.0` | Session mode, `.nook.yaml`, `nook save`, `--save`, baseline package snapshots, `replay` restore, secret masking |
| **M4** | `v0.4.0` | Persistent `nook-*` cache volumes, full runtime flags, `pull`, `prune`, `doctor` |
| **M5** | `v1.0.0` | One-off command & piping mode, dynamic shell completions, exit codes, CI matrix, GoReleaser |
| **M6** | `v1.x` | Docker Go SDK runtime, pull progress bars, `image` commit restore mode, Windows/WSL2 hardening |
| **Future** | — | Custom Dockerfile profiles, `devcontainer.json` import, native Podman mode, shared team profile registries |

---

## FAQ

<details>
<summary><strong>Will files created inside the container be owned by root?</strong></summary>

No. On Linux and macOS, nook runs the container process with your host `uid:gid` by default so files created in `/workspace` keep your ownership. If a task genuinely needs root inside the container (e.g., installing system packages), pass `--root`.

</details>

<details>
<summary><strong>Is it safe to commit <code>.nook.yaml</code> to Git?</strong></summary>

Yes. nook automatically masks values for environment variables containing `TOKEN`, `KEY`, `SECRET`, or `PASSWORD` into `${NAME}` references and expands them from your host environment at launch. If you also reference a local `env_file: .nook.env`, nook warns you when it is not listed in `.gitignore`.

</details>

<details>
<summary><strong>What happens if I press Ctrl+C or close my terminal window?</strong></summary>

In interactive mode, `Ctrl+C` is forwarded to the process running inside the container rather than killing nook. In session mode (`--save`), container removal runs in a deferred cleanup hook using a fresh context and also listens for `SIGTERM`/`SIGHUP`. Every resource nook creates is labeled `nook=1`, so `nook prune` can always clean up any leftovers safely without touching your other Docker containers or volumes.

</details>

<details>
<summary><strong>Does package capture duplicate my <code>requirements.txt</code> or <code>package.json</code>?</strong></summary>

No. When `--save` is active, nook takes a baseline snapshot right after the container starts and records only the diff installed during your session. Existing workspace manifests (`requirements.txt`, `package.json`, `go.mod`) are left untouched and never duplicated.

</details>

<details>
<summary><strong>Does nook work on Windows or with Podman?</strong></summary>

On Windows, running nook inside **WSL2** with Docker Desktop is the primary supported path (UID/GID mapping is skipped on native Windows). Podman compatibility via `DOCKER_HOST` pointing at the Docker-compatible socket is planned as part of the M6 SDK phase.

</details>

---

## Contributing

Contributions are welcome! To work on nook locally:

```bash
# Run unit and golden tests
go test ./...

# Run static analysis
go vet ./...
golangci-lint run

# Run Docker-backed integration tests (uses alpine)
go test -tags integration ./...
```

Please follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `test:`, `docs:`, `refactor:`) and keep business logic decoupled from Docker I/O so it remains unit-testable.

---

## Author

**Miguel Morales** — [@Minesto23](https://github.com/Minesto23)

---

## License

Licensed under the [MIT License](LICENSE) © 2026 [Miguel Morales](https://github.com/Minesto23).
