package upstash

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTimeOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   float64
		want time.Time
	}{
		{"zero", 0, time.Time{}},
		{"negative", -5, time.Time{}},
		{"seconds", 1_700_000_000, time.Unix(1_700_000_000, 0)},
		{"milliseconds", 1_700_000_000_123, time.UnixMilli(1_700_000_000_123)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := timeOf(tt.in); !got.Equal(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRequestHeaders(t *testing.T) {
	t.Parallel()
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	if _, err := newRESTClient(srv.URL, testKey).List(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if got.Get("X-Box-Api-Key") != testKey || got.Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %v", got)
	}
	if got.Get("Authorization") != "" {
		t.Fatal("Authorization must not be sent")
	}
}

func TestAPIErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		body     string
		wantMsg  string
		notFound bool
	}{
		{"json error", 500, `{"error":"x"}`, "x", false},
		{"empty body", 502, ``, "status 502", false},
		{"not json", 500, `oops`, "status 500", false},
		{"not found", 404, `{"error":"gone"}`, "gone", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)
			_, err := newRESTClient(srv.URL, testKey).Get(t.Context(), "a")
			api, ok := errors.AsType[*APIError](err)
			if !ok || api.Status != tt.status || api.Message != tt.wantMsg {
				t.Fatalf("err = %v", err)
			}
			if errors.Is(err, ErrNotFound) != tt.notFound {
				t.Fatalf("ErrNotFound = %v, want %v", !tt.notFound, tt.notFound)
			}
		})
	}
}

