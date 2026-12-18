package upstash

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
)

func publishProvider(t *testing.T) (*Provider, *fakeUpstash) {
	t.Helper()
	p, f := execProvider(t)
	p.SetReadiness(100*time.Millisecond, time.Millisecond)
	return p, f
}

func execCommand(f *fakeUpstash, n int) []string {
	raw, _ := f.body(execRoute, n)["command"].([]any)
	out := make([]string, 0, len(raw))
	for _, a := range raw {
		s, _ := a.(string)
		out = append(out, s)
	}
	return out
}

func TestPublishAPIStartsServiceWithPositionalArgs(t *testing.T) {
	t.Parallel()
	p, f := publishProvider(t)
	argv := []string{pythonRuntime, "-m", "http.server", "8000; rm -rf /", "$(id)"}
	env := []string{"TOKEN=a b;`id`", "MODE=x=y"}
	if err := p.PublishAPI(t.Context(), devName, "/workspace/home/app", 8000, argv, env); err != nil {
		t.Fatal(err)
	}
	got := execCommand(f, 0)
	want := append([]string{"sh", "-c", startScript, "kaxa", "/workspace/home/app", "env"}, env...)
	want = append(want, argv...)
	if !slices.Equal(got, want) {
		t.Fatalf("start command = %q, want %q", got, want)
	}
	script := got[2]
	for _, item := range append(slices.Clone(argv), append(env, "/workspace/home/app")...) {
		if strings.Contains(script, item) {
			t.Fatalf("script text holds user item %q", item)
		}
	}
	probe := execCommand(f, 1)
	if !slices.Equal(probe, []string{"sh", "-c", probeScript, "kaxa", "8000"}) {
		t.Fatalf("probe = %q", probe)
	}
	if !strings.Contains(probeScript, "/dev/tcp") || !strings.Contains(probeScript, "nc -z 127.0.0.1") {
		t.Fatal("probe has no bash and nc branches")
	}
}

func TestPublishAPIWithoutEnv(t *testing.T) {
	t.Parallel()
	p, f := publishProvider(t)
	if err := p.PublishAPI(t.Context(), devName, defaultExecDir, 8000, []string{defaultRuntime, "s.js"}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"sh", "-c", startScript, "kaxa", defaultExecDir, defaultRuntime, "s.js"}
	if got := execCommand(f, 0); !slices.Equal(got, want) {
		t.Fatalf("start command = %q, want %q", got, want)
	}
}

func TestPublishAPIValidation(t *testing.T) {
	t.Parallel()
	ok := []string{defaultRuntime, "s.js"}
	tests := []struct {
		name    string
		id      sandbox.ID
		workDir string
		port    int
		argv    []string
		env     []string
	}{
		{"bad name", "BAD!", homeDir, 8000, ok, nil},
		{"workdir outside home", devName, "/etc", 8000, ok, nil},
		{"workdir nested", devName, homeDir + "/a/b", 8000, ok, nil},
		{"workdir dotdot", devName, homeDir + "/..", 8000, ok, nil},
		{"port too low", devName, homeDir, 80, ok, nil},
		{"port too high", devName, homeDir, 70000, ok, nil},
		{"empty argv", devName, homeDir, 8000, nil, nil},
		{"flag argv0", devName, homeDir, 8000, []string{"-c", "x"}, nil},
		{"argv0 with equals", devName, homeDir, 8000, []string{"A=b", "x"}, nil},
		{"empty argv item", devName, homeDir, 8000, []string{defaultRuntime, ""}, nil},
		{"env without equals", devName, homeDir, 8000, ok, []string{"NOVALUE"}},
		{"env bad key", devName, homeDir, 8000, ok, []string{"1A=b"}},
		{"env newline", devName, homeDir, 8000, ok, []string{"A=b\nc"}},
		{"env nul", devName, homeDir, 8000, ok, []string{"A=b\x00c"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := publishProvider(t)
			err := p.PublishAPI(t.Context(), tt.id, tt.workDir, tt.port, tt.argv, tt.env)
			if err == nil {
				t.Fatal("want an error")
			}
			if f.calls(execRoute) != 0 {
				t.Fatal("invalid input reached the API")
			}
			for _, e := range tt.env {
				if _, v, _ := strings.Cut(e, "="); v != "" && strings.Contains(err.Error(), v) {
					t.Fatalf("error cites an env value: %v", err)
				}
			}
		})
	}
}

