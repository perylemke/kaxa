# kaxa

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/kaxa_logo_dark.png">
    <img src="docs/kaxa_logo.png" alt="kaxa" width="240">
  </picture>
</p>

[![CI](https://github.com/perylemke/kaxa/actions/workflows/ci.yml/badge.svg)](https://github.com/perylemke/kaxa/actions/workflows/ci.yml)
[![Lint](https://github.com/perylemke/kaxa/actions/workflows/lint.yml/badge.svg)](https://github.com/perylemke/kaxa/actions/workflows/lint.yml)
[![Sec](https://github.com/perylemke/kaxa/actions/workflows/sec.yml/badge.svg)](https://github.com/perylemke/kaxa/actions/workflows/sec.yml)

Wrapper CLI for sandbox providers. **kaxa** puts isolated execution environments behind one command-line interface. Sprites, Modal, Daytona, and Blaxel go through their official Go SDKs, E2B through kaxa's own HTTP client, and Docker Sandboxes through the Docker Sandboxes API. Providers: [Fly.io Sprites](https://docs.fly.io/sprites), [Modal Sandboxes](https://modal.com/docs/guide/sdk-javascript-go), [E2B](https://e2b.dev), [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/), [Daytona](https://www.daytona.io), [Blaxel](https://blaxel.ai), [Vercel Sandbox](https://vercel.com/docs/sandbox), and [Upstash Box](https://upstash.com). Vercel and Upstash Box go through kaxa's own REST client.

Provider support:

- **Sprites** (`--provider sprites`): `create`, `list`, `exec`, `console`, `restart`, `upgrade`, `snapshot`, `destroy`.
- **Modal** (`--provider modal`): `create`, `list`, `exec`, `console`, `snapshot`, `destroy`. Set it up with [Modal account and token](docs/modal-account.md).
- **E2B** (`--provider e2b`): `create` (with `--sync` and `--api`), `list`, `exec`, `console`, `restart`, `sync`, `destroy`. Set it up with [E2B account and API key](docs/e2b-account.md).
- **Docker** (`--provider docker`): `create` (with `--sync`, `--template`, and `--api`), `list`, `exec`, `console`, `restart`, `sync`, `snapshot`, `destroy`, on Docker's cloud through the Docker Sandboxes API (experimental; needs a Docker Agentic Platform subscription). Set it up with [Docker Sandboxes](docs/docker-account.md).
- **Daytona** (`--provider daytona`): `create` (with `--sync`, `--template`, and `--api`), `list`, `exec`, `console`, `restart`, `sync`, `snapshot`, `destroy`, through the Daytona Go SDK. Set it up with [Daytona](docs/daytona-account.md).
- **Vercel** (`--provider vercel`): `create` (with `--sync`, `--template`, `--api`, `--cpu`, and `--block-all-network-access`), `list`, `exec`, `console`, `sync`, `restart`, `snapshot`, `destroy`, through the Vercel Sandbox REST API; `kaxa console` and `kaxa ssh` open the terminal Vercel hosts over a WebSocket. Set it up with [Vercel](docs/vercel-account.md).
- **Upstash** (`--provider upstash`): `create` (with `--template` and `--api`), `list`, `exec`, `console`, `snapshot`, `destroy`, through the Upstash Box REST API; `kaxa console` and `kaxa ssh` open the Box's interactive exec session over a WebSocket. No `--sync`, `restart`, `upgrade`, or `url`. Set it up with [Upstash Box](docs/upstash-account.md).
- **Blaxel** (`--provider blaxel`): `create` (with `--sync`, `--template`, `--api`, and `--disk-percent`), `list`, `exec`, `console`, `sync`, `snapshot`, `unarchive`, `destroy`, through the Blaxel Go SDK. Set it up with [Blaxel](docs/blaxel-account.md).

Features that only exist for Sprites (`restart`, `upgrade`, `url`, `--running`) print that they are not available for Modal, E2B, Docker, Daytona, or Blaxel and name the providers that have them (`restart` also works on E2B, Docker, and Daytona). `--public` on Blaxel makes the preview public; without it the preview is private and the token is printed once. `kaxa url` stays Sprites-only. `--sync` works on Modal, E2B, Docker, Daytona, and Blaxel too, with the workspace in `/home/modal/workspace`, `/home/user/workspace`, `/home/agent/workspace`, `/home/daytona/workspace`, and `/root/workspace`.

## Requirements

- Go 1.27+ (only to build from source)
- Accounts and API tokens for Sprites, Modal, and/or E2B, a Docker ID and personal access token for Docker, an API key for Daytona, an API key and workspace for Blaxel, an access token and project for Vercel, or an API key for Upstash Box, when you start using provider commands

## Install

### Homebrew (macOS)

```bash
brew install --cask perylemke/tap/kaxa
brew upgrade --cask kaxa
brew uninstall --cask kaxa
```

The cask verifies the SHA-256 of the release archive and clears the macOS quarantine flag on the unsigned binary after install. Homebrew only receives final versions (`vX.Y.Z`); test versions (`-alpha.N`, `-beta.N`, `-rc.N`) are installed remotely, see [Test versions](docs/install.md#test-versions). See [install](docs/install.md). Release notes are in [CHANGELOG.md](CHANGELOG.md).

### Install script (Linux, macOS, Windows)

Each release publishes archives for Linux, macOS, and Windows on `amd64` and `arm64`, plus `checksums.txt`. The install script picks the right archive, checks its SHA-256, and puts `kaxa` in a `bin` folder of your user account. No `sudo` or administrator rights.

```bash
# Linux and macOS: installs to ~/.local/bin
curl -fsSL https://github.com/perylemke/kaxa/releases/latest/download/install.sh | sh
```

```powershell
# Windows (PowerShell): installs to %USERPROFILE%\bin
irm https://github.com/perylemke/kaxa/releases/latest/download/install.ps1 | iex
```

Set `VERSION` (for example `0.1.0`) to install a specific release and `INSTALL_DIR` to change the folder: `curl -fsSL .../install.sh | VERSION=0.1.0 sh`. The `latest` link always points to the newest final version, never to a test version. To read the script first, download it with `curl -fsSLO` and run it yourself. Manual steps, update, and remove are in [install](docs/install.md).

### From source

```bash
go install ./cmd/kaxa
```

## Configuration

Configuration is loaded from environment variables. CLI flags override environment when set (highest priority first):

1. CLI flags (`--provider`)
2. Environment variables with prefix `KAXA_`

Never commit real tokens.

### Environment variables

| Variable | Description |
| --- | --- |
| `KAXA_DEFAULT_PROVIDER` | Default provider (`sprites`, `modal`, `e2b`, `docker`, `daytona`, `blaxel`, `vercel`, or `upstash`) |
| `KAXA_SPRITES_TOKEN` | Sprites API token |
| `KAXA_MODAL_TOKEN_ID` | Modal token ID |
| `KAXA_MODAL_TOKEN_SECRET` | Modal token secret |
| `KAXA_E2B_API_KEY` | E2B API key |
| `KAXA_E2B_TEMPLATE` | E2B template for new sandboxes (optional; default `base`). `create --template` overrides it |
| `KAXA_DOCKER_ID` | Docker ID |
| `KAXA_DOCKER_PAT` | Docker personal access token (created with Allow Cloud Sandboxes access) |
| `KAXA_DOCKER_TEMPLATE` | Docker image for new sandboxes (optional; default the shell agent image). `create --template` overrides it |
| `KAXA_DAYTONA_API_KEY` | Daytona API key |
| `KAXA_DAYTONA_TEMPLATE` | Daytona snapshot for new sandboxes (optional; default the Daytona default snapshot). `create --template` overrides it |
| `KAXA_VERCEL_TOKEN` | Vercel access token |
| `KAXA_VERCEL_PROJECT` | Vercel project name or ID |
| `KAXA_VERCEL_TEAM` | Vercel team ID or slug (optional) |
| `KAXA_VERCEL_TEMPLATE` | Vercel snapshot ID for new sandboxes (optional). `create --template` overrides it |
| `KAXA_UPSTASH_BOX_API_KEY` | Upstash Box API key (`abx_...`), from the Upstash Console under Box |
| `KAXA_BLAXEL_API_KEY` | Blaxel API key |
| `KAXA_BLAXEL_WORKSPACE` | Blaxel workspace name |
| `KAXA_BLAXEL_TEMPLATE` | Blaxel image for new sandboxes (optional; default `blaxel/base-image:latest`). `create --template` overrides it |
| `KAXA_BLAXEL_REGION` | Blaxel region (optional; default `us-pdx-1`) |
| `KAXA_BLAXEL_MEMORY` | Blaxel memory in megabytes (optional; default `4096`) |
| `KAXA_BLAXEL_DISK_PERCENT` | Share of Blaxel memory for the filesystem, from 10 to 95 (optional; empty uses the API default of 50). `create --disk-percent` overrides it |

## Usage

```bash
kaxa --help
kaxa version

export KAXA_DEFAULT_PROVIDER=sprites
export KAXA_SPRITES_TOKEN=...   # never commit real tokens

kaxa create                     # wizard for name, provider, and supported options
kaxa create my-sprite
kaxa create --running my-sprite  # stay up for 1 hour and open a tmux terminal in the browser
kaxa create --sync my-sprite     # copy this git repository into /home/sprite/workspace/<repo>
kaxa create --provider modal --sync my-box   # same, into /home/modal/workspace/<repo>
kaxa create --provider e2b --sync my-box     # same, into /home/user/workspace/<repo>
kaxa create --provider e2b --template big --sync my-box   # E2B: start from your own template
kaxa create --provider docker --sync my-box   # same, on Docker's cloud, into /home/agent/workspace/<repo>
kaxa create --provider daytona --sync my-box  # same, on Daytona, into /home/daytona/workspace/<repo>
kaxa create --provider blaxel --sync my-box   # same, on Blaxel, into /root/workspace/<repo>
kaxa create --provider modal --cpu 2 --memory 8192 my-box   # optional CPU and memory (MiB); omit for defaults
kaxa create --sync --dir ~/projects/api-python my-sprite
kaxa create --sync --api --public --api-cmd .venv/bin/uvicorn,app.main:app,--host,0.0.0.0,--port,8000 my-sprite
kaxa new my-sprite               # alias of create

kaxa list                        # interactive table in a terminal; plain columns when piped
kaxa ls                          # alias of list
kaxa ui                          # local page on 127.0.0.1; the address is printed on stderr
kaxa ui --no-open                # serve the page without opening a browser
kaxa ui --port 4000              # listen on 127.0.0.1:4000

kaxa exec my-sprite -- ls -la    # run a command; remote exit code is propagated
kaxa console my-sprite           # interactive bash (requires a terminal)
kaxa ssh my-sprite               # alias of console

kaxa sync my-sprite              # copy this git repository into a sandbox
kaxa sync --no-install my-sprite # copy it and skip toolchain and dependency installs
kaxa sync --dir ~/projects/api-python my-sprite

kaxa restart                     # pick a sandbox when no name is given
kaxa restart my-sprite
kaxa upgrade my-sprite

kaxa snapshot create my-sprite --comment "before the migration"
kaxa snapshot list                                       # every snapshot, with provider and sandbox
kaxa snapshot list my-sprite
kaxa snapshot restore my-sprite v7                       # Sprites: restores in place
kaxa snapshot restore my-box im-abc123 --to my-box-copy --provider modal   # Modal: new sandbox
kaxa snapshot restore my-box 0abc123 --to my-box-copy --provider docker    # Docker: new sandbox
kaxa snapshot delete my-sprite v7

kaxa url my-sprite public          # open the Sprites URL without an account
kaxa url my-sprite sprite          # require a Sprites account again

kaxa destroy                     # pick from the sandboxes of every provider
kaxa destroy my-sprite
kaxa destroy --force my-sprite   # skip the confirmation
kaxa destroy --all               # every sandbox of every provider, asks twice
kaxa destroy --all --provider modal   # only that provider, asks once
kaxa destroy -f --all            # no questions asked
kaxa rm my-sprite                # alias of destroy
```

You can pass `--provider sprites` instead of `KAXA_DEFAULT_PROVIDER`.

### create

`create` labels the sandbox `kaxa`.

- `--running` keeps the sandbox up for one hour, serves tmux on its URL, and opens that URL.
- `--sync` copies one or more Git repositories, each including `.git` and excluding ignored files, into `/home/sprite/workspace/<repo>` (Sprites) `/home/modal/workspace/<repo>` (Modal, as the `modal` user), `/home/user/workspace/<repo>` (E2B, as `user`), `/home/agent/workspace/<repo>` (Docker, as `agent`), `/home/daytona/workspace/<repo>` (Daytona, as `daytona`), or `/root/workspace/<repo>` (Blaxel, as `root`). `--dir` is a comma-separated list of repo paths (default: current directory once). A subdirectory still copies the whole repository. Duplicates or two repos with the same directory name are rejected. Credentials in `.git/config` are removed, and untracked secret files such as `.env` or `*.pem` stop the copy; see [sync](docs/sync.md). The root selects Go (`go mod download`), Rust, Python, Node, Ruby (`Gemfile`), and Clojure (`deps.edn`); missing tools are installed, then project dependencies. `--no-install` copies the repository and skips the toolchain and the dependency commands. A failed copy or install deletes the sandbox.
- `--env` sets sandbox variables as one comma-separated `KEY=VALUE` string (a value cannot contain a comma; a bare `KEY` is rejected). `--env-file` reads a dotenv file; blank lines and `#` comments are skipped, `export KEY=VALUE` is accepted, and quotes around a value are removed. There is no interpolation. `--env` wins on the same key. `exec` and `console` see them, and with `--api` the service sees them too, with `--api-env` winning on the same key. Neither flag requires `--api` or `--sync`. The create wizard asks for both on the options step. `HOME`, `USER`, `PATH`, and names starting with `KAXA_`, `MODAL_TOKEN_`, `FLY_`, or `SPRITES_` are reserved. Errors name the key and never print the value. See [create](docs/create.md).
- `--api` publishes one HTTP service on the Sprites URL, on `https://<port>-<id>.e2b.app` on E2B, where `--api` is what makes that port public, on the URL that Docker gives the published port on Docker, on the public preview URL of the API port on Daytona, or on a preview named `kaxa-api` on Blaxel. That preview is private unless `--public` is set, and the token is printed once. `--api-cmd` is comma-separated argv, and the process must listen on `0.0.0.0` and on `--api-port` (8000 by default). With `--sync`, the repository must be an HTTP API; a CLI project is rejected before create. Create waits until the service is running, for up to 90 seconds, and deletes the sandbox if it does not. With `--running`, port `8080` stays with tmux and the URL forwards to the API. `--api-env KEY=VALUE` or `--api-env KEY` (value copied from your shell) sets service variables; see [create](docs/create.md). Names starting with `KAXA_`, `MODAL_TOKEN_`, `FLY_`, or `SPRITES_` are rejected.
- `--block-all-network-access` (Daytona) blocks all outbound network from the sandbox. A toolchain download and `go mod download` fail while it is on; `--no-install` or a create without `--sync` still works. Other providers reject the flag.
- `--template` (E2B, Docker, Daytona, and Blaxel) starts the sandbox from a template. On E2B it is one you built with the E2B CLI or SDK and must keep the `base` layout (user `user`); `KAXA_E2B_TEMPLATE` sets a default. On Docker it is an image reference that keeps the agent layout (user `agent`); `KAXA_DOCKER_TEMPLATE` sets a default, and the create wizard lists the stable `docker/sandbox-templates` tags in a dropdown. On Daytona it is a snapshot name that keeps the `daytona` user layout; `KAXA_DAYTONA_TEMPLATE` sets a default, and the create wizard lists the active platform snapshots in a dropdown. On Blaxel it is an image reference that keeps user `root` and home `/root`; `KAXA_BLAXEL_TEMPLATE` sets a default, and the create wizard lists the visible Hub images in a dropdown. See [docs/create.md](docs/create.md#templates-on-e2b).
- `--public` makes that URL reachable without a Sprites account. A failed auth change leaves the sandbox in place. Change it later with `kaxa url <name> public` or `kaxa url <name> sprite`. Only the sprites provider accepts `url`. `--public` is refused with `--running` and no `--api`, because that URL serves a tmux terminal with no login.

### exec and console

On a sandbox created with `--sync`, `exec` and `console` start in `/home/sprite/workspace` (Sprites) run as `modal` in `/home/modal/workspace` (Modal), run as `user` in `/home/user/workspace` (E2B), run as `agent` in `/home/agent/workspace` (Docker), run as `daytona` in `/home/daytona/workspace` (Daytona), or run as `root` in `/root/workspace` (Blaxel). Without `--sync` they start in the home directory with the toolchain `PATH` set. Every sandbox has a workspace, so `sync` works on one created without `--sync`, except on Modal.

### sync

`sync` adds one or more Git repositories to a sandbox created with `--sync`, then installs their dependencies like `create --sync`. `--dir` is a comma-separated list; a path that does not exist is rejected before anything is copied. A sandbox created without `--sync` is rejected, and so is a repository that is already in the sandbox; `sync` never replaces a directory. A failed copy or install keeps the sandbox. See [sync](docs/sync.md).

### list

With no sandboxes, `list` prints `no sandboxes created` and exits. In a terminal, highlight a row and press Enter for details. From the detail view, Enter opens the URL auth form, `r` restarts, `u` upgrades, `d` destroys, and `q` quits.

### ui

`ui` serves a page on `127.0.0.1` for the same list, create, restart, upgrade, URL auth, and destroy actions. The port is random unless `--port` is set, and the address is printed on stderr. `--no-open` skips the browser. `--provider` limits the page to one provider; without it, a provider that is not available is shown disabled. A create shows its steps on the page, and the terminal logs creates, actions, and provider errors. See [ui](docs/ui.md).

### restart, upgrade, and destroy

`restart` and `upgrade` without a name open a picker. `restart` works on Sprites, E2B, Docker, and Daytona (on E2B, Docker, and Daytona it reboots the sandbox from its disk and stops running processes); `upgrade` is Sprites only. `destroy` without a name opens a form with the sandboxes of every configured provider (name, status, provider), where you can select one or more. When stdin is not a terminal, enter numbers to toggle and `0` to confirm. A named sandbox asks for `[y/N]`. `destroy --all` removes every sandbox of every provider and asks twice; `--provider` narrows it to one provider and one question. `--force` or `-f` skips the questions.

### snapshot

`snapshot create|list|restore|delete` saves the filesystem of a sandbox and brings it back. Sprites and Blaxel restore the same sandbox in place (after a `[y/N]` question). Modal, Docker, and Daytona create a new sandbox named by `--to` and keep the source; Modal's snapshots are images that Modal keeps for 30 days, listed from an index on this machine, while Docker and Daytona keep their snapshots until you delete them and list them from any machine. Blaxel comments live in an index on this machine, and a list without a name shows only the snapshots kaxa recorded. `snapshot list` without a name shows every snapshot of every provider with its sandbox, ID, and creation time; `--provider` or a name narrows it. `destroy` does not delete snapshots. A snapshot holds everything in the sandbox, including secrets written there. A provider without snapshots prints that they are not available and names the providers that have them. See [snapshot](docs/snapshot.md).

### unarchive

`unarchive` brings an archived Blaxel sandbox back to running. A named sandbox asks for `[y/N]`. It does not create a new sandbox. `exec`, `console`, and `sync` do not unarchive on their own; they tell you to run `unarchive`. A sandbox in standby is already running: the next call resumes it, and `restart` is still unavailable. See [unarchive](docs/unarchive.md).

### AI agents

`kaxa mcp` and `kaxa mcp start` serve sandboxes to an AI agent over the Model Context Protocol. `kaxa mcp init` writes the client entry for Claude Desktop, Claude Code, Cursor, Gemini CLI, or Windsurf. `kaxa mcp config` prints that entry. The entry runs `kaxa mcp start`, sets `KAXA_MCP_ROOT` so sync stays inside one folder, and does not include tokens. The agent stays in the client and calls tools to create a sandbox from your Git repository, add more repositories to it, run commands in it, and destroy it.

Point `command` at the installed binary when you edit the entry by hand. `go install` puts it on `$(go env GOPATH)/bin`, and Homebrew links it at `$(brew --prefix)/bin/kaxa`. A desktop app needs that absolute path. The token stays in the client's environment, not in a committed file. Client files and the tool list are in [docs/agent.md](docs/agent.md).

## Documentation

| Manual | What it covers |
| --- | --- |
| [kaxa.io](https://kaxa.io) | Published guides and command manuals |
| [install](docs/install.md) | Homebrew, curl download, source build, Gatekeeper |
| [Sprites account](docs/sprites-account.md) | Account and API token |
| [version](docs/version.md) | `kaxa version` |
| [create](docs/create.md) | `kaxa create` (`new`) |
| [list](docs/list.md) | `kaxa list` (`ls`) |
| [ui](docs/ui.md) | `kaxa ui` |
| [exec](docs/exec.md) | `kaxa exec` |
| [console](docs/console.md) | `kaxa console` (`ssh`) |
| [sync](docs/sync.md) | `kaxa sync` |
| [restart](docs/restart.md) | `kaxa restart` |
| [unarchive](docs/unarchive.md) | `kaxa unarchive` |
| [upgrade](docs/upgrade.md) | `kaxa upgrade` |
| [snapshot](docs/snapshot.md) | `kaxa snapshot` (create, list, restore, delete) |
| [url](docs/url.md) | `kaxa url` |
| [destroy](docs/destroy.md) | `kaxa destroy` (`rm`) |
| [mcp](docs/agent.md) | `kaxa mcp` (`start`, `init`, `config`), sandboxes for AI agents |

The same index, plus configuration, is in [docs/README.md](docs/README.md).

## Development

Run `make help` for all targets. Quick local build:

```bash
make build
./bin/kaxa --help
```

```bash
# Unit tests (default)
go test -race -shuffle=on ./...
# or: make test

# Integration tests (in-memory fakes, no network, no cost)
go test -race -count=1 -tags=integration ./internal/config/... ./internal/provider/...
# or: make test-integration

# Coverage of unit and integration tests (prints the total, writes coverage.out)
make coverage
# plus coverage.html, with the uncovered lines marked
make coverage-html

# Live tests against the real Sprites, Modal, E2B, Docker, Daytona, and Blaxel APIs (needs KAXA_* credentials; BILLS compute)
make test-live

# End-to-end tests (builds binary)
go test -race -count=1 -tags=e2e ./test/e2e/...

# Acceptance tests
go test -race -count=1 -tags=acceptance ./test/acceptance/...
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security reports: [SECURITY.md](SECURITY.md).

## License

Apache License 2.0 — see [LICENSE](LICENSE).
