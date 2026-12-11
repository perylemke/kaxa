//go:build live

package upstash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
)

// TestLiveLifecycle talks to the real Upstash Box API and bills compute. It is
// skipped without credentials and never runs in make ci. It confirms the facts
// the provider assumes: the home directory, folder semantics, the created_at
// unit, that restore keeps the source, and that exec wakes a paused Box.
func TestLiveLifecycle(t *testing.T) {
	key := os.Getenv("KAXA_UPSTASH_BOX_API_KEY")
	if key == "" {
		t.Skip("set KAXA_UPSTASH_BOX_API_KEY to run")
	}
	p := New()
	if err := p.Configure(key); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	suffix := time.Now().Format("150405")
	source, target := sandbox.ID("kaxa-live-"+suffix), sandbox.ID("kaxa-live-"+suffix+"-copy")
	t.Cleanup(func() {
		cleanup := context.WithoutCancel(ctx)
		_ = p.Destroy(cleanup, target)
		_ = p.Destroy(cleanup, source)
	})
	if _, err := p.Create(ctx, sandbox.Spec{Name: string(source), Labels: []string{scriptArg0}}); err != nil {
		t.Fatal(err)
	}

	boxID := liveInspectCreated(ctx, t, p, source)
	liveExecFacts(ctx, t, p, source)
	snap := liveSnapshotRestore(ctx, t, p, source, target)
	liveWakeAfterPause(ctx, t, p, source, boxID)
	liveConsole(ctx, t, p, source)
	livePublish(ctx, t, p, source)

	if err := p.DeleteSnapshot(ctx, source, snap.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.Destroy(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := p.Destroy(ctx, source); err != nil {
		t.Fatal(err)
	}
}

// liveInspectCreated returns the Box id after logging what D8 needs.
func liveInspectCreated(ctx context.Context, t *testing.T, p *Provider, source sandbox.ID) string {
	t.Helper()
	// D8: the unit of created_at is not documented. Log the raw value and the
	// parsed time so a wrong seconds/milliseconds guess is visible.
	box, err := findByName(ctx, p.api, string(source))
	if err != nil {
		t.Fatal(err)
	}
	// The raw JSON holds customer data, so only the two timestamps are decoded
	// and logged.
	var stamps struct {
		CreatedAt json.RawMessage `json:"created_at"`
		UpdatedAt json.RawMessage `json:"updated_at"`
	}
	if err := json.Unmarshal([]byte(rawGet(ctx, t, p, "/v2/box/"+url.PathEscape(box.ID))), &stamps); err != nil {
		t.Fatalf("decode box timestamps: %v", err)
	}
	t.Logf("raw created_at=%s updated_at=%s", stamps.CreatedAt, stamps.UpdatedAt)
	detail, err := p.Inspect(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("parsed CreatedAt=%s UpdatedAt=%s", detail.CreatedAt, detail.UpdatedAt)
	return box.ID
}

// liveExecFacts checks the home directory and the Dir semantics.
func liveExecFacts(ctx context.Context, t *testing.T, p *Provider, source sandbox.ID) {
	t.Helper()
	// Fixed test command; no external input reaches the shell.
	var out bytes.Buffer
	err := p.Exec(ctx, source, sandbox.ExecOptions{Command: []string{"sh", "-c", "pwd; id -un; echo $HOME"}, Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("pwd, user, HOME:\n%s", out.String())
	if first, _, _ := strings.Cut(out.String(), "\n"); first != homeDir {
		t.Errorf("working directory = %q, want %s", first, homeDir)
	}

	// Folder semantics: a custom Dir must become the working directory.
	out.Reset()
	err = p.Exec(ctx, source, sandbox.ExecOptions{Command: []string{"pwd"}, Dir: "/tmp", Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("pwd with Dir=/tmp: %q", out.String())
	if got := strings.TrimSpace(out.String()); got != "/tmp" {
		t.Errorf("working directory with Dir=/tmp = %q, want /tmp", got)
	}
}

// liveSnapshotRestore checks that restore keeps the source and creates the target.
func liveSnapshotRestore(ctx context.Context, t *testing.T, p *Provider, source, target sandbox.ID) sandbox.Snapshot {
	t.Helper()
	snap, err := p.Snapshot(ctx, source, "live")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Restore(ctx, sandbox.RestoreRequest{Sandbox: source, Snapshot: snap.ID, Target: target}); err != nil || got != target {
		t.Fatalf("Restore() = %q, %v", got, err)
	}
	if _, err := p.Inspect(ctx, source); err != nil {
		t.Errorf("source sandbox is gone after restore: %v", err)
	}
	if _, err := p.Inspect(ctx, target); err != nil {
		t.Errorf("restored sandbox is missing: %v", err)
	}
	return snap
}

// liveWakeAfterPause pauses the Box and checks that exec wakes it (D6), then
// pauses again and opens the console without any resume call.
func liveWakeAfterPause(ctx context.Context, t *testing.T, p *Provider, source sandbox.ID, boxID string) {
	t.Helper()
	// D6: the pause endpoint is NOT verified and the production client has no
	// pause method, so this raw request lives only in the test. A non-2xx
	// answer skips the check.
	if status := rawPost(ctx, t, p, "/v2/box/"+url.PathEscape(boxID)+"/pause"); status/100 != 2 {
		t.Logf("pause endpoint answered %d; skipping the wake check (endpoint unverified)", status)
		return
	}
	var out bytes.Buffer
	err := p.Exec(ctx, source, sandbox.ExecOptions{Command: []string{"echo", "awake"}, Stdout: &out})
	if err != nil || strings.TrimSpace(out.String()) != "awake" {
		t.Errorf("exec after pause = %q, %v; want the Box to wake", out.String(), err)
	}
	liveConsolePaused(ctx, t, p, source, boxID)
}

// livePublish checks the private preview. The preview token is never logged.
func livePublish(ctx context.Context, t *testing.T, p *Provider, source sandbox.ID) {
	t.Helper()
	p.SetReadiness(2*time.Minute, time.Second)
	argv := []string{"node", "-e", "require('http').createServer((q,s)=>s.end('ok')).listen(8000)"}
	if err := p.PublishAPI(ctx, source, homeDir, 8000, argv, nil); err != nil {
		t.Fatal(err)
	}
	if p.TakePreviewToken(source) == "" {
		t.Error("private preview returned no token")
	}
	if detail, err := p.Inspect(ctx, source); err != nil || detail.URL == "" {
		t.Errorf("Inspect() URL = %q, %v; want a preview URL", detail.URL, err)
	}
}

func rawGet(ctx context.Context, t *testing.T, p *Provider, path string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, defaultBaseURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(headerAPIKey, p.apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("raw GET %s: %v", path, err)
	}
	defer closeBody(t, resp)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		t.Fatalf("raw GET %s: %v", path, err)
	}
	return string(body)
}

func rawPost(ctx context.Context, t *testing.T, p *Provider, path string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, defaultBaseURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(headerAPIKey, p.apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("raw POST %s: %v", path, err)
	}
	defer closeBody(t, resp)
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	return resp.StatusCode
}

// liveConsole checks the console path with fixed commands only: the exit code,
// the shell D2 opens, and an idle session that outlives the 30 s ping interval.
func liveConsole(ctx context.Context, t *testing.T, p *Provider, id sandbox.ID) {
	t.Helper()
	var out bytes.Buffer
	err := p.Exec(ctx, id, sandbox.ExecOptions{
		Command: []string{"sh", "-c", "echo hi; exit 3"},
		TTY:     true,
		Size:    sandbox.TermSize{Rows: 24, Cols: 80},
		Stdout:  &out,
	})
	var exit *sandbox.ExitError
	if !errors.As(err, &exit) || exit.Code != 3 {
		t.Errorf("console exit = %v, want ExitError{3}", err)
	}
	if !strings.Contains(out.String(), "hi") {
		t.Errorf("console stdout = %q, want it to contain hi", out.String())
	}

	// D2: log which shell the ["bash"] console opened.
	// Stdin stays open until the session ends: an EOF would make the console
	// send stdin_close before the shell reads the command.
	out.Reset()
	stdinR, stdinW := io.Pipe()
	go func() {
		// Fixed test command; no external input reaches the shell.
		_, _ = stdinW.Write([]byte("echo $0; exit\n"))
	}()
	err = p.Exec(ctx, id, sandbox.ExecOptions{
		Command: []string{"bash"},
		TTY:     true,
		Size:    sandbox.TermSize{Rows: 24, Cols: 80},
		Stdin:   stdinR,
		Stdout:  &out,
	})
	_ = stdinW.Close()
	_ = stdinR.Close()
	t.Logf("bash console: err=%v output=%q", err, out.String())
	if err != nil || !strings.Contains(out.String(), "bash") {
		t.Errorf("bash console = %q, %v; want exit 0 and the shell name", out.String(), err)
	}

	// D3: stay idle longer than the 30 s ping interval.
	out.Reset()
	err = p.Exec(ctx, id, sandbox.ExecOptions{
		Command: []string{"sh", "-c", "sleep 35; echo idle-ok"},
		TTY:     true,
		Size:    sandbox.TermSize{Rows: 24, Cols: 80},
		Stdout:  &out,
	})
	if err != nil || !strings.Contains(out.String(), "idle-ok") {
		t.Errorf("idle console = %q, %v; want the session to survive", out.String(), err)
	}
}

// liveConsolePaused opens the console on a paused Box and logs whether the
// session woke it (D6). A failure is logged, not fatal: it is the finding.
func liveConsolePaused(ctx context.Context, t *testing.T, p *Provider, id sandbox.ID, boxID string) {
	t.Helper()
	if status := rawPost(ctx, t, p, "/v2/box/"+url.PathEscape(boxID)+"/pause"); status/100 != 2 {
		t.Logf("pause endpoint answered %d; skipping the console wake check", status)
		return
	}
	var out bytes.Buffer
	start := time.Now()
	err := p.Exec(ctx, id, sandbox.ExecOptions{
		Command: []string{"sh", "-c", "echo awake"},
		TTY:     true,
		Size:    sandbox.TermSize{Rows: 24, Cols: 80},
		Stdout:  &out,
	})
	woke := err == nil && strings.Contains(out.String(), "awake")
	t.Logf("console on a paused Box: woke=%t after %s, err=%v", woke, time.Since(start).Round(time.Millisecond), err)
}

func closeBody(t *testing.T, resp *http.Response) {
	t.Helper()
	if err := resp.Body.Close(); err != nil {
		t.Logf("close response body: %v", err)
	}
}