func TestPublishAPIFailures(t *testing.T) {
	t.Parallel()
	t.Run("readiness timeout", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		f.execFn = func(c []string) map[string]any {
			if len(c) > 2 && c[2] == probeScript {
				return map[string]any{wireExit: 1}
			}
			return map[string]any{wireExit: 0}
		}
		err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil)
		if err == nil || !strings.Contains(err.Error(), "listening") {
			t.Fatalf("got %v", err)
		}
		if f.calls("POST /v2/box/{id}/preview") != 0 {
			t.Fatal("preview created for a service that never listened")
		}
		if p.TakePreviewToken(devName) != "" {
			t.Fatal("token kept after failure")
		}
	})
	t.Run("start exits non-zero", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		f.execReply = map[string]any{wireExit: 2}
		if err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil); err == nil {
			t.Fatal("want an error")
		}
	})
	t.Run("unknown sandbox", func(t *testing.T) {
		t.Parallel()
		p, _ := publishProvider(t)
		err := p.PublishAPI(t.Context(), "ghost", homeDir, 8000, []string{defaultRuntime}, nil)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("not configured", func(t *testing.T) {
		t.Parallel()
		err := New().PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil)
		if !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestPublishAPIExecFailures(t *testing.T) {
	t.Parallel()
	t.Run("exec API error", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		f.setFailure(execRoute, 500)
		if err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil); err == nil {
			t.Fatal("want an error")
		}
	})
	t.Run("probe API error", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		f.execFn = func(c []string) map[string]any {
			if len(c) > 2 && c[2] == probeScript {
				f.failures[execRoute] = 500
				return map[string]any{wireExit: 1}
			}
			return map[string]any{wireExit: 0}
		}
		if err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil); err == nil {
			t.Fatal("want an error")
		}
	})
	t.Run("context cancelled while waiting", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		p.SetReadiness(time.Minute, time.Millisecond)
		ctx, cancel := context.WithCancel(t.Context())
		f.execFn = func(c []string) map[string]any {
			if len(c) > 2 && c[2] == probeScript {
				cancel()
				return map[string]any{wireExit: 1}
			}
			return map[string]any{wireExit: 0}
		}
		err := p.PublishAPI(ctx, devName, homeDir, 8000, []string{defaultRuntime}, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("preview API error redacts the token", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		f.setFailure("POST /v2/box/{id}/preview", 500)
		err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil)
		if err == nil {
			t.Fatal("want an error")
		}
		if p.TakePreviewToken(devName) != "" {
			t.Fatal("token kept after failure")
		}
	})
}

func TestPublishAPIPreview(t *testing.T) {
	t.Parallel()
	const route = "POST /v2/box/{id}/preview"
	t.Run("private by default", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		if err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
			t.Fatal(err)
		}
		body := f.body(route, 0)
		if body["bearer_token"] != true || body["port"] != float64(8000) {
			t.Fatalf("body = %v, want port 8000 and bearer_token true", body)
		}
		token := p.TakePreviewToken(devName)
		if token != fakePreviewToken {
			t.Fatalf("token = %q, want the server token", token)
		}
		if again := p.TakePreviewToken(devName); again != "" {
			t.Fatalf("second read = %q, want empty", again)
		}
		d, err := p.Inspect(t.Context(), devName)
		if err != nil || d.Auth != authBearer || d.URL == "" || strings.Contains(d.URL+d.Auth, token) {
			t.Fatalf("detail = %+v, %v", d, err)
		}
	})
}

func TestPublishAPIPublicPreview(t *testing.T) {
	t.Parallel()
	const route = "POST /v2/box/{id}/preview"
	t.Run("public when the context says so", func(t *testing.T) {
		t.Parallel()
		p, f := publishProvider(t)
		ctx := sandbox.WithAPIPublic(t.Context(), true)
		if err := p.PublishAPI(ctx, devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
			t.Fatal(err)
		}
		if _, has := f.body(route, 0)["bearer_token"]; has {
			t.Fatal("public preview sent a bearer token")
		}
		if token := p.TakePreviewToken(devName); token != "" {
			t.Fatalf("token = %q, want empty", token)
		}
		d, err := p.Inspect(t.Context(), devName)
		if err != nil || d.Auth != sandbox.URLAuthPublic || d.URL == "" {
			t.Fatalf("detail = %+v, %v", d, err)
		}
	})
}

