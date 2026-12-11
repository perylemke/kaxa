package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCPWindowsConfigPaths(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		agent   string
		appData string
		want    []string
		wantErr string
	}{
		{name: "windsurf windows", agent: agentWindsurf, appData: `C:\App`, want: []string{`C:\App\.codeium\windsurf\mcp_config.json`}},
		{name: "windsurf windows without appdata", agent: agentWindsurf, wantErr: "APPDATA"},
		{name: "claude windows without appdata", agent: agentClaude, wantErr: "APPDATA"},
		{name: "claude windows", agent: agentClaude, appData: `C:\App`, want: []string{`C:\App\Claude\claude_desktop_config.json`, `C:\Users\me\.claude.json`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := mcpAgentConfigPaths(tt.agent, `C:\Users\me`, goosWindows, tt.appData)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestMCPConfigPathsRejectUnsupportedOS(t *testing.T) {
	t.Parallel()
	for _, agent := range []string{agentWindsurf, agentClaude} {
		_, err := mcpAgentConfigPaths(agent, "/home/me", "plan9", "")
		if err == nil || !strings.Contains(err.Error(), `unsupported operating system "plan9"`) {
			t.Errorf("%s: err = %v", agent, err)
		}
	}
	if _, err := mcpLogFile("/h", "plan9", ""); err == nil {
		t.Error("mcpLogFile accepted an unsupported OS")
	}
	if _, err := mcpLogFile(`C:\Users\me`, goosWindows, ""); err == nil {
		t.Error("mcpLogFile accepted windows without APPDATA")
	}
}

func TestMCPLogFilePaths(t *testing.T) {
	t.Parallel()
	got, err := mcpLogFile(`C:\Users\me`, goosWindows, `C:\App`)
	if err != nil || got != `C:\App\.kaxa\`+mcpLogFileName {
		t.Fatalf("got %q, %v", got, err)
	}
	got, err = mcpLogFile("/home/me", goosLinux, "")
	if err != nil || got != "/home/me/.kaxa/"+mcpLogFileName {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestMissingAppData(t *testing.T) {
	t.Parallel()
	if err := missingAppData(); err == nil || !strings.Contains(err.Error(), "APPDATA") {
		t.Fatalf("err = %v", err)
	}
}

func TestDirOf(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"/a/b/c.json": "/a/b",
		`C:\a\c.json`: `C:\a`,
		"file.json":   ".",
	}
	for in, want := range tests {
		if got := dirOf(in); got != want {
			t.Errorf("dirOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMergeMCPConfig(t *testing.T) {
	t.Parallel()
	entry := mcpClientEntry{Command: mcpServerKey, Args: []string{"mcp", "start"}}
	t.Run("empty input creates servers object", func(t *testing.T) {
		t.Parallel()
		out, err := mergeMCPConfig(nil, entry)
		if err != nil || !strings.Contains(string(out), `"`+mcpServerKey+`"`) || !bytes.HasSuffix(out, []byte("\n")) {
			t.Fatalf("got %q, %v", out, err)
		}
	})
	t.Run("keeps other servers and keys", func(t *testing.T) {
		t.Parallel()
		out, err := mergeMCPConfig([]byte(`{"theme":"dark","mcpServers":{"other":{"command":"x"}}}`), entry)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"theme"`, `"other"`, `"` + mcpServerKey + `"`} {
			if !strings.Contains(string(out), want) {
				t.Errorf("output lacks %s: %s", want, out)
			}
		}
	})
	t.Run("null servers replaced", func(t *testing.T) {
		t.Parallel()
		if _, err := mergeMCPConfig([]byte(`{"mcpServers":null}`), entry); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("wrong servers type", func(t *testing.T) {
		t.Parallel()
		_, err := mergeMCPConfig([]byte(`{"mcpServers":[]}`), entry)
		if err == nil || !strings.Contains(err.Error(), "mcpServers must be an object") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("invalid JSON", func(t *testing.T) {
		t.Parallel()
		_, err := mergeMCPConfig([]byte(`{nope`), entry)
		if err == nil || !strings.Contains(err.Error(), "not valid JSON") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestWriteMCPConfigErrors(t *testing.T) {
	t.Parallel()
	entry := mcpClientEntry{Command: mcpServerKey}
	dir := t.TempDir()
	if err := writeMCPConfig(dir, entry); err == nil || !strings.Contains(err.Error(), "read agent config") {
		t.Fatalf("reading a directory: err = %v", err)
	}
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMCPConfig(filepath.Join(blocker, "sub", "mcp.json"), entry); err == nil {
		t.Fatal("expected an error when the parent is a file")
	}
}

func TestInputIsTTYRejectsNonFile(t *testing.T) {
	t.Parallel()
	if inputIsTTY(strings.NewReader("y")) {
		t.Fatal("a string reader is not a terminal")
	}
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if inputIsTTY(f) {
		t.Fatal("/dev/null is not a terminal")
	}
}

func TestSkippedDir(t *testing.T) {
	t.Parallel()
	if got := skippedDir(""); got != "$HOME/workspace/<repo>" {
		t.Fatalf("got %q", got)
	}
	if got := skippedDir("/w/app"); got != "/w/app" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatRelativeTime(t *testing.T) {
	t.Parallel()
	if got := formatRelativeTime(time.Time{}); got != "" {
		t.Fatalf("zero time = %q", got)
	}
	if got := formatRelativeTime(time.Now().Add(-time.Hour)); !strings.HasSuffix(got, " ago") {
		t.Fatalf("got %q", got)
	}
}

func TestValidateCreateInputs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := filepath.Join(dir, "good.env")
	if err := os.WriteFile(good, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateCreateEnvFileInput("  "); err != nil {
		t.Errorf("blank path: %v", err)
	}
	if err := validateCreateEnvFileInput(good); err != nil {
		t.Errorf("good file: %v", err)
	}
	if err := validateCreateEnvFileInput(filepath.Join(dir, "missing.env")); err == nil {
		t.Error("missing env file accepted")
	}
	if err := validateCreateAPIEnvInput("   "); err != nil {
		t.Errorf("blank api env: %v", err)
	}
	if err := validateCreateAPIEnvInput("A=1"); err != nil {
		t.Errorf("literal api env: %v", err)
	}
}

func TestCheckDockerFormComputeFlagPairs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		flags   createFlags
		wantErr bool
	}{
		{name: "no flags", flags: createFlags{}},
		{name: "valid pair", flags: createFlags{CPU: 2, MemoryMiB: 4096}},
		{name: "cpu only fills default memory", flags: createFlags{CPU: 2}},
		{name: "memory only fills default cpu", flags: createFlags{MemoryMiB: 4096}},
		{name: "invalid pair", flags: createFlags{CPU: 3, MemoryMiB: 4096}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := checkDockerFormComputeFlagPairs(tt.flags)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
