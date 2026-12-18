package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/perylemke/kaxa/internal/lifecycle"
	"github.com/perylemke/kaxa/internal/registry"
	"github.com/perylemke/kaxa/internal/sandbox"
)

func newCreateCmd(reg *registry.Registry) *cobra.Command {
	var keepRunning bool
	var syncWorkspace bool
	var noInstall bool
	var syncDir string
	var exposeAPI bool
	var apiCmd string
	var apiPort int
	var apiEnv []string
	var publicURL bool
	var template string
	var cpu float64
	var memoryMiB int
	var diskPercent int
	var networkBlockAll bool
	var envFlag string
	var envFile string

	cmd := &cobra.Command{
		Use:     "create [name]",
		Aliases: []string{"new"},
		Short:   "Create a sandbox",
		Long: `Create a sandbox on the selected provider.

--sync copies one or more Git repositories into workspace/<repo> on the provider and installs Go, Rust, Python, Node, Ruby (Gemfile), or Clojure (deps.edn) dependencies found at each root. --dir is comma-separated paths; without it, sync uses the current directory once. A subdirectory still copies the whole Git repository. Duplicates or two repos with the same directory name are rejected. A failed copy or install deletes the sandbox.
--running keeps the sandbox up for one hour and opens a tmux session on its URL.
--api publishes one HTTP service on that URL after the copy. It requires --api-cmd and works with Sprites, E2B, Docker, Daytona, Blaxel, Vercel, and Upstash. With --sync, the repository must be an HTTP API; a CLI project is rejected before the sandbox is created. The process must listen on 0.0.0.0 and on --api-port (8000 unless you change it). Together with --running, port 8080 stays with tmux and the URL forwards to the API. A failed publish deletes the sandbox. Create waits until the service is running. If it fails or does not become running within 90s, the sandbox is deleted.
--env sets variables on the sandbox itself, as comma-separated KEY=VALUE entries. A value cannot contain a comma, and a bare KEY is rejected. --env-file reads a dotenv file; blank lines and # comments are ignored, export KEY=VALUE is accepted, and one layer of quotes is removed. There is no interpolation. The same key uses the --env value. These variables are not --api-env: exec and console see them, and with --api the service sees them too, with --api-env winning on the same key.
--api-env sets a variable for that service: KEY=VALUE, or KEY to copy the value from your shell so a secret stays out of the command line. Repeat it for more variables. Values cannot contain commas. HOME, USER, PATH, and KAXA_ names are reserved.
--public makes the Sprites URL reachable without an account, and makes a Blaxel or Upstash preview public. Without it, a Blaxel preview is private and its token is printed once; an Upstash preview is private too, and its bearer token is printed once. A failed Sprites auth change leaves the sandbox in place.
--template starts a sandbox from a template. On E2B it is a template you built with the E2B CLI or SDK, for example one with more memory, and it must have the same user and home as the base template (user, /home/user); without it, kaxa uses KAXA_E2B_TEMPLATE, then base. On Docker it is an image reference that Docker can pull, and it must have the same user and home as the Docker agent images (agent, /home/agent); without it, kaxa uses KAXA_DOCKER_TEMPLATE, then the image of the shell agent. On Daytona it is an image (or snapshot name) that Daytona can start, and it must have the same user and home as the Daytona default image (daytona, /home/daytona); without it, kaxa uses KAXA_DAYTONA_TEMPLATE, then the Daytona default. On Blaxel it is an image reference that must keep the same user and home as blaxel/base-image:latest (root, /root); without it, kaxa uses KAXA_BLAXEL_TEMPLATE, then blaxel/base-image:latest. On Upstash it is a Box runtime: node (the default), python, golang, ruby, or rust, each also with an -alpine suffix (for example python-alpine).
--cpu and --memory request compute for the sandbox (empty means the provider default). Modal accepts fractional CPU and memory in MiB; Docker accepts both with integer CPU only; Blaxel accepts memory only; Vercel accepts CPU only (1 or an even number of vCPUs). Other providers reject these flags.
--disk-percent sets how much of a Blaxel sandbox's memory the filesystem may use, from 10 to 95. Empty uses KAXA_BLAXEL_DISK_PERCENT, then 50. Other providers reject it.
Without a name, a wizard asks for the provider and name, then only the options that provider supports, then sync and API details when those are enabled. In a terminal it uses the alternate screen so the form does not mix with your scrollback; only the result is printed when it finishes.`,
		Example: `  kaxa create --sync my-sprite
  kaxa create --sync --dir ~/projects/api-python my-sprite
  kaxa create --sync --api --public --api-cmd .venv/bin/uvicorn,app.main:app,--host,0.0.0.0,--port,8000 my-sprite
  kaxa create --env LOG_LEVEL=info --env-file .env my-sprite
  kaxa create --sync --api --api-env DATABASE_URL --api-cmd go,run,./cmd/api my-sprite
  kaxa create --provider e2b --template my-big-template --sync my-box
  kaxa create --provider docker --sync my-box
  kaxa create --provider docker --sync --api --api-cmd .venv/bin/uvicorn,app.main:app,--host,0.0.0.0,--port,8000 my-box`,
		Args: atMostOneName("create"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCreate(cmd, reg, args, createFlags{
				Running:   keepRunning,
				Sync:      syncWorkspace,
				NoInstall: noInstall,
				Dir:       syncDir,
				DirSet:    cmd.Flags().Changed("dir"),
				API:       exposeAPI,
				APICmd:    apiCmd,
				APIPort:   apiPort,
				APIEnv:    apiEnv,
				Public:    publicURL,

				Template:        template,
				CPU:             cpu,
				MemoryMiB:       memoryMiB,
				DiskPercent:     diskPercent,
				NetworkBlockAll: networkBlockAll,
				Env:             envFlag,
				EnvFile:         envFile,
			})
		},
	}
	cmd.Flags().BoolVar(&keepRunning, "running", false, "keep the sandbox running for 1 hour and open a tmux terminal in the browser")
	cmd.Flags().BoolVar(&syncWorkspace, "sync", false, "copy the local git repository into the sandbox workspace")
	cmd.Flags().BoolVar(&noInstall, "no-install", false, "with --sync, copy the repository and skip the toolchain and dependency installs")
	cmd.Flags().StringVar(&syncDir, "dir", "", "comma-separated git repo paths to copy with --sync (default: current directory once)")
	cmd.Flags().BoolVar(&exposeAPI, "api", false, "publish an HTTP service on the sandbox URL (requires --api-cmd; Sprites, E2B, Docker, Daytona, Blaxel, Vercel, and Upstash)")
	cmd.Flags().StringVar(&apiCmd, "api-cmd", "", "comma-separated argv; first item is the binary (example: .venv/bin/uvicorn,app.main:app,--host,0.0.0.0,--port,8000)")
	cmd.Flags().IntVar(&apiPort, "api-port", defaultAPIPort, "port for --api; the process must listen on 0.0.0.0 (8080 is reserved with --running)")
	cmd.Flags().StringArrayVar(&apiEnv, "api-env", nil, "environment variable for the --api service: KEY=VALUE, or KEY to copy it from this shell; repeat for more (no commas in values)")
	cmd.Flags().StringVar(&template, "template", "", "template to start the sandbox from (E2B, Docker, Daytona, Blaxel, Vercel, and Upstash; default: KAXA_E2B_TEMPLATE, KAXA_DOCKER_TEMPLATE, KAXA_DAYTONA_TEMPLATE, KAXA_BLAXEL_TEMPLATE, or KAXA_VERCEL_TEMPLATE, then the base image; Upstash takes a Box runtime, node by default)")
	cmd.Flags().BoolVar(&publicURL, "public", false, "make the Sprites URL reachable without authentication, or make a Blaxel or Upstash preview public")
	cmd.Flags().Float64Var(&cpu, "cpu", 0, "CPU cores for the sandbox (Modal, Docker, and Vercel; fractional on Modal; Vercel takes 1 or an even number; omit for the provider default)")
	cmd.Flags().IntVar(&memoryMiB, "memory", 0, "memory for the sandbox in MiB (Modal, Docker, Blaxel; omit for the provider default)")
	cmd.Flags().IntVar(&diskPercent, "disk-percent", 0, "share of Blaxel memory for the filesystem, from 10 to 95 (omit for KAXA_BLAXEL_DISK_PERCENT or 50)")
	cmd.Flags().BoolVar(&networkBlockAll, "block-all-network-access", false, "block all outbound network access from the sandbox (Daytona and Vercel)")
	cmd.Flags().StringVar(&envFlag, "env", "", "comma-separated KEY=VALUE variables for the sandbox (a value cannot contain a comma)")
	cmd.Flags().StringVar(&envFile, "env-file", "", "dotenv file of sandbox variables; --env wins on the same key")
	markProviderFlags(cmd, "running", "api", "api-cmd", "api-port", "api-env", "template", "public", "cpu", "memory", "disk-percent", "block-all-network-access")
	return cmd
}

