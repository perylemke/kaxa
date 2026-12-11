package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/perylemke/kaxa/internal/lifecycle"
	"github.com/perylemke/kaxa/internal/sandbox"
)

// These tests replace package-level hooks, so none of them runs in parallel.

func TestMCPHostErrors(t *testing.T) {
	prevHome := mcpCurrentHome
	t.Cleanup(func() { mcpCurrentHome = prevHome })

	mcpCurrentHome = func() (string, error) { return "", errors.New("no home") }
	if _, _, _, err := mcpHost(); err == nil || !strings.Contains(err.Error(), "home directory is unknown") {
		t.Fatalf("lookup failure: err = %v", err)
	}
	mcpCurrentHome = func() (string, error) { return "", nil }
	if _, _, _, err := mcpHost(); err == nil || !strings.Contains(err.Error(), "home directory is unknown") {
		t.Fatalf("empty home: err = %v", err)
	}
}

func TestMCPSyncRootWorkingDirectoryFailures(t *testing.T) {
	prevWD := mcpCurrentWD
	t.Cleanup(func() { mcpCurrentWD = prevWD })
	mcpCurrentWD = func() (string, error) { return "", errors.New("gone") }

	if _, err := mcpSyncRoot("", "/home/me"); err == nil || !strings.Contains(err.Error(), "working directory is unknown") {
		t.Fatalf("empty flag: err = %v", err)
	}
	if _, err := mcpSyncRoot("relative/dir", "/home/me"); err == nil || !strings.Contains(err.Error(), "working directory") {
		t.Fatalf("relative flag: err = %v", err)
	}
}

func TestMCPSyncRootAbsoluteFlagSkipsWorkingDirectory(t *testing.T) {
	prevWD := mcpCurrentWD
	t.Cleanup(func() { mcpCurrentWD = prevWD })
	mcpCurrentWD = func() (string, error) { return "", errors.New("must not be called") }

	dir := t.TempDir()
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := mcpSyncRoot(dir, "/home/someone-else")
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestSyncedRepoDirWithoutLayout(t *testing.T) {
	dir, err := syncedRepoDir(formBareProvider{}, "app")
	if err != nil || dir != "" {
		t.Fatalf("got %q, %v", dir, err)
	}
}

func TestWriteSkippedCommandsSingleRepo(t *testing.T) {
	var b strings.Builder
	res := lifecycle.Result{ID: "box", WorkDir: "/w/app", Skipped: [][]string{{"go", "mod", "download"}, {"npm", "ci"}}}
	writeSkippedCommands(&b, formBareProvider{}, res, []lifecycle.RepoCopy{{Root: t.TempDir(), Repo: "app"}})
	got := b.String()
	for _, want := range []string{
		"kaxa exec box -- sh -c 'cd /w/app && go mod download'",
		"kaxa exec box -- sh -c 'cd /w/app && npm ci'",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestWriteSkippedCommandsManyRepos(t *testing.T) {
	goRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(goRepo, "go.mod"), []byte("module x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyRepo := t.TempDir()
	var b strings.Builder
	copies := []lifecycle.RepoCopy{{Root: goRepo, Repo: "svc"}, {Root: emptyRepo, Repo: "docs"}}
	writeSkippedCommands(&b, formBareProvider{}, lifecycle.Result{ID: "box"}, copies)
	got := b.String()
	if !strings.Contains(got, "kaxa exec box -- sh -c 'cd $HOME/workspace/<repo> && go mod download'") {
		t.Fatalf("missing the go step with the placeholder directory:\n%s", got)
	}
	if strings.Count(got, "kaxa exec") != 1 {
		t.Fatalf("a repository without a toolchain must add no command:\n%s", got)
	}
}

func TestOpenSandboxConsoleNeedsTerminal(t *testing.T) {
	prev := os.Stdin
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = devNull
	t.Cleanup(func() {
		os.Stdin = prev
		_ = devNull.Close()
	})
	err = openSandboxConsole(context.Background(), formBareProvider{}, sandbox.ID("box"), new(strings.Builder), new(strings.Builder))
	if err == nil || !strings.Contains(err.Error(), "requires a terminal") {
		t.Fatalf("err = %v", err)
	}
}