func TestPreviewRouteRejectsNonBooleanBearer(t *testing.T) {
	t.Parallel()
	p, f := publishProvider(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		f.srv.URL+"/v2/box/box-1/preview", strings.NewReader(`{"port":8000,"bearer_token":"abc"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(headerAPIKey, testKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a string bearer_token", resp.StatusCode)
	}
	// The client itself never sends a string.
	if err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPublishAPIRepublish(t *testing.T) {
	t.Parallel()
	t.Run("republish public clears an old token", func(t *testing.T) {
		t.Parallel()
		p, _ := publishProvider(t)
		if err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
			t.Fatal(err)
		}
		if err := p.PublishAPI(sandbox.WithAPIPublic(t.Context(), true), devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
			t.Fatal(err)
		}
		if token := p.TakePreviewToken(devName); token != "" {
			t.Fatalf("stale token %q", token)
		}
	})
}

// tokenEchoClient fails CreatePreview with an error that quotes the bearer token.
type tokenEchoClient struct{ apiClient }

func (tokenEchoClient) List(context.Context, string) ([]Box, error) {
	return []Box{{ID: "b1", Name: devName}}, nil
}

func (tokenEchoClient) Exec(context.Context, string, []string, string) (ExecResult, error) {
	return ExecResult{}, nil
}

// The server token comes back together with the error, as a proxy might do.
func (tokenEchoClient) CreatePreview(context.Context, string, int, bool) (Preview, error) {
	return Preview{Token: fakePreviewToken}, errors.New("rejected token " + fakePreviewToken)
}

// emptyTokenClient answers a private preview without a token.
type emptyTokenClient struct{ tokenEchoClient }

func (emptyTokenClient) CreatePreview(context.Context, string, int, bool) (Preview, error) {
	return Preview{URL: "https://p.example.test"}, nil
}

func TestPreviewTokenIsRedacted(t *testing.T) {
	t.Parallel()
	p := NewWithClient(tokenEchoClient{}, testKey)
	err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil)
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(err.Error(), "<redacted>") || strings.Contains(err.Error(), fakePreviewToken) {
		t.Fatalf("error leaks the token: %v", err)
	}
}

func TestPrivatePreviewWithoutServerTokenFailsClosed(t *testing.T) {
	t.Parallel()
	p := NewWithClient(emptyTokenClient{}, testKey)
	err := p.PublishAPI(t.Context(), devName, homeDir, 8000, []string{defaultRuntime}, nil)
	if err == nil || !strings.Contains(err.Error(), "no bearer token") {
		t.Fatalf("got %v, want a missing token error", err)
	}
	if p.TakePreviewToken(devName) != "" {
		t.Fatal("token kept after failure")
	}
	// A public preview needs no token.
	if err := p.PublishAPI(sandbox.WithAPIPublic(t.Context(), true), devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
		t.Fatalf("public preview: %v", err)
	}
}

func TestCapabilitiesWithAPI(t *testing.T) {
	t.Parallel()
	c := sandbox.CapabilitiesOf(New())
	if !c.API || !c.Layout || !c.PublicPreview || c.Sync {
		t.Fatalf("capabilities = %+v", c)
	}
}

func TestInspectPreviews(t *testing.T) {
	t.Parallel()
	t.Run("no previews", func(t *testing.T) {
		t.Parallel()
		p, _ := execProvider(t)
		d, err := p.Inspect(t.Context(), devName)
		if err != nil || d.URL != "" || d.Auth != "" {
			t.Fatalf("detail = %+v, %v", d, err)
		}
	})
	t.Run("listing failure is returned, not hidden", func(t *testing.T) {
		t.Parallel()
		p, f := execProvider(t)
		f.setFailure("GET /v2/box/{id}/preview", 500)
		d, err := p.Inspect(t.Context(), devName)
		var api *APIError
		if !errors.As(err, &api) || api.Status != 500 || d.ID != "" {
			t.Fatalf("detail = %+v, err = %v", d, err)
		}
		if strings.Contains(err.Error(), testKey) {
			t.Fatalf("error leaks the key: %v", err)
		}
	})
	t.Run("listing 404 means no preview", func(t *testing.T) {
		t.Parallel()
		p, f := execProvider(t)
		f.setFailure("GET /v2/box/{id}/preview", 404)
		d, err := p.Inspect(t.Context(), devName)
		if err != nil || d.URL != "" || d.ID != devName {
			t.Fatalf("detail = %+v, %v", d, err)
		}
	})
}

// The list TUI renders only Detail.Fields, so the preview URL and its auth
// must be there too, never the bearer token itself.
func TestInspectShowsPreviewInFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		public   bool
		wantAuth string
	}{
		{"private preview", false, authBearer},
		{"public preview", true, sandbox.URLAuthPublic},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, _ := publishProvider(t)
			ctx := sandbox.WithAPIPublic(t.Context(), tt.public)
			if err := p.PublishAPI(ctx, devName, homeDir, 8000, []string{defaultRuntime}, nil); err != nil {
				t.Fatal(err)
			}
			d, err := p.Inspect(t.Context(), devName)
			if err != nil {
				t.Fatal(err)
			}
			fields := map[string]string{}
			for _, fl := range d.Fields {
				fields[fl.Label] = fl.Text
			}
			if fields["URL"] == "" || fields["URL"] != d.URL {
				t.Fatalf("URL field = %q, want %q", fields["URL"], d.URL)
			}
			if fields["Auth"] != tt.wantAuth {
				t.Fatalf("Auth field = %q, want %q", fields["Auth"], tt.wantAuth)
			}
			for _, fl := range d.Fields {
				if strings.Contains(fl.Text, fakePreviewToken) {
					t.Fatalf("field %q leaks the preview token", fl.Label)
				}
			}
		})
	}
}

func TestPreviewWireDecoding(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    any
		want bool
	}{
		{"nil", nil, false},
		{"empty string", "", false},
		{"string", "x", true},
		{"false", false, false},
		{"true", true, true},
		{"object", map[string]any{"a": 1}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := set(tt.v); got != tt.want {
				t.Fatalf("set(%v) = %v", tt.v, got)
			}
		})
	}
}
