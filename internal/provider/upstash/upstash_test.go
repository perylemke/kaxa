package upstash

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

func TestName(t *testing.T) {
	t.Parallel()
	if got := New().Name(); got != "upstash" {
		t.Fatalf("got %q, want upstash", got)
	}
}

func TestConfigure(t *testing.T) {
	t.Parallel()
	t.Run("empty key", func(t *testing.T) {
		t.Parallel()
		err := New().Configure("")
		if !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v, want ErrNotConfigured", err)
		}
	})
	t.Run("same key keeps the client", func(t *testing.T) {
		t.Parallel()
		p := New()
		if err := p.Configure(testKey); err != nil {
			t.Fatal(err)
		}
		first := p.api
		if err := p.Configure(testKey); err != nil {
			t.Fatal(err)
		}
		if p.api != first {
			t.Fatal("client was replaced")
		}
	})
	t.Run("different key replaces the client", func(t *testing.T) {
		t.Parallel()
		p := New()
		if err := p.Configure(testKey); err != nil {
			t.Fatal(err)
		}
		first := p.api
		if err := p.Configure("other-" + testKey); err != nil {
			t.Fatal(err)
		}
		if p.api == first {
			t.Fatal("client was kept")
		}
	})
}

func TestNewWithBaseURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		base string
		ok   bool
	}{
		{"https", "https://box.example.com", true},
		{"http loopback ip", "http://127.0.0.1:8080", true},
		{"http localhost", "http://localhost:8080", true},
		{"http external", "http://box.example.com", false},
		{"no host", "/just/a/path", false},
		{"invalid url", "http://[::1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := NewWithBaseURL(tt.base, testKey)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok=%v", err, tt.ok)
			}
			if tt.ok && !p.Available() {
				t.Fatal("provider not available")
			}
		})
	}
}

func TestAvailableAndClients(t *testing.T) {
	t.Parallel()
	p := New()
	if p.Available() {
		t.Fatal("available before Configure")
	}
	if _, _, err := p.clients(); !errors.Is(err, sandbox.ErrNotConfigured) {
		t.Fatalf("got %v, want ErrNotConfigured", err)
	}
	if err := p.Configure(testKey); err != nil {
		t.Fatal(err)
	}
	if !p.Available() {
		t.Fatal("not available after Configure")
	}
	api, secrets, err := p.clients()
	if err != nil || api == nil || len(secrets) != 1 || secrets[0] != testKey {
		t.Fatalf("got %v %v %v", api, secrets, err)
	}
}

func TestNewWithClient(t *testing.T) {
	t.Parallel()
	p := NewWithClient(&restClient{}, testKey)
	if !p.Available() {
		t.Fatal("not available")
	}
}

const (
	postBox       = "POST /v2/box"
	devName       = "dev"
	pythonRuntime = "python"
)

func noKey(t *testing.T, err error) {
	t.Helper()
	for e := err; e != nil; e = errors.Unwrap(e) {
		if strings.Contains(e.Error(), testKey) {
			t.Fatalf("error leaks the key: %v", e)
		}
	}
}

func seed(f *fakeUpstash, id, name string, labels ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.boxes[id] = &fakeBox{ID: id, Name: name, Status: statusIdle, Runtime: defaultRuntime, Labels: labels, Created: 1700000000}
}

func TestCreate(t *testing.T) {
	t.Parallel()
	t.Run("sends name, marker, labels, runtime and env", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		f.newLag = 2
		id, err := p.Create(context.Background(), sandbox.Spec{
			Name: devName, Labels: []string{"team=a"}, Template: pythonRuntime, Env: []string{"A=1"},
		})
		if err != nil || id != devName {
			t.Fatalf("got %q, %v", id, err)
		}
		body := f.body(postBox, 0)
		if body["name"] != devName || body["runtime"] != pythonRuntime || body["keep_alive"] != false {
			t.Fatalf("body = %v", body)
		}
		labels, _ := body["labels"].([]any)
		if len(labels) != 2 || labels[0] != markerLabel || labels[1] != "team=a" {
			t.Fatalf("labels = %v", labels)
		}
		if env, _ := body["env_vars"].(map[string]any); env["A"] != "1" {
			t.Fatalf("env = %v", body["env_vars"])
		}
		if _, ok := body["size"]; ok {
			t.Fatal("size must be omitted")
		}
	})
	t.Run("default runtime is node", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		if _, err := p.Create(context.Background(), sandbox.Spec{Name: devName}); err != nil {
			t.Fatal(err)
		}
		if got := f.body(postBox, 0)["runtime"]; got != defaultRuntime {
			t.Fatalf("runtime = %v", got)
		}
	})
}

