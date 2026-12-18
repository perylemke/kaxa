package upstash

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const (
	sessionRoute = "GET /v2/box/{id}/exec-session"
	fixedScript  = "if command -v bash >/dev/null 2>&1; then exec bash -i; fi; exec sh -i"
	waitFor      = 5 * time.Second
)

// consoleProvider returns a provider with one Box ("dev") whose sessions run fn.
func consoleProvider(t *testing.T, fn func(t *testing.T, conn *websocket.Conn, boxID string)) (*Provider, *fakeUpstash) {
	t.Helper()
	p, f := execProvider(t)
	f.mu.Lock()
	f.sessionFn = fn
	f.mu.Unlock()
	return p, f
}

func ttyOpts(out *bytes.Buffer) sandbox.ExecOptions {
	return sandbox.ExecOptions{Command: []string{shellBash}, TTY: true, Stdout: out}
}

func strs(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, a := range raw {
		s, _ := a.(string)
		out = append(out, s)
	}
	return out
}

func TestConsoleStartFrame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		opts     sandbox.ExecOptions
		wantArgv []string
		wantCwd  string
		wantRows any
		wantCols any
	}{
		{
			name: "bash becomes the fixed shell script", opts: sandbox.ExecOptions{Command: []string{shellBash}},
			wantArgv: []string{"sh", "-c", fixedScript}, wantCwd: defaultExecDir,
		},
		{
			name: "other command is passed as argv", opts: sandbox.ExecOptions{Command: []string{"top", "-b"}},
			wantArgv: []string{"top", "-b"}, wantCwd: defaultExecDir,
		},
		{
			name: "bash with an argument is not rewritten", opts: sandbox.ExecOptions{Command: []string{"bash", "-c", "ls"}},
			wantArgv: []string{"bash", "-c", "ls"}, wantCwd: defaultExecDir,
		},
		{
			name: "custom dir and size", opts: sandbox.ExecOptions{
				Command: []string{"sh"}, Dir: "/srv/app/", Size: sandbox.TermSize{Rows: 30, Cols: 100},
			},
			wantArgv: []string{"sh"}, wantCwd: "/srv/app", wantRows: float64(30), wantCols: float64(100),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var log frameLog
			p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, &log)
				sendStarted(t, conn, 7)
				sendExit(t, conn, 0)
			})
			tt.opts.TTY = true
			if err := p.Exec(t.Context(), "dev", tt.opts); err != nil {
				t.Fatal(err)
			}
			frames := log.all()
			if len(frames) != 1 {
				t.Fatalf("frames = %v, want one start", frames)
			}
			m := frames[0]
			if got := strs(m["argv"]); !slices.Equal(got, tt.wantArgv) {
				t.Fatalf("argv = %q, want %q", got, tt.wantArgv)
			}
			if m["tty"] != true || m["cwd"] != tt.wantCwd {
				t.Fatalf("tty/cwd = %v/%v, want true/%s", m["tty"], m["cwd"], tt.wantCwd)
			}
			if _, has := m["cmd"]; has {
				t.Fatal("start frame has a cmd field")
			}
			if m["rows"] != tt.wantRows || m["cols"] != tt.wantCols {
				t.Fatalf("rows/cols = %v/%v, want %v/%v", m["rows"], m["cols"], tt.wantRows, tt.wantCols)
			}
			if got := strs(m["env"]); !slices.Equal(got, []string{"TERM=xterm-256color"}) {
				t.Fatalf("env = %q", got)
			}
		})
	}
}

func TestConsoleTTYIsNotUnsupported(t *testing.T) {
	t.Parallel()
	p, f := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, nil)
		sendStarted(t, conn, 1)
		sendExit(t, conn, 0)
	})
	err := p.Exec(t.Context(), "dev", sandbox.ExecOptions{Command: []string{"sh"}, TTY: true})
	if errors.Is(err, sandbox.ErrUnsupported) || err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if n := f.calls(sessionRoute); n != 1 {
		t.Fatalf("session opened %d times, want 1", n)
	}
	if n := f.calls(execRoute); n != 0 {
		t.Fatalf("REST exec called %d times, want 0", n)
	}
}

// gatedReader fails the test when it is read before the server sent started.
type gatedReader struct {
	t       *testing.T
	started *atomic.Bool
	data    *strings.Reader
}

