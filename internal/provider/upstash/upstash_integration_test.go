//go:build integration

package upstash

import (
	"bytes"
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/perylemke/kaxa/internal/sandbox"
)

// TestIntegrationLifecycle runs the whole lifecycle against the in-memory fake:
// create, exec, snapshot, restore into a new Box, publish a private preview,
// inspect, and destroy. It needs no credentials.
func TestIntegrationLifecycle(t *testing.T) {
	p, f := newTestProvider(t)
	p.SetReadiness(time.Second, time.Millisecond)
	ctx := context.Background()
	f.execFn = func(command []string) map[string]any {
		if len(command) > 0 && command[0] == "echo" {
			return map[string]any{wireExit: 0, wireOutput: "ok\n"}
		}
		return map[string]any{wireExit: 0, wireOutput: ""}
	}
	const source, target = sandbox.ID("it-src"), sandbox.ID("it-copy")

	if id, err := p.Create(ctx, sandbox.Spec{Name: string(source), Labels: []string{sandbox.SyncLabel}}); err != nil || id != source {
		t.Fatalf("Create() = %q, %v", id, err)
	}
	assertListed(t, p, source)

	snap := execAndSnapshot(t, p, source)
	restoreAndPublish(t, p, snap, source, target)

	for _, id := range []sandbox.ID{source, target} {
		if err := p.Destroy(ctx, id); err != nil {
			t.Fatalf("Destroy(%q) = %v", id, err)
		}
	}
	if infos, err := p.List(ctx); err != nil || len(infos) != 0 {
		t.Fatalf("List() after destroy = %+v, %v", infos, err)
	}
}

func assertListed(t *testing.T, p *Provider, want ...sandbox.ID) {
	t.Helper()
	infos, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := make([]sandbox.ID, 0, len(infos))
	for _, i := range infos {
		got = append(got, i.ID)
	}
	for _, id := range want {
		if !slices.Contains(got, id) {
			t.Fatalf("List() = %v, want it to contain %q", got, id)
		}
	}
}

func execAndSnapshot(t *testing.T, p *Provider, source sandbox.ID) sandbox.Snapshot {
	t.Helper()
	ctx := context.Background()
	var out bytes.Buffer
	if err := p.Exec(ctx, source, sandbox.ExecOptions{Command: []string{"echo", "ok"}, Stdout: &out}); err != nil || out.String() != "ok\n" {
		t.Fatalf("Exec() = %q, %v", out.String(), err)
	}
	snap, err := p.Snapshot(ctx, source, "checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	snaps, err := p.ListSnapshots(ctx, source)
	if err != nil || len(snaps) != 1 || snaps[0].ID != snap.ID {
		t.Fatalf("ListSnapshots() = %+v, %v; want %q", snaps, err, snap.ID)
	}
	return snap
}

func restoreAndPublish(t *testing.T, p *Provider, snap sandbox.Snapshot, source, target sandbox.ID) {
	t.Helper()
	ctx := context.Background()
	if got, err := p.Restore(ctx, sandbox.RestoreRequest{Sandbox: source, Snapshot: snap.ID, Target: target}); err != nil || got != target {
		t.Fatalf("Restore() = %q, %v", got, err)
	}
	assertListed(t, p, source, target)
	if err := p.PublishAPI(ctx, source, "/workspace/home/app", 8000, []string{"python3", "-m", "http.server", "8000"}, nil); err != nil {
		t.Fatal(err)
	}
	if token := p.TakePreviewToken(source); token == "" {
		t.Fatal("TakePreviewToken() is empty for a private preview")
	}
	detail, err := p.Inspect(ctx, source)
	if err != nil || detail.URL == "" {
		t.Fatalf("Inspect() = %+v, %v; want a URL", detail, err)
	}
}

// TestIntegrationConsole runs Create then a TTY Exec against a fake session
// that echoes stdin to stdout and exits once stdin is closed.
func TestIntegrationConsole(t *testing.T) {
	p, f := newTestProvider(t)
	ctx := context.Background()
	f.mu.Lock()
	f.sessionFn = func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, nil)
		sendStarted(t, conn, 1)
		var got strings.Builder
		for {
			m := readFrame(t, conn, nil)
			if m == nil || m[wireType] == frameStdinEnd {
				break
			}
			data, _ := m["data"].(string)
			raw, _ := base64.StdEncoding.DecodeString(data)
			got.Write(raw)
		}
		sendOutput(t, conn, frameStdout, got.String())
		sendExit(t, conn, 0)
	}
	f.mu.Unlock()
	const id = sandbox.ID("it-console")
	if _, err := p.Create(ctx, sandbox.Spec{Name: string(id)}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := p.Exec(ctx, id, sandbox.ExecOptions{
		Command: []string{"bash"},
		TTY:     true,
		Stdin:   strings.NewReader("exit 0\n"),
		Stdout:  &out,
	})
	if err != nil {
		t.Fatalf("Exec() = %v, want nil", err)
	}
	if out.String() != "exit 0\n" {
		t.Fatalf("stdout = %q, want %q", out.String(), "exit 0\n")
	}
}
