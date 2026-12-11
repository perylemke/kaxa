package upstash

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const execRoute = "POST /v2/box/{id}/exec"

func execProvider(t *testing.T) (*Provider, *fakeUpstash) {
	t.Helper()
	p, f := newTestProvider(t)
	if _, err := p.Create(t.Context(), sandbox.Spec{Name: "dev"}); err != nil {
		t.Fatal(err)
	}
	return p, f
}

func TestExecSendsArgvAndFolder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		argv       []string
		dir        string
		wantFolder string
	}{
		{"plain argv, default folder", []string{"ls", "-la"}, "", "/workspace/home"},
		{"special characters stay one arg", []string{"echo", "a b; rm -rf $HOME `id`"}, "", "/workspace/home"},
		{"custom folder is cleaned", []string{"pwd"}, "/srv/app/", "/srv/app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := execProvider(t)
			err := p.Exec(t.Context(), "dev", sandbox.ExecOptions{Command: tt.argv, Dir: tt.dir})
			if err != nil {
				t.Fatal(err)
			}
			body := f.body(execRoute, 0)
			raw, _ := body["command"].([]any)
			got := make([]string, 0, len(raw))
			for _, a := range raw {
				s, _ := a.(string)
				got = append(got, s)
			}
			if !slices.Equal(got, tt.argv) {
				t.Fatalf("command = %q, want %q", got, tt.argv)
			}
			if body["folder"] != tt.wantFolder {
				t.Fatalf("folder = %v, want %q", body["folder"], tt.wantFolder)
			}
		})
	}
}

func TestExecRefusals(t *testing.T) {
	t.Parallel()
	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pipeR.Close(); _ = pipeW.Close() })
	tests := []struct {
		name    string
		opts    sandbox.ExecOptions
		wantErr string
		wantIs  error
		hint    bool
	}{
		{name: "empty command", opts: sandbox.ExecOptions{}, wantErr: "empty command"},
		{name: "relative dir", opts: sandbox.ExecOptions{Command: []string{"ls"}, Dir: "rel"}, wantErr: "absolute"},
		{name: "pipe stdin", opts: sandbox.ExecOptions{Command: []string{"cat"}, Stdin: pipeR}, wantErr: "does not read stdin", hint: true},
		{name: "reader stdin", opts: sandbox.ExecOptions{Command: []string{"cat"}, Stdin: strings.NewReader("x")}, wantErr: "does not read stdin", hint: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := execProvider(t)
			err := p.Exec(t.Context(), "dev", tt.opts)
			if err == nil {
				t.Fatal("want error")
			}
			if tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Fatalf("err = %v, want %v", err, tt.wantIs)
			}
			if tt.hint {
				if ue, ok := errors.AsType[*usererr.Error](err); !ok || !strings.Contains(ue.Hint, "/dev/null") {
					t.Fatalf("want a hint naming /dev/null, got %v", err)
				}
			}
			if n := f.calls(execRoute); n != 0 {
				t.Fatalf("API called %d times, want 0", n)
			}
		})
	}
}

func TestExecAcceptsNoInput(t *testing.T) {
	t.Parallel()
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() })
	p, _ := execProvider(t)
	for _, in := range []*os.File{nil, devNull} {
		opts := sandbox.ExecOptions{Command: []string{"true"}}
		if in != nil {
			opts.Stdin = in
		}
		if err := p.Exec(t.Context(), "dev", opts); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExecOutputAndExit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name               string
		reply              map[string]any
		wantOut, wantErrW  string
		wantCode           int
		nilOut, nilErrSink bool
	}{
		{name: "streams stay apart", reply: map[string]any{wireExit: 0, wireOutput: "out\n", wireError: "warn\n"}, wantOut: "out\n", wantErrW: "warn\n"},
		{name: "exit code 3", reply: map[string]any{wireExit: 3, wireOutput: "o", wireError: "e"}, wantOut: "o", wantErrW: "e", wantCode: 3},
		{name: "nil writers are skipped", reply: map[string]any{wireExit: 0, wireOutput: "o", wireError: "e"}, nilOut: true, nilErrSink: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := execProvider(t)
			f.mu.Lock()
			f.execReply = tt.reply
			f.mu.Unlock()
			var out, errW bytes.Buffer
			opts := sandbox.ExecOptions{Command: []string{"x"}}
			if !tt.nilOut {
				opts.Stdout = &out
			}
			if !tt.nilErrSink {
				opts.Stderr = &errW
			}
			err := p.Exec(t.Context(), "dev", opts)
			if tt.wantCode != 0 {
				if ee, ok := errors.AsType[*sandbox.ExitError](err); !ok || ee.Code != tt.wantCode {
					t.Fatalf("err = %v, want ExitError{%d}", err, tt.wantCode)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.wantOut || errW.String() != tt.wantErrW {
				t.Fatalf("stdout %q stderr %q, want %q %q", out.String(), errW.String(), tt.wantOut, tt.wantErrW)
			}
		})
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("sink closed") }

func TestExecWriteFailure(t *testing.T) {
	t.Parallel()
	p, f := execProvider(t)
	f.mu.Lock()
	f.execReply = map[string]any{wireExit: 0, wireOutput: "o", wireError: "e"}
	f.mu.Unlock()
	for _, opts := range []sandbox.ExecOptions{
		{Command: []string{"x"}, Stdout: failWriter{}},
		{Command: []string{"x"}, Stderr: failWriter{}},
	} {
		if err := p.Exec(t.Context(), "dev", opts); err == nil || !strings.Contains(err.Error(), "sink closed") {
			t.Fatalf("err = %v, want sink closed", err)
		}
	}
}

func TestExecErrors(t *testing.T) {
	t.Parallel()
	t.Run("missing box", func(t *testing.T) {
		t.Parallel()
		p, f := execProvider(t)
		err := p.Exec(t.Context(), "nope", sandbox.ExecOptions{Command: []string{"ls"}})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
		if f.calls(execRoute) != 0 {
			t.Fatal("exec called for a missing box")
		}
	})
	t.Run("api error", func(t *testing.T) {
		t.Parallel()
		p, f := execProvider(t)
		f.setFailure(execRoute, 500)
		err := p.Exec(t.Context(), "dev", sandbox.ExecOptions{Command: []string{"ls"}})
		if _, ok := errors.AsType[*APIError](err); !ok {
			t.Fatalf("err = %v, want APIError", err)
		}
	})
	t.Run("api error with key is redacted", func(t *testing.T) {
		t.Parallel()
		p := NewWithClient(keyLeakClient{}, testKey)
		err := p.Exec(t.Context(), "dev", sandbox.ExecOptions{Command: []string{"ls"}})
		if err == nil || strings.Contains(err.Error(), testKey) {
			t.Fatalf("err = %v, want it without the key", err)
		}
	})
	t.Run("not configured", func(t *testing.T) {
		t.Parallel()
		err := New().Exec(t.Context(), "dev", sandbox.ExecOptions{Command: []string{"ls"}})
		if !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("err = %v, want ErrNotConfigured", err)
		}
	})
}

// keyLeakClient finds the Box, then fails exec with the key in the message.
type keyLeakClient struct{ apiClient }

func (keyLeakClient) List(_ context.Context, _ string) ([]Box, error) {
	return []Box{{ID: "box-1", Name: "dev"}}, nil
}

func (keyLeakClient) Exec(context.Context, string, []string, string) (ExecResult, error) {
	return ExecResult{}, errors.New("boom " + testKey)
}