func (g *gatedReader) Read(b []byte) (int, error) {
	if !g.started.Load() {
		g.t.Error("stdin read before started")
	}
	return g.data.Read(b)
}

func TestConsoleStdin(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
	}{
		{"short", "echo hi\n"},
		{"larger than one chunk", strings.Repeat("x", 10000)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var started atomic.Bool
			var log frameLog
			p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, &log)
				started.Store(true)
				sendStarted(t, conn, 1)
				var got strings.Builder
				for {
					m := readFrame(t, conn, &log)
					if m == nil || m[wireType] == frameStdinEnd {
						break
					}
					data, _ := m["data"].(string)
					raw, _ := base64.StdEncoding.DecodeString(data)
					if len(raw) > stdinChunk {
						t.Errorf("chunk of %d bytes, want at most %d", len(raw), stdinChunk)
					}
					got.WriteString(string(raw))
				}
				sendOutput(t, conn, frameStdout, got.String())
				sendExit(t, conn, 0)
			})
			var out bytes.Buffer
			opts := ttyOpts(&out)
			opts.Stdin = &gatedReader{t: t, started: &started, data: strings.NewReader(tt.input)}
			if err := p.Exec(t.Context(), "dev", opts); err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.input {
				t.Fatalf("echoed %d bytes, want %d", out.Len(), len(tt.input))
			}
			closes := 0
			for _, m := range log.all() {
				if m[wireType] == frameStdinEnd {
					closes++
				}
			}
			if closes != 1 {
				t.Fatalf("stdin_close sent %d times, want 1", closes)
			}
		})
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestConsoleStdinErrorEndsOnlyThePump(t *testing.T) {
	t.Parallel()
	var log frameLog
	p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, &log)
		sendStarted(t, conn, 1)
		sendOutput(t, conn, frameStdout, "ok")
		sendExit(t, conn, 0)
	})
	var out bytes.Buffer
	opts := ttyOpts(&out)
	opts.Stdin = errReader{errors.New("broken terminal")}
	if err := p.Exec(t.Context(), "dev", opts); err != nil || out.String() != "ok" {
		t.Fatalf("err = %v, out = %q", err, out.String())
	}
}

func TestConsoleResize(t *testing.T) {
	t.Parallel()
	var log frameLog
	p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, &log)
		sendStarted(t, conn, 1)
		for n := 0; n < 2; {
			m := readFrame(t, conn, &log)
			if m == nil {
				return
			}
			if m[wireType] == frameResize {
				n++
			}
		}
		sendExit(t, conn, 0)
	})
	ch := make(chan sandbox.TermSize, 3)
	ch <- sandbox.TermSize{Rows: 24, Cols: 80}
	ch <- sandbox.TermSize{}
	ch <- sandbox.TermSize{Rows: 30, Cols: 100}
	opts := ttyOpts(&bytes.Buffer{})
	opts.Resize = ch
	if err := p.Exec(t.Context(), "dev", opts); err != nil {
		t.Fatal(err)
	}
	var got [][2]float64
	for _, m := range log.all() {
		if m[wireType] == frameResize {
			rows, _ := m["rows"].(float64)
			cols, _ := m["cols"].(float64)
			got = append(got, [2]float64{rows, cols})
		}
	}
	want := [][2]float64{{24, 80}, {30, 100}}
	if !slices.Equal(got, want) {
		t.Fatalf("resize frames = %v, want %v", got, want)
	}
}

