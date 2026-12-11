package upstash

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const (
	defaultAPIReadyTimeout  = 90 * time.Second
	defaultAPIReadyInterval = time.Second
	previewTokenBytes       = 32

	// authBearer is the Auth shown for a private preview. The token is never shown.
	authBearer = "bearer"

	// startScript runs the service in the background. Everything that comes from
	// the user is a positional argument: $1 is the directory, the rest is the
	// command, optionally behind env. None of it is part of the script text.
	startScript = `cd "$1" && shift && nohup "$@" >/tmp/kaxa-api.log 2>&1 </dev/null &`

	// probeScript succeeds when something listens on port $1. Alpine runtimes
	// have no bash, so it falls back to nc. The port is a validated integer.
	probeScript = `if command -v bash >/dev/null 2>&1; then ` +
		`bash -c 'exec 3<>"/dev/tcp/127.0.0.1/$1"' kaxa "$1"; ` +
		`else nc -z 127.0.0.1 "$1"; fi`

	scriptArg0 = "kaxa"
)

// SupportsPublicPreview marks Upstash as able to open a public API preview.
func (p *Provider) SupportsPublicPreview() {}

// SetReadiness sets how long PublishAPI waits for the service to listen.
// Tests use it to avoid long waits.
func (p *Provider) SetReadiness(timeout, interval time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.apiReadyTimeout, p.apiReadyInterval = timeout, interval
}

func (p *Provider) apiReadiness() (timeout, interval time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	timeout, interval = p.apiReadyTimeout, p.apiReadyInterval
	if timeout <= 0 {
		timeout = defaultAPIReadyTimeout
	}
	if interval <= 0 {
		interval = defaultAPIReadyInterval
	}
	return timeout, interval
}

// PublishAPI starts an HTTP service in workDir, waits until it listens on port,
// and opens a preview for it. The preview is private (bearer token) unless the
// context was marked public. A private preview's token is kept until
// TakePreviewToken reads it once.
func (p *Provider) PublishAPI(ctx context.Context, id sandbox.ID, workDir string, port int, argv, env []string) error {
	if err := validateName(string(id)); err != nil {
		return err
	}
	if err := validateAPIWorkDir(workDir); err != nil {
		return err
	}
	if err := validateAPIPort(port); err != nil {
		return err
	}
	if err := validateAPIArgv(argv); err != nil {
		return err
	}
	if err := validateAPIEnv(env); err != nil {
		return err
	}
	api, secrets, err := p.clients()
	if err != nil {
		return err
	}
	token := ""
	if !sandbox.APIPublicFrom(ctx) {
		if token, err = newPreviewToken(); err != nil {
			return fmt.Errorf("upstash: generate preview token: %w", err)
		}
		secrets = append(secrets, token)
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return userErr(err, string(id), secrets...)
	}
	if err := p.startService(ctx, api, b.ID, workDir, port, argv, env); err != nil {
		return userErr(err, string(id), secrets...)
	}
	if _, err := api.CreatePreview(ctx, b.ID, port, token); err != nil {
		return userErr(err, string(id), secrets...)
	}
	p.rememberPreviewToken(id, token)
	return nil
}

// TakePreviewToken returns the private preview token of id and forgets it.
// A public preview, or a second read, returns an empty string.
func (p *Provider) TakePreviewToken(id sandbox.ID) string {
	v, ok := p.previewTokens.LoadAndDelete(string(id))
	if !ok {
		return ""
	}
	token, _ := v.(string)
	return token
}

func (p *Provider) rememberPreviewToken(id sandbox.ID, token string) {
	if token == "" {
		p.previewTokens.Delete(string(id))
		return
	}
	p.previewTokens.Store(string(id), token)
}

func newPreviewToken() (string, error) {
	buf := make([]byte, previewTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// startService launches the service and polls until the port accepts connections.
func (p *Provider) startService(ctx context.Context, api apiClient, boxID, workDir string, port int, argv, env []string) error {
	cmd := []string{"sh", "-c", startScript, scriptArg0, workDir}
	if len(env) > 0 {
		cmd = append(cmd, "env")
		cmd = append(cmd, env...)
	}
	cmd = append(cmd, argv...)
	res, err := api.Exec(ctx, boxID, cmd, homeDir)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return usererr.New(
			"api service did not start (exit status "+strconv.Itoa(res.ExitCode)+")",
			"check the command and the directory",
		)
	}
	timeout, interval := p.apiReadiness()
	readyCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	probe := []string{"sh", "-c", probeScript, scriptArg0, strconv.Itoa(port)}
	for {
		res, err := api.Exec(readyCtx, boxID, probe, homeDir)
		if err == nil && res.ExitCode == 0 {
			return nil
		}
		if err != nil && readyCtx.Err() == nil {
			return err
		}
		select {
		case <-readyCtx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return usererr.New("api service did not start listening",
				"check the command and the port, listen on 0.0.0.0, and read /tmp/kaxa-api.log in the sandbox")
		case <-time.After(interval):
		}
	}
}

func validateAPIPort(port int) error {
	if port < minAPIPort || port > maxAPIPort {
		return usererr.New(
			fmt.Sprintf("invalid api port %d for upstash", port),
			fmt.Sprintf("use a port from %d to %d", minAPIPort, maxAPIPort),
		)
	}
	return nil
}

func validateAPIWorkDir(dir string) error {
	if dir == homeDir {
		return nil
	}
	rest, ok := strings.CutPrefix(dir, homeDir+"/")
	if !ok {
		return usererr.New(fmt.Sprintf("invalid api directory %q", dir), "use the home directory or a workspace repository")
	}
	return validateRepoDir(rest)
}

func validateAPIArgv(argv []string) error {
	if len(argv) == 0 {
		return usererr.New("api command is required", "pass --api-cmd with comma-separated argv")
	}
	if strings.HasPrefix(argv[0], "-") || strings.Contains(argv[0], "=") {
		return usererr.New("api command must start with a binary", "put the binary first in --api-cmd")
	}
	if slices.Contains(argv, "") {
		return usererr.New("api command has an empty argument", "separate argv with commas and omit empty items")
	}
	return nil
}

// validateAPIEnv is a last check of the variables. The error names no value,
// which can be a secret.
func validateAPIEnv(env []string) error {
	for _, entry := range env {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || !sandbox.ValidEnvKey(key) || strings.ContainsAny(entry, "\n\r\x00") {
			return usererr.New("invalid api env entry", "use KEY=VALUE without line breaks")
		}
	}
	return nil
}
