# kaxa exec

Run a command in a sandbox. This works for Sprites, Modal, E2B, Docker, Daytona, Blaxel, Vercel, and Upstash.

```bash
kaxa exec <name> <command> [args...]
```

`exec` always runs the command you pass. For an interactive shell, use [kaxa console](console.md).

```bash
kaxa exec my-sprite -- ls -la
```

The remote exit code is the kaxa exit code, from 0 through 255. Ctrl+C stops the command and exits with 130; a second Ctrl+C ends kaxa at once.

On a sandbox created with `--sync`, the command starts in `/home/sprite/workspace`. Other sandboxes start in the sprite home. The toolchain `PATH` is set either way. On Modal, a sandbox created with `--sync` runs the command as the `modal` user in `/home/modal/workspace`.

## E2B

Pick the provider with `--provider e2b` or `KAXA_DEFAULT_PROVIDER=e2b`. A paused sandbox is resumed first, which takes a second or two.

```bash
kaxa --provider e2b exec my-box -- ls -la
```

Standard output, standard error, and standard input are passed through, and the remote exit code is the kaxa exit code. Commands run as `user`, starting in `/home/user/workspace` with `--sync` and in `/home/user` without it. The toolchain `PATH` is set either way. The command is not run through a shell; use `sh -c` for pipes.

## Docker

Pick the provider with `--provider docker` or `KAXA_DEFAULT_PROVIDER=docker`. kaxa starts a stopped sandbox, extends its time to live, and runs the command through the process API of the sandbox.

```bash
kaxa --provider docker exec my-box -- ls -la
```

Standard output, standard error, and standard input are passed through, and the remote exit code is the kaxa exit code. Commands run as `agent`, starting in `/home/agent/workspace` with `--sync` and where the image starts without it. The toolchain `PATH` is set either way. The command is not run through a shell; use `sh -c` for pipes. Cloud compute is billed to your Docker subscription while the sandbox runs.

## Daytona

Pick the provider with `--provider daytona` or `KAXA_DEFAULT_PROVIDER=daytona`. kaxa starts a stopped sandbox and runs the command in the sandbox through the Daytona SDK. Input from stdin is read in full and handed to the command as a file (up to 64 MiB), so a command cannot read input typed later.

```bash
kaxa --provider daytona exec my-box -- ls -la
```

Standard output, standard error, and standard input are passed through, and the remote exit code is the kaxa exit code. Commands run as `daytona`, starting in `/home/daytona/workspace` with `--sync` and where the image starts without it. The toolchain `PATH` is set either way. The command is not run through a shell; use `sh -c` for pipes. Daytona bills the account while the sandbox runs.

## Blaxel

Pick the provider with `--provider blaxel` or `KAXA_DEFAULT_PROVIDER=blaxel`. A sandbox in standby wakes for the command. An archived sandbox is left archived, and the command fails.

```bash
kaxa --provider blaxel exec my-box -- ls -la
```

Standard output and standard error are streamed, and standard input is sent when it is not a terminal. The remote exit code is the kaxa exit code. Commands run as `root`, starting in `/root/workspace` with `--sync` and in `/root` without it. The toolchain `PATH` is set either way. The process API takes one command string, so kaxa quotes every argument and a space, a quote, or `$(...)` stays one argument. Use `sh -c` for pipes. For an interactive shell, use [kaxa console](console.md#blaxel). Blaxel bills the workspace while the sandbox runs.

## Modal

Pick the provider with `--provider modal` or `KAXA_DEFAULT_PROVIDER=modal`. The sandbox must be running; a finished sandbox is reported as not found.

```bash
kaxa --provider modal exec my-box -- ls -la
kaxa --provider modal exec my-box -- sh -c "echo hi; echo oops >&2"
```

Standard output, standard error, and standard input are passed through, and the remote exit code is the kaxa exit code. A sandbox created without `--sync` runs the command as root in the image's default directory (the root of `debian:bookworm-slim`). With `--sync`, it runs as the `modal` user in `/home/modal/workspace`; see [create](create.md#sync-on-modal).

## Vercel

Pick the provider with `--provider vercel`. A stopped sandbox resumes for the command. Standard output and standard error are streamed, and standard input is sent when it is not a terminal. The remote exit code is the kaxa exit code. Commands run as `vercel-sandbox`, starting in `/vercel/sandbox/workspace` with `--sync` and in `/vercel/sandbox` without it. The toolchain `PATH` is set. Each argument stays one argument. Use `sh -c` for pipes. For an interactive shell, use [kaxa console](console.md#vercel).

```bash
kaxa --provider vercel exec my-box -- ls -la
```

## Upstash

Pick the provider with `--provider upstash` or `KAXA_DEFAULT_PROVIDER=upstash`. A paused Box wakes for the command.

```bash
kaxa --provider upstash exec my-box -- ls -la < /dev/null
```

Each argument is one argv item, so a space, a quote, or `$(...)` stays one argument. Use `sh -c` for pipes. `exec` does not read stdin: piped input is rejected before any request is sent, so add `< /dev/null` when the command needs no input. For an interactive shell, use [kaxa console](console.md#upstash).