func TestCreateRequest(t *testing.T) {
	t.Parallel()
	t.Run("valid api port", func(t *testing.T) {
		t.Parallel()
		p, _ := newTestProvider(t)
		if _, err := p.Create(context.Background(), sandbox.Spec{Name: devName, ExposeAPI: true, APIPort: 8080}); err != nil {
			t.Fatal(err)
		}
	})
	rejected := []struct {
		name string
		spec sandbox.Spec
	}{
		{"invalid name", sandbox.Spec{Name: "Bad Name"}},
		{"invalid runtime", sandbox.Spec{Name: devName, Template: "cobol"}},
		{"api port too low", sandbox.Spec{Name: devName, ExposeAPI: true, APIPort: 80}},
		{"api port too high", sandbox.Spec{Name: devName, ExposeAPI: true, APIPort: 70000}},
		{"invalid env", sandbox.Spec{Name: devName, Env: []string{"no-equals"}}},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := newTestProvider(t)
			_, err := p.Create(context.Background(), tt.spec)
			if _, ok := usererr.As(err); !ok {
				t.Fatalf("got %v, want a user error", err)
			}
			if f.calls(postBox) != 0 {
				t.Fatal("create was sent")
			}
		})
	}
}

func TestCreateFailures(t *testing.T) {
	t.Parallel()
	t.Run("duplicate name", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-x", devName, markerLabel)
		_, err := p.Create(context.Background(), sandbox.Spec{Name: devName})
		if !errors.Is(err, ErrAlreadyExists) {
			t.Fatalf("got %v, want ErrAlreadyExists", err)
		}
		if f.calls(postBox) != 0 {
			t.Fatal("create was sent")
		}
	})
	t.Run("box in error is deleted", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		f.newLag, f.newFinal = 1, statusError
		_, err := p.Create(context.Background(), sandbox.Spec{Name: devName})
		if err == nil || !strings.Contains(err.Error(), statusError) {
			t.Fatalf("got %v, want the error status", err)
		}
		noKey(t, err)
		if f.calls("DELETE /v2/box/{id}") != 1 || len(f.boxes) != 0 {
			t.Fatalf("box was not deleted: %v", f.boxes)
		}
	})
}