func TestConsoleResizeClosedChannelKeepsSession(t *testing.T) {
	t.Parallel()
	p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, nil)
		sendStarted(t, conn, 1)
		sendExit(t, conn, 0)
	})
	ch := make(chan sandbox.TermSize)
	close(ch)
	opts := ttyOpts(&bytes.Buffer{})
	opts.Resize = ch
	if err := p.Exec(t.Context(), "dev", opts); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleOutput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		stdout     bool
		stderr     bool
		wantOut    string
		wantErrOut string
	}{
		{"stdout and stderr go to their writers", true, true, "o1", "e1"},
		{"stderr falls back to stdout", true, false, "o1e1", ""},
		{"nil writers discard", false, false, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendStarted(t, conn, 1)
				sendOutput(t, conn, frameStdout, "o1")
				sendOutput(t, conn, frameStderr, "e1")
				sendFrame(t, conn, map[string]any{wireType: frameStdout, "data": "!!not-base64!!"})
				sendExit(t, conn, 0)
			})
			var out, errOut bytes.Buffer
			opts := sandbox.ExecOptions{Command: []string{"sh"}, TTY: true}
			if tt.stdout {
				opts.Stdout = &out
			}
			if tt.stderr {
				opts.Stderr = &errOut
			}
			if err := p.Exec(t.Context(), "dev", opts); err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.wantOut || errOut.String() != tt.wantErrOut {
				t.Fatalf("out/err = %q/%q, want %q/%q", out.String(), errOut.String(), tt.wantOut, tt.wantErrOut)
			}
		})
	}
}

func TestConsoleExitCodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		code     any
		wantCode int
	}{
		{"zero", 0, 0},
		{"non zero", 3, 3},
		{"non numeric", "boom", -1},
		{"minus one", -1, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendStarted(t, conn, 1)
				sendExit(t, conn, tt.code)
			})
			err := p.Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{}))
			if tt.wantCode == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			ee, ok := errors.AsType[*sandbox.ExitError](err)
			if !ok || ee.Code != tt.wantCode {
				t.Fatalf("err = %v, want ExitError{%d}", err, tt.wantCode)
			}
		})
	}
}

func TestConsoleFramesIgnored(t *testing.T) {
	t.Parallel()
	p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, nil)
		sendStarted(t, conn, 1)
		sendFrame(t, conn, map[string]any{wireType: "weird", "data": "x"})
		if err := conn.WriteMessage(websocket.TextMessage, []byte("not json")); err != nil {
			t.Error(err)
		}
		sendStarted(t, conn, 2) // a second started changes nothing
		sendOutput(t, conn, frameStdout, "fine")
		sendExit(t, conn, 0)
	})
	var out bytes.Buffer
	if err := p.Exec(t.Context(), "dev", ttyOpts(&out)); err != nil || out.String() != "fine" {
		t.Fatalf("err = %v, out = %q", err, out.String())
	}
}

func TestConsoleFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		fn      func(t *testing.T, conn *websocket.Conn, _ string)
		want    string
		noStart bool
	}{
		{
			name: "error before started",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendError(t, conn, "no space")
			},
			want: "upstash console failed to start: no space",
		},
		{
			name: "error before started with an empty message",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendError(t, conn, "")
			},
			want: "upstash console failed to start: the session reported an error",
		},
		{
			name: "error after started",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendStarted(t, conn, 1)
				sendError(t, conn, "shell crashed")
			},
			want: "upstash console ended: shell crashed",
		},
		{
			name: "server text never leaks the key",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendError(t, conn, "bad key "+testKey)
			},
			want: "bad key <redacted>",
		},
		{
			name: "started with pid zero",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendStarted(t, conn, 0)
			},
			want: "upstash console failed to start: invalid process id",
		},
		{
			name: "socket closed before started",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
			},
			want: "upstash console closed before it started",
		},
		{
			name: "socket closed after started",
			fn: func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				readStart(t, conn, nil)
				sendStarted(t, conn, 1)
			},
			want: "upstash console connection closed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, _ := consoleProvider(t, tt.fn)
			err := p.Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{}))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if strings.Contains(err.Error(), testKey) {
				t.Fatalf("error leaks the key: %v", err)
			}
			if _, isExit := errors.AsType[*sandbox.ExitError](err); isExit {
				t.Fatalf("err = %v, must not be an ExitError", err)
			}
		})
	}
}

func TestConsoleStartTimeout(t *testing.T) {
	t.Parallel()
	p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, nil)
		_, _, _ = conn.ReadMessage() // hold the socket open until the client leaves
	})
	p.sessionStartTimeout = 50 * time.Millisecond
	err := p.Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{}))
	ue, ok := usererr.As(err)
	if !ok || ue.Message != "upstash console did not start in time" || !strings.Contains(ue.Hint, "Box may still be waking") {
		t.Fatalf("err = %#v, want the start timeout error", err)
	}
}

