# Changelog

All notable changes to kaxa are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Add an entry under `[Unreleased]` in every pull request that changes what users see. `make changelog-release` moves those entries into the new version when a final version is cut. Pre-releases (`-alpha.N`, `-beta.N`, `-rc.N`) have no section here.

## [Unreleased]

### Added

- The `vercel` provider runs sandboxes on [Vercel Sandbox](https://vercel.com/docs/sandbox) through the REST API (`KAXA_VERCEL_TOKEN`, `KAXA_VERCEL_PROJECT`, and optionally `KAXA_VERCEL_TEAM` and `KAXA_VERCEL_TEMPLATE`). It supports `create` (with `--sync`, `--template`, `--api`, `--cpu`, and `--block-all-network-access`), `list`, `exec`, `sync`, `restart`, `console` (and `ssh`, over the terminal Vercel hosts), `snapshot` (restored in place), and `destroy`. See `docs/vercel-account.md`.
- The `kaxa ui` create form chooses the image or template for the providers that start from one (Docker, Blaxel, Daytona, and E2B): a list from the provider's catalog plus **Other** for your own image reference, or a text field when the provider has no catalog. Empty keeps the provider default.
- `kaxa ui` opens a shell in a sandbox in a browser tab that is the whole terminal, the same bash as `kaxa console`, and shows the `kaxa ssh` command to copy for your own terminal.
- `kaxa ui` serves a local page on 127.0.0.1 to list, create, restart, upgrade, change URL auth, and destroy sandboxes. The port is random unless `--port` is set, and the address is printed on stderr. `--no-open` skips the browser. `--provider` limits the page to one provider. Repositories to copy are chosen in a folder browser limited to your home directory. Each view has its own address, a create shows its steps as they run, and `kaxa ui` logs creates, actions, and provider errors on stderr. The create form sets CPU and memory (and Blaxel disk share) for the providers that allow it, with the same choices as the `kaxa create` wizard. A destroy logs each step on stderr: the confirmation, the lookup, the provider call, and a check that the sandbox is gone.

- The `kaxa ui` create form for `vercel` offers vCPUs (1, 2, 4, 8, or a custom even number) and lists the manual snapshots of the project in the Image field, plus **Other** for a snapshot ID.
- The `upstash` provider runs sandboxes as [Upstash Box](https://upstash.com) boxes through the REST API (`KAXA_UPSTASH_BOX_API_KEY`). It supports `create` (with `--template` and `--api`), `list`, `exec`, `snapshot` (restored to a new sandbox with `--to`), and `destroy`, which also deletes the Box's snapshots. See `docs/upstash-account.md`.
- `kaxa console` works with Upstash Box through its interactive exec session (and `kaxa ssh`), and `kaxa ui` terminals open the same shell.

### Changed

- `kaxa ui`, `kaxa list`, and the MCP `list_sandboxes` tool ask the providers at the same time, so the list appears in the time of the slowest provider instead of the sum of all.
- Ctrl+C stops `kaxa ui`, `kaxa create`, `kaxa exec`, and `kaxa mcp` gracefully. `kaxa ui` closes the open terminals and cancels the creates in progress, `kaxa create` deletes the sandbox it was making, and `kaxa create` and `kaxa exec` exit with 130. A second Ctrl+C ends the process at once.

### Fixed

- `kaxa ui` tells you when a destroyed sandbox is still listed as stopped, as Blaxel does while it finishes the delete: the message is "still listed with status stopped; the provider may finish removing it".
- `kaxa list` shows the error of a console that does not open, such as on a stopped sandbox, in red on the sandbox detail screen instead of printing it behind the table.
- `kaxa console` on Sprites sets `TERM`, so `clear`, `vim`, and other programs that need a terminal type work.
- `kaxa destroy` on Blaxel no longer fails with "still exists after delete" when Blaxel accepts the delete but is slow to finish it. The sandbox shows as `DELETING` until Blaxel removes it.
- Builds require Go 1.27.5 and golang.org/x/net v0.64.0, which fix GO-2026-7037, GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051, and GO-2026-7052.

## [0.2.1] - 2026-11-14

### Fixed

- Windows release builds compile. An env file is still opened without following a symlink; Windows has no `O_NOFOLLOW`.

## [0.2.0] - 2026-11-14

### Changed

- A Blaxel preview from `--api` or `publish_api` is private by default. The URL still appears, and the preview token is printed once on create and in the MCP result. It is not stored in labels, logs, errors, `inspect`, or `list`. `--public` keeps the preview public and prints no token. `kaxa url` stays Sprites-only.
- An archived Blaxel sandbox tells you to run `kaxa unarchive`. Standby is still a running sandbox: files and processes come back on the next call, and there is no `restart`.
- MCP `exec` accepts `cwd`, an absolute directory inside the sandbox. Omit it and the command still starts in the provider workspace or home. A timeout returns `timed_out` with the output captured so far. Each stream keeps the last 256 KiB.
- MCP `inspect` includes `home_dir`, and `workspace_dir` when the sandbox was created with sync and the provider reports a workspace layout.
- MCP `publish_api` includes `url` and `auth` when the provider reports them. A failed inspect after a successful publish keeps the published service and omits the URL.
- Long MCP calls send progress notifications when the client supplies a progress token. The same lines still go to stderr.
- `kaxa create --help` names Blaxel for `--api` and `--template`, with the other providers that accept those flags.
- The `kaxa create` wizard lists the stable tags of `docker/sandbox-templates` in a Template dropdown. Nightly builds, `latest`, and pinned versions are left out. Provider default uses `KAXA_DOCKER_TEMPLATE` or `docker/sandbox-templates:shell`. A `--template` value outside that list is added as an extra option. If the list cannot be loaded, the field stays a text input. The flag and MCP still take an image reference.
- The `kaxa create` wizard lists Blaxel's visible Hub images in a Template dropdown. Provider default uses `KAXA_BLAXEL_TEMPLATE` or `blaxel/base-image:latest`. A `--template` value outside that list is added as an extra option. If the list cannot be loaded, the field stays a text input. The flag and MCP still take an image reference.
- `kaxa create --block-all-network-access` and the Daytona create wizard block all outbound network from a new sandbox. The default stays off. Other providers reject the flag. Toolchain downloads and `go mod download` fail while it is on; `--no-install` or a create without `--sync` still works. The MCP field is `block_all_network_access`.
- The `kaxa create` wizard lists Daytona's active platform snapshots in a Template dropdown. Provider default leaves the Daytona image. A `--template` value outside that list is added as an extra option. If the list cannot be loaded, the field stays a text input. The flag and MCP still take a snapshot name.
- `kaxa create --sync` and the create wizard accept comma-separated `--dir` paths so multiple Git repositories copy into the workspace; the first is still used for `--api` and the reported work directory. In the wizard, choosing Sync opens the Directories field on the same step. Duplicate paths or two repos with the same workspace name are rejected before create.
- `kaxa sync --dir` accepts the same comma-separated list and copies each repository. A path that does not exist fails with `directory "<path>" does not exist` before anything is copied.
- The `kaxa create` wizard lists only providers that have credentials; the default option is the first available when `KAXA_DEFAULT_PROVIDER` is unset or does not match a configured backend. With `--provider`, the wizard lists only that provider when it is configured, with that provider selected, and shows the name field under it.
- Agent and contributor docs (`.cursor/rules`, `.claude/rules`, `CLAUDE.md`) now state that `make test` and `make coverage` must pass before commit or push, and that Go packages touched in a change should keep at least 90% statement coverage.
- `kaxa create` without a name uses a provider-aware wizard: after you choose the provider, the form only asks for options that provider supports, then sync and API details when those are enabled. In a terminal it runs on the alternate screen so the wizard does not mix with scrollback. Ctrl+C cancels, and the footer shows that shortcut. Where the provider supports it, CPU and memory are chosen from preset lists (Modal includes **Other** for custom values; Docker uses one size for the API’s fixed pairs; Blaxel lists preset memory sizes and adds an extra option when `--memory` is outside that list).
- `kaxa list` detail view shows provider-specific fields from each backend's GET, and the help line lists only the keys that provider supports. An unsupported key stays on the detail screen with the same message as the standalone command.
- `--no-install` on `kaxa sync` and `kaxa create --sync`, and `no_install` on the MCP `sync_repository` and `create_sandbox`, copies the repository and skips the toolchain install as well as the dependency commands. The dependency commands are still printed for you to run.

### Fixed

- Builds require Go 1.27.4, which fixes GO-2026-6859 in `net/http`.
- A Blaxel snapshot call that the workspace is not allowed to make says Blaxel has not enabled snapshots for this workspace. It no longer says the API key was rejected.
- Sprites applies `kaxa create --env` and `--env-file` on `exec`, `console`, and the `--api` service. Create finishes when the sprite is already running.
- `kaxa create` wizard no longer inserts large blank gaps between visible fields when other provider-specific fields are hidden.
- `kaxa list` on Docker accepts `memoryMib` in list responses as a number or a string, so listing no longer fails when the API returns quoted values.
- Toolchain downloads install `curl` when the sandbox image does not have it, using `apt-get` or `apk`. An image that already has `curl` skips that step.
- `kaxa exec` on Blaxel prints the command output. A short command no longer finishes before the log stream attaches, and a streamed line keeps its newline.
- `kaxa destroy` on Blaxel finishes when the sandbox is terminated or gone. Blaxel keeps returning that sandbox from Get, and the name can be created again.

### Added

- Blaxel snapshots restore the same sandbox in place. `kaxa snapshot create|list|restore|delete` uses the workspace snapshot API. `--comment` is stored on this machine in `blaxel-snapshots.json`. `snapshot list` without a name shows only snapshots kaxa recorded. Restore asks `[y/N]` and rejects `--to`.
- `kaxa unarchive` and the MCP tool `unarchive` bring an archived Blaxel sandbox back. `exec`, `console`, and `sync` do not unarchive on their own. `list_providers` reports `unarchive`.
- `KAXA_BLAXEL_DISK_PERCENT`, `kaxa create --disk-percent`, the create wizard, and MCP `create_sandbox` `disk_percent` set the share of Blaxel memory used by the filesystem (10–95). An empty value leaves the API default of 50. The flag for that create wins over the environment variable.
- `kaxa create --env` and `--env-file`, the create wizard's Environment and Env file fields, and MCP `create_sandbox` fields `env` and `env_file` set variables for the life of the sandbox. `exec` and `console` see them, and with `--api` the service sees them too, with `--api-env` winning on the same key. `env` is a list of names copied from the server only when each name is in `KAXA_MCP_ENV`. `env_file` must stay inside the MCP root. The response lists `env_keys` and never the values.
- `kaxa create --cpu` and `--memory` (MiB), optional fields in the create wizard, and MCP `create_sandbox` fields `cpu` and `memory_mib` request compute for Modal (fractional CPU), Docker (integer CPU; rejected pairs surface as provider errors), and memory for Blaxel (overrides `KAXA_BLAXEL_MEMORY` for that create). `list_providers` capabilities include `cpu` and `memory` when supported.
- `kaxa list` detail view: press `c` to open the same interactive shell as `kaxa console` for that row; when the shell closes, list returns to the table on that sandbox.
- `KAXA_MCP_ROOT` bounds which repositories `kaxa mcp` may copy. `kaxa mcp init --root` and `kaxa mcp config --root` write it into the client entry for every agent. Without `--root`, the command uses its current directory and refuses your home directory and `/`.
- Blaxel sandboxes as the `blaxel` provider, through the official Blaxel Go SDK, with `KAXA_BLAXEL_API_KEY` and `KAXA_BLAXEL_WORKSPACE`. It supports create (with `--sync`, `--template`, `--api`, and `--disk-percent`), list, exec, console, sync, snapshot, unarchive, and destroy. The default image is `blaxel/base-image:latest` (user `root`, workspace `/root/workspace/<repo>`), the default region is `us-pdx-1`, and the default memory is 4096 MB. `create --api` starts an HTTP service and publishes a private preview named `kaxa-api` unless `--public` is set. `console` attaches to the terminal the sandbox starts, follows window resizing, and ends after 15 minutes without input. Restart, upgrade, and `--running` are not available. Standby is a running sandbox, not a restart.
- The manuals are published at [kaxa.io](https://kaxa.io).
- `kaxa mcp start` serves the MCP server, `kaxa mcp init` writes it into claude, cursor, gemini, or windsurf, and `kaxa mcp config` prints that client entry. `kaxa mcp` still serves the server.

## [0.1.0] - 2026-11-02

### Added

- `--no-install` on `kaxa sync` and `kaxa create --sync` (and `no_install` on the MCP `sync_repository` and `create_sandbox`): the repository is copied and the toolchains are installed, and the dependency commands are printed for you to run.
- Every sandbox has a `$HOME/workspace` directory, so `kaxa sync` works on a sandbox created without `--sync`. A Modal sandbox still needs `--sync`, because its tools image is chosen at create time.

### Fixed

- A failed `create --sync` on Daytona deletes the sandbox even when the API still cannot read it by name.

### Changed

- The Go setup step downloads dependencies with `go mod download` instead of compiling with `go build`.
- `exec` and `console` set the toolchain `PATH` in every sandbox, not only in one created with `--sync`.

### Added

- Sandbox providers: Fly.io Sprites, Modal, and E2B, behind one CLI. E2B supports create (with `--sync` and `--api`), list, exec, console, restart, sync, and destroy, and reads `KAXA_E2B_API_KEY`.
  - E2B sandboxes can start from your own template with `create --template`, `KAXA_E2B_TEMPLATE`, or `template` in the MCP `create_sandbox`.
- Docker Sandboxes in Docker's cloud as the `docker` provider, through the experimental Docker Sandboxes API and a Docker ID with a personal access token (`KAXA_DOCKER_ID`, `KAXA_DOCKER_PAT`). It supports create (with `--sync`, `--template`, and `--api`), list, exec, console, restart, sync, snapshot, and destroy, starts from `KAXA_DOCKER_TEMPLATE` or `--template`, and needs a Docker Agentic Platform subscription. `create --api` starts an HTTP service and publishes its port on a Docker URL. `snapshot` saves the disk of a sandbox and restores it into a new sandbox with `--to`; Docker keeps the snapshots until `snapshot delete`, and kaxa lists only its own. A restored sandbox is recorded in `docker-restored.json` in the kaxa config directory, because Docker gives it no labels, so it is visible only on the machine that restored it.
- Daytona sandboxes as the `daytona` provider, through the official Daytona Go SDK, with an API key (`KAXA_DAYTONA_API_KEY`). It supports create (with `--sync`, `--template`, and `--api`), list, exec, console, restart, sync, snapshot, and destroy, and starts from `KAXA_DAYTONA_TEMPLATE` or `--template`. Sandboxes are persistent, so files survive a stop. `create --api` starts an HTTP service and makes its port public on a Daytona preview URL. `snapshot` captures the disk as an image and restores it into a new sandbox with `--to`; kaxa lists only its own images, and keeps the comments in `daytona-snapshots.json` in the kaxa config directory. A template is the name of a Daytona snapshot. The live tests pass against the real service.
- `kaxa mcp`, which serves sandboxes to AI agents over the Model Context Protocol.
- Toolchain installation in Sprites sandboxes.
- Sandbox snapshots: create, list, restore, and delete.
- Install scripts for Linux, macOS (`install.sh`), and Windows (`install.ps1`), attached to every release and checked against `checksums.txt`.
- Homebrew cask in `perylemke/tap`, published for final versions only.
- Semantic versioning with semtag: `make release` for final versions and `make prerelease` for test versions.

- `KAXA_MCP_API_ENV` lists the host variables an agent may copy into a service with a bare `KEY` in `api_env`.
- `timeout_seconds` on the MCP `exec` tool, 30 minutes by default and 2 hours at most.
- Cosign keyless signature of `checksums.txt`, SPDX SBOMs, and build provenance attestations on every release. `install.sh` and `install.ps1` check the signature when `cosign` is installed, and `REQUIRE_SIGNATURE=1` makes it mandatory.
- Dependabot for GitHub Actions and Go modules.

### Changed

- Configuration is read from environment variables only; Viper was removed.
- `kaxa --help` lists every command in one `Commands:` list, whichever providers implement it. Command help splits `Flags:` from `Provider flags:`, and `--provider` names the registered providers.
- The project was renamed from `sbox` to `kaxa`.
- `kaxa create --api` names who can open the URL by provider: Sprites asks for a Sprites account, E2B and Daytona are public, and Docker says nothing, instead of always saying "requires a Sprites account".
- `--api-env` and `api_env` reject names starting with `MODAL_TOKEN_`, `FLY_`, or `SPRITES_` as well as `KAXA_`.
- GitHub Actions are pinned to commit SHAs, the release job runs in the `release` environment with a read-only default token, and the Homebrew token reaches only the step that needs it.
- The Modal base image is pinned by digest.
- Dependency installs after `--sync` and `sync` are tried up to three times when a network error such as an HTTP/2 `GOAWAY` or a connection reset interrupts them.
- Updated `golang.org/x/net` to v0.62.0.

### Security

- gosec SARIF scan in CI.
- `kaxa url <name> public` and `create --running --public` are refused for a sandbox whose URL serves the unauthenticated tmux terminal.
- The MCP server no longer copies arbitrary host environment variables into a service, and it refuses a `sync` whose scope is a home directory or the filesystem root.
- `create --sync` removes credentials from `.git/config`, refuses untracked secret files, and no longer follows symlinks out of the repository.
- Remote command output, provider error bodies, and project files are read with size limits, provider HTTP calls have timeouts, and MCP `exec` has a deadline.
- Names and URLs from the provider are stripped of control characters before they are printed, and only `http(s)` URLs are opened in the browser.
- An API command that starts with an option instead of a binary is rejected.

[Unreleased]: https://github.com/perylemke/kaxa/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/perylemke/kaxa/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/perylemke/kaxa/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/perylemke/kaxa/releases/tag/v0.1.0