func TestCreateAPIFailures(t *testing.T) {
	t.Parallel()
	t.Run("api failures", func(t *testing.T) {
		t.Parallel()
		for _, pattern := range []string{"GET /v2/box", postBox} {
			p, f := newTestProvider(t)
			f.setFailure(pattern, 500)
			_, err := p.Create(context.Background(), sandbox.Spec{Name: devName})
			if err == nil {
				t.Fatalf("%s: want error", pattern)
			}
			noKey(t, err)
		}
	})
	t.Run("wait failure from the API keeps the box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		f.setFailure("GET /v2/box/{id}", 500)
		if _, err := p.Create(context.Background(), sandbox.Spec{Name: devName}); err == nil {
			t.Fatal("want error")
		}
		if f.calls("DELETE /v2/box/{id}") != 0 {
			t.Fatal("box was deleted")
		}
	})
	t.Run("timeout keeps the box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		f.newLag = 1 << 20
		p.readyTimeout = 20 * time.Millisecond
		if _, err := p.Create(context.Background(), sandbox.Spec{Name: devName}); err == nil {
			t.Fatal("want error")
		}
		if f.calls("DELETE /v2/box/{id}") != 0 {
			t.Fatal("box was deleted")
		}
	})
	t.Run("missing credentials", func(t *testing.T) {
		t.Parallel()
		_, err := New().Create(context.Background(), sandbox.Spec{Name: devName})
		if !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestTemplates(t *testing.T) {
	t.Parallel()
	var _ sandbox.TemplateSupport = New()
	var _ sandbox.TemplateCatalog = New()
	New().SupportsTemplate()
	opts, err := New().ListTemplates(context.Background())
	if err != nil || len(opts) != len(runtimes) {
		t.Fatalf("got %v, %v", opts, err)
	}
	if opts[0].Name != defaultRuntime || !strings.Contains(opts[0].Label, "default") {
		t.Fatalf("first = %+v", opts[0])
	}
	if !slices.ContainsFunc(opts, func(o sandbox.TemplateOption) bool { return o.Name == "rust-alpine" && o.Label == "rust-alpine" }) {
		t.Fatalf("catalog = %+v", opts)
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	t.Run("sorted, marker only, marker hidden", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "b2", "zeta", markerLabel, "x=1")
		seed(f, "b1", "alpha", markerLabel)
		seed(f, "b3", "foreign")
		got, err := p.List(context.Background())
		if err != nil || len(got) != 2 {
			t.Fatalf("got %v, %v", got, err)
		}
		if got[0].ID != "alpha" || got[1].ID != "zeta" || got[0].Provider != "upstash" || got[0].Status != statusIdle {
			t.Fatalf("got %+v", got)
		}
		if !slices.Equal(got[1].Labels, []string{"x=1"}) || len(got[0].Labels) != 0 {
			t.Fatalf("labels = %v / %v", got[0].Labels, got[1].Labels)
		}
		if f.queries[0].Get("label") != markerLabel {
			t.Fatalf("query = %v", f.queries[0])
		}
	})
	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		f.setFailure("GET /v2/box", 500)
		_, err := p.List(context.Background())
		if err == nil {
			t.Fatal("want error")
		}
		noKey(t, err)
	})
	t.Run("missing credentials", func(t *testing.T) {
		t.Parallel()
		if _, err := New().List(context.Background()); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestInspect(t *testing.T) {
	t.Parallel()
	t.Run("fills the detail", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-7", devName, markerLabel, "x=1")
		d, err := p.Inspect(context.Background(), devName)
		if err != nil {
			t.Fatal(err)
		}
		if d.ID != devName || d.Provider != "upstash" || d.Status != statusIdle || !slices.Equal(d.Labels, []string{"x=1"}) {
			t.Fatalf("detail = %+v", d)
		}
		if d.CreatedAt.IsZero() || d.UpdatedAt.IsZero() {
			t.Fatal("times missing")
		}
		fields := map[string]string{}
		for _, fl := range d.Fields {
			fields[fl.Label] = fl.Text
		}
		if fields["Box ID"] != "box-7" || fields["Runtime"] != defaultRuntime || fields["Size"] != "small" {
			t.Fatalf("fields = %v", fields)
		}
	})
}

func TestInspectErrors(t *testing.T) {
	t.Parallel()
	t.Run("not found has a hint", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "b", "foreign")
		_, err := p.Inspect(context.Background(), "ghost")
		ue, ok := usererr.As(err)
		if !errors.Is(err, ErrNotFound) || !ok || ue.Hint == "" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("duplicate names on the server", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "b1", devName, markerLabel)
		seed(f, "b2", devName, markerLabel)
		_, err := p.Inspect(context.Background(), devName)
		if err == nil || !strings.Contains(err.Error(), "more than one") {
			t.Fatalf("got %v", err)
		}
		if err := p.Destroy(context.Background(), devName); err == nil || f.calls("DELETE /v2/box/{id}") != 0 {
			t.Fatalf("destroy got %v", err)
		}
	})
	t.Run("missing credentials", func(t *testing.T) {
		t.Parallel()
		if _, err := New().Inspect(context.Background(), devName); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestDestroy(t *testing.T) {
	t.Parallel()
	t.Run("deletes the box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		if err := p.Destroy(context.Background(), devName); err != nil {
			t.Fatal(err)
		}
		if len(f.boxes) != 0 {
			t.Fatal("box still there")
		}
	})
	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		p, _ := newTestProvider(t)
		if err := p.Destroy(context.Background(), "ghost"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("delete failure", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.setFailure("DELETE /v2/box/{id}", 500)
		err := p.Destroy(context.Background(), devName)
		if err == nil {
			t.Fatal("want error")
		}
		noKey(t, err)
	})
	t.Run("missing credentials", func(t *testing.T) {
		t.Parallel()
		if err := New().Destroy(context.Background(), devName); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
	})
}