func TestConsoleCancel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		sendStarted  bool
		wantTerminal bool
	}{
		{"after started", true, true},
		{"before started", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var log frameLog
			ready, done := make(chan struct{}), make(chan struct{})
			p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
				t.Helper()
				defer close(done)
				readStart(t, conn, &log)
				if tt.sendStarted {
					sendStarted(t, conn, 1)
				}
				close(ready)
				for {
					m := readFrame(t, conn, &log)
					if m == nil || m[wireType] == frameTerminate {
						return
					}
				}
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() {
				<-ready
				cancel()
			}()
			err := p.Exec(ctx, "dev", ttyOpts(&bytes.Buffer{}))
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
			select {
			case <-done:
			case <-time.After(waitFor):
				t.Fatal("fake session did not finish")
			}
			var sawTerminate bool
			for _, m := range log.all() {
				sawTerminate = sawTerminate || m[wireType] == frameTerminate
			}
			if sawTerminate != tt.wantTerminal {
				t.Fatalf("terminate frame seen = %v, want %v", sawTerminate, tt.wantTerminal)
			}
		})
	}
}

func TestConsoleCancelBeforeDial(t *testing.T) {
	t.Parallel()
	p, _ := consoleProvider(t, func(*testing.T, *websocket.Conn, string) {})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.Exec(ctx, "dev", ttyOpts(&bytes.Buffer{})); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestConsolePing(t *testing.T) {
	t.Parallel()
	var pings atomic.Int32
	p, _ := consoleProvider(t, func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		conn.SetPingHandler(func(string) error {
			pings.Add(1)
			return nil
		})
		readStart(t, conn, nil)
		sendStarted(t, conn, 1)
		go func() {
			deadline := time.Now().Add(waitFor)
			for pings.Load() < 2 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			_ = conn.WriteJSON(map[string]any{wireType: frameExit, "code": 0})
		}()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	p.pingInterval = 10 * time.Millisecond
	if err := p.Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{})); err != nil {
		t.Fatal(err)
	}
	if n := pings.Load(); n < 2 {
		t.Fatalf("pings = %d, want at least 2", n)
	}
}

func TestConsoleLookupAndHandshakeErrors(t *testing.T) {
	t.Parallel()
	t.Run("unknown box is not found with a hint", func(t *testing.T) {
		t.Parallel()
		p, _ := consoleProvider(t, nil)
		err := p.Exec(t.Context(), "nope", ttyOpts(&bytes.Buffer{}))
		ue, ok := usererr.As(err)
		if !errors.Is(err, ErrNotFound) || !ok || ue.Hint == "" {
			t.Fatalf("err = %#v, want ErrNotFound with a hint", err)
		}
	})
	t.Run("wrong key points at the variable without the value", func(t *testing.T) {
		t.Parallel()
		_, f := consoleProvider(t, nil)
		const wrong = "wrong-key-fixture"
		p, err := NewWithBaseURL(f.srv.URL, wrong)
		if err != nil {
			t.Fatal(err)
		}
		err = p.Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{}))
		ue, ok := usererr.As(err)
		if !ok || !strings.Contains(ue.Hint, "KAXA_UPSTASH_BOX_API_KEY") || strings.Contains(err.Error(), wrong) {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("refused handshake becomes an API error", func(t *testing.T) {
		t.Parallel()
		p, f := consoleProvider(t, nil)
		f.setFailure(sessionRoute, 401)
		err := p.Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{}))
		api, ok := errors.AsType[*APIError](err)
		if !ok || api.Status != 401 || strings.Contains(err.Error(), testKey) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing credentials", func(t *testing.T) {
		t.Parallel()
		err := New().Exec(t.Context(), "dev", ttyOpts(&bytes.Buffer{}))
		if !errors.Is(err, ErrMissingCredentials) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestSessionTimeoutsDefaults(t *testing.T) {
	t.Parallel()
	start, ping := (&Provider{}).sessionTimeouts()
	if start != 2*time.Minute || ping != 30*time.Second {
		t.Fatalf("defaults = %v/%v, want 2m/30s", start, ping)
	}
	start, ping = (&Provider{sessionStartTimeout: time.Second, pingInterval: time.Minute}).sessionTimeouts()
	if start != time.Second || ping != time.Minute {
		t.Fatalf("overrides = %v/%v", start, ping)
	}
}
