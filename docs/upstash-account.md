# Upstash Box API key

The `upstash` provider runs sandboxes on [Upstash Box](https://upstash.com). Upstash Box has no Go SDK, so kaxa calls its REST API with its own client, using only the Go standard library. It needs one API key, and the key lives in the environment. kaxa does not read any other Upstash login or config file.

## Create an account

1. Open [upstash.com](https://upstash.com) and sign up.
2. Open the Upstash Console and go to Box. Boxes belong to your account, and Upstash bills the account, not kaxa.

## Create an API key

1. In the Upstash Console, open Box and create an API key.
2. Copy the key. It looks like `box_...`.

Treat the key as a secret. Do not commit it, put it in a flag, or paste it into an issue or pull request. The key goes only in the request authorization and is kept out of output and error messages.

## Configure kaxa

```bash
export KAXA_UPSTASH_BOX_API_KEY='abx_paste-the-key'
export KAXA_DEFAULT_PROVIDER=upstash
```

`KAXA_DEFAULT_PROVIDER` is optional. You can pass `--provider upstash` on each command instead. Without the key, the provider is not available.

| Variable | Meaning |
| --- | --- |
| `KAXA_UPSTASH_BOX_API_KEY` | Upstash Box API key (`abx_...`) |

Check that the key works:

```bash
kaxa list --provider upstash
```

An empty account prints `no sandboxes created`.

## Runtime and size

`create` starts a Box with the `node` runtime by default. `--template` picks the runtime instead: `node`, `python`, `golang`, `ruby`, or `rust`, and each has an `-alpine` variant (for example `python-alpine`).

```bash
kaxa create --provider upstash my-box                    # node runtime
kaxa create --provider upstash --template python my-box  # python runtime
```

Every Box uses size `small`: 2 vCPU, 4 GB of memory, and 10 GB of disk. kaxa does not choose a size, and there is no size flag.

## What works on Upstash

`create` (with `--template` and `--api`), `list`, `exec`, `console` (and `ssh`), `snapshot`, and `destroy`. `create --sync`, `sync`, `restart`, and `upgrade` are not available. `kaxa url` does not exist for this provider, and URL auth cannot be changed later.

## How sandboxes live

- Boxes are named. kaxa uses the sandbox name as the Box name, and it tags every Box it creates with the label `kaxa-managed`. kaxa only lists and destroys Boxes with that label. A name already in use is refused before the create.
- Boxes are created with `keep_alive` off, so a Box pauses on its own when it is idle. The idle time before a pause is one hour on the free plan and six hours on a paid plan.
- The next `exec` wakes a paused Box. kaxa does not pause or resume a Box itself.
- `exec` passes each argument as a separate argv item, so a space, a quote, or `$(...)` stays one argument. Use `sh -c` for pipes.
- `exec` does not read stdin. If you pipe data into `kaxa exec`, kaxa rejects the command before it reaches the API. Use `< /dev/null` when the command does not need input.

```bash
kaxa exec my-box -- ls -la < /dev/null
```

- `console` (and `ssh`) opens the Box's interactive shell over a WebSocket. See [kaxa console](console.md#upstash). Run one-off commands with `exec`.

## Sandbox URLs

`create --api` publishes one HTTP service on the preview URL that Upstash returns for the port, such as `https://{box-id}-{port}.box.upstash.dev`. The preview is private by default. kaxa prints a bearer token once on create; send it in the `Authorization` header to reach the service.

`create --api --public` makes the preview open to anyone with the URL, and no token is printed. Destroy the sandbox when you are done.

The process must listen on `0.0.0.0` and on the port it was created with.

## Snapshots

`snapshot create` saves the Box as a snapshot. Snapshots are listed per Box, because Upstash has no account-wide snapshot list. `snapshot restore` does not change the source. It needs `--to <new-name>` and creates a new sandbox from the snapshot, and the source sandbox keeps running.

```bash
kaxa snapshot create my-box --comment "before the migration"
kaxa snapshot restore my-box <snapshot-id> --to my-box-copy --provider upstash
```

`destroy` also deletes every snapshot of that Box. This is irreversible, and kaxa cannot list those snapshots afterwards, so check them with `kaxa snapshot list my-box` before you destroy the Box. A snapshot holds everything in the Box, including secrets written there. See [snapshot](snapshot.md).

Command manuals are in the [docs index](README.md).