func runCreate(cmd *cobra.Command, reg *registry.Registry, args []string, flags createFlags) error {
	req, err := resolveCreateRequest(cmd, reg, args, flags, cmd.Flags().Changed("api-port"))
	if err != nil {
		return cancelledOrErr(cmd, err)
	}
	p, err := providerFromCmd(cmd, reg)
	if err != nil {
		return err
	}
	errOut := cmd.ErrOrStderr()
	ctx, stop := signalContext(cmd.Context(), errOut)
	defer stop()
	res, err := lifecycle.Create(ctx, p, req, func(ctx context.Context, label string, task func(context.Context) error) error {
		return runTaskWithSpinner(ctx, errOut, label, task)
	})
	if err != nil {
		return err
	}
	return writeCreated(cmd, p, res.ID, req)
}

func namedCreateRequest(name string, flags createFlags, portSet bool) (createRequest, error) {
	if err := validateCreateComputeFlags(flags.CPU, flags.MemoryMiB); err != nil {
		return createRequest{}, err
	}
	env, err := sandbox.ResolveSandboxEnv(flags.EnvFile, flags.Env)
	if err != nil {
		return createRequest{}, err
	}
	req := createRequest{
		Name: name, Running: flags.Running, Sync: flags.Sync, Template: flags.Template, NoInstall: flags.NoInstall,
		CPU: flags.CPU, MemoryMiB: flags.MemoryMiB, DiskPercent: flags.DiskPercent, NetworkBlockAll: flags.NetworkBlockAll, Env: env,
	}
	if err := applyAPIFlags(&req, flags, portSet); err != nil {
		return createRequest{}, err
	}
	return withRepo(req, flags)
}

