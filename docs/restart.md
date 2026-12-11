# kaxa restart

Restart a sandbox.

```bash
kaxa restart [name]
```

With a name, restart asks `[y/N]` and then restarts that sandbox. Answering no prints `restart cancelled` and does not call the provider.

Without a name, restart opens a picker. Choose a number or a name from the list, confirm `[y/N]`, and the sandbox restarts. `q` cancels the picker.

```bash
kaxa restart my-sprite
kaxa restart
```

Restart on Vercel stops the sandbox, which saves its filesystem, and resumes it; running processes do not survive. Restart is not available for Modal, Blaxel, or Upstash. A Modal sandbox cannot be rebooted in place, and Blaxel standby is not a restart: a deployed sandbox already resumes with its files and processes. An archived Blaxel sandbox is a different state; bring it back with [unarchive](unarchive.md). kaxa says so and lists the providers that support restart, such as Sprites, E2B, Docker, and Daytona.

On E2B, restart pauses the sandbox and boots it again from its disk. Files stay; running processes, including a service published with `--api`, stop. Start the service again with `exec`. See [E2B account and API key](e2b-account.md).

On Docker, restart stops the sandbox through the API and starts it again. Files stay; running processes, including a service published with `--api`, stop. Start the service again with `exec`. See [Docker Sandboxes](docker-account.md).

Upstash has no restart. A Box pauses on its own when it is idle, and the next `exec` wakes it. See [Upstash](upstash-account.md).