func TestBadKeyAndDecodeAndTransport(t *testing.T) {
	t.Parallel()
	_, f := newTestProvider(t)
	_, err := newRESTClient(f.srv.URL, "wrong").Get(t.Context(), "a")
	if api, ok := errors.AsType[*APIError](err); !ok || api.Status != http.StatusUnauthorized {
		t.Fatalf("err = %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{`)) }))
	t.Cleanup(bad.Close)
	if _, err := newRESTClient(bad.URL, testKey).Get(t.Context(), "a"); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("err = %v", err)
	}
	if _, err := newRESTClient("http://127.0.0.1:1", testKey).Get(t.Context(), "a"); err == nil {
		t.Fatal("want transport error")
	}
	if _, err := newRESTClient("http://bad host", testKey).Get(t.Context(), "a"); err == nil {
		t.Fatal("want request error")
	}
}

func TestCreateSendsBody(t *testing.T) {
	t.Parallel()
	p, f := newTestProvider(t)
	api, _, _ := p.clients()
	box, err := api.Create(t.Context(), CreateParams{Name: "main-box", Labels: []string{"a", "b"}, Runtime: "python", Env: []string{"K=v=1"}})
	if err != nil || box.ID == "" || box.Name != "main-box" || box.Runtime != "python" || box.CreatedAt.IsZero() {
		t.Fatalf("box = %+v, err = %v", box, err)
	}
	body := f.body("POST /v2/box", 0)
	if body["keep_alive"] != false || body["name"] != "main-box" || body["runtime"] != "python" {
		t.Fatalf("body = %v", body)
	}
	if env, _ := body["env_vars"].(map[string]any); env["K"] != "v=1" {
		t.Fatalf("env_vars = %v", body["env_vars"])
	}
}

func TestGetListDelete(t *testing.T) {
	t.Parallel()
	p, f := newTestProvider(t)
	api, _, _ := p.clients()
	ctx := t.Context()
	box, _ := api.Create(ctx, CreateParams{Name: "one", Labels: []string{"a", "b"}})
	if _, err := api.Create(ctx, CreateParams{Name: "other", Labels: []string{"c"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := api.Get(ctx, box.ID); err != nil || got.ID != box.ID {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if all, err := api.List(ctx, ""); err != nil || len(all) != 2 {
		t.Fatalf("list = %v, %v", all, err)
	}
	if none, err := api.List(ctx, "a b"); err != nil || len(none) != 0 {
		t.Fatalf("none = %v, %v", none, err)
	}
	if got := f.queries[len(f.queries)-1].Get("label"); got != "a b" {
		t.Fatalf("label query = %q", got)
	}
	if one, err := api.List(ctx, "b"); err != nil || len(one) != 1 || one[0].ID != box.ID {
		t.Fatalf("one = %v, %v", one, err)
	}
}

func TestDelete(t *testing.T) {
	t.Parallel()
	p, _ := newTestProvider(t)
	api, _, _ := p.clients()
	box, _ := api.Create(t.Context(), CreateParams{Name: "gone"})
	if err := api.Delete(t.Context(), box.ID); err != nil {
		t.Fatal(err)
	}
	if err := api.Delete(t.Context(), box.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}

func TestCreateEnvValidation(t *testing.T) {
	t.Parallel()
	p, f := newTestProvider(t)
	api, _, _ := p.clients()
	for _, env := range []string{"1BAD=secret-value", "NOEQUALS", "A-B=secret-value"} {
		_, err := api.Create(t.Context(), CreateParams{Name: "x", Env: []string{env}})
		if err == nil || strings.Contains(err.Error(), "secret-value") {
			t.Fatalf("env %q: err = %v", env, err)
		}
	}
	if f.calls("POST /v2/box") != 0 {
		t.Fatal("invalid env reached the API")
	}
}

func TestInjectedFailure(t *testing.T) {
	t.Parallel()
	p, f := newTestProvider(t)
	f.setFailure("POST /v2/box", http.StatusTooManyRequests)
	api, _, _ := p.clients()
	_, err := api.Create(t.Context(), CreateParams{Name: "x"})
	if api, ok := errors.AsType[*APIError](err); !ok || api.Status != http.StatusTooManyRequests {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitReady(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		lag     int
		final   string
		timeout time.Duration
		wantErr string
		wantIs  error
	}{
		{"creating then idle", 3, statusIdle, 0, "", nil},
		{"already idle", 0, statusIdle, 0, "", nil},
		{"creating then error", 2, "error", 0, `status "error"`, nil},
		{"deleted", 0, "deleted", 0, `status "deleted"`, nil},
		{"timeout", 1_000_000, statusIdle, 30 * time.Millisecond, "", context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := newTestProvider(t)
			f.newLag, f.newFinal = tt.lag, tt.final
			if tt.timeout > 0 {
				p.readyTimeout = tt.timeout
			}
			api, _, _ := p.clients()
			box, err := api.Create(t.Context(), CreateParams{Name: "w"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.waitReady(t.Context(), box.ID)
			if tt.wantIs != nil {
				if !errors.Is(err, tt.wantIs) {
					t.Fatalf("err = %v, want %v", err, tt.wantIs)
				}
				return
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got.Status != statusIdle {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestWaitReadyErrors(t *testing.T) {
	t.Parallel()
	p, _ := newTestProvider(t)
	if _, err := p.waitReady(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := New().waitReady(t.Context(), "x"); err == nil {
		t.Fatal("want missing credentials")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p2, f := newTestProvider(t)
	f.newLag = 100
	api, _, _ := p2.clients()
	box, _ := api.Create(t.Context(), CreateParams{Name: "c"})
	if _, err := p2.waitReady(ctx, box.ID); err == nil {
		t.Fatal("want canceled")
	}
}

func TestWaitReadyDefaults(t *testing.T) {
	t.Parallel()
	p, _ := newTestProvider(t)
	p.readyTimeout, p.readyInterval = 0, 0
	api, _, _ := p.clients()
	box, _ := api.Create(t.Context(), CreateParams{Name: "d"})
	if got, err := p.waitReady(t.Context(), box.ID); err != nil || got.Status != statusIdle {
		t.Fatalf("got %+v, %v", got, err)
	}
}