func cancelledOrErr(cmd *cobra.Command, err error) error {
	if !errors.Is(err, errCreateCancelled) {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), "create cancelled")
	return err
}

func resolveCreateRequest(cmd *cobra.Command, reg *registry.Registry, args []string, flags createFlags, portSet bool) (createRequest, error) {
	if len(args) == 1 {
		return namedCreateRequest(args[0], flags, portSet)
	}
	cfg, err := configFromContext(cmd.Context())
	if err != nil {
		return createRequest{}, err
	}
	_, providerNames, err := lifecycle.ListTargets(reg, cfg)
	if err != nil {
		return createRequest{}, err
	}
	if cmd.Flags().Changed("provider") && !slices.Contains(providerNames, cfg.Provider) {
		if _, err := lifecycle.ResolveProvider(reg, cfg, cfg.Provider); err != nil {
			return createRequest{}, err
		}
	}
	defaultProvider := cfg.Provider
	if !slices.Contains(providerNames, defaultProvider) {
		defaultProvider = providerNames[0]
		cfg.Provider = defaultProvider
		cmd.SetContext(withConfig(cmd.Context(), cfg))
	}
	wizardProviders := providerNames
	if cmd.Flags().Changed("provider") && slices.Contains(providerNames, cfg.Provider) {
		wizardProviders = []string{cfg.Provider}
	}
	form, err := collectCreateForm(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr(), wizardProviders, defaultProvider, reg.Get, flags, portSet)
	if err != nil {
		return createRequest{}, err
	}
	req := createRequest{
		Name:            form.Name,
		Running:         form.Running,
		Sync:            form.Sync,
		API:             form.API,
		APIPort:         form.APIPort,
		APICmd:          form.APICmd,
		APIEnv:          form.APIEnv,
		Env:             form.Env,
		Public:          form.Public,
		Template:        form.Template,
		NoInstall:       form.NoInstall,
		CPU:             form.CPU,
		MemoryMiB:       form.MemoryMiB,
		DiskPercent:     form.DiskPercent,
		NetworkBlockAll: form.NetworkBlockAll,
	}
	cfg.Provider = form.Provider
	cmd.SetContext(withConfig(cmd.Context(), cfg))
	merged := flags
	merged.Dir = form.Dir
	merged.DirSet = form.DirSet
	return withRepo(req, merged)
}

func writeCreated(cmd *cobra.Command, p sandbox.Provider, id sandbox.ID, req createRequest) error {
	ref := sandboxLabel(p.Name(), id)
	msg := fmt.Sprintf("sandbox %s is ready", ref)
	token := ""
	if cred, ok := p.(sandbox.PreviewCredential); ok {
		token = cred.TakePreviewToken(id)
	}
	if req.Running || req.API || req.Public || token != "" {
		detail, err := p.Inspect(cmd.Context(), id)
		if err != nil {
			return err
		}
		msg = createdMessage(ref, p.Name(), detail, req, token)
		if req.Running && !req.API {
			_ = openBrowserFn(detail.URL)
		}
	}
	return WriteSuccess(cmd.OutOrStdout(), "created", msg)
}
