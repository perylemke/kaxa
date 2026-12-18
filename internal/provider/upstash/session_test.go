package upstash

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestSessionURL(t *testing.T) {
	tests := []struct {
		name, base, id, want string
		wantErr              bool
	}{
		{
			name: "https becomes wss", base: "https://us-east-1.box.upstash.com", id: sessBox,
			want: "wss://us-east-1.box.upstash.com/v2/box/box-1/exec-session",
		},
		{
			name: "http loopback becomes ws", base: "http://127.0.0.1:8080", id: "b",
			want: "ws://127.0.0.1:8080/v2/box/b/exec-session",
		},
		{
			name: "localhost http allowed", base: "http://localhost:9", id: "b",
			want: "ws://localhost:9/v2/box/b/exec-session",
		},
		{name: "external http refused", base: "http://example.com", id: "b", wantErr: true},
		{name: "ftp refused", base: "ftp://example.com", id: "b", wantErr: true},
		{name: "userinfo refused", base: "https://user@example.com", id: "b", wantErr: true},
		{name: "empty host refused", base: "https://", id: "b", wantErr: true},
		{
			name: "id with slash is escaped", base: "https://example.com", id: "a/b",
			want: "wss://example.com/v2/box/a%2Fb/exec-session",
		},
		{
			name: "query is dropped", base: "https://example.com?k=v", id: "b",
			want: "wss://example.com/v2/box/b/exec-session",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sessionURL(tc.base, tc.id)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("url = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestServerFrameExitCode(t *testing.T) {
	tests := []struct {
		name, in string
		want     int
	}{
		{"numeric zero", `{"type":"exit","code":0}`, 0},
		{"numeric nonzero", `{"type":"exit","code":3}`, 3},
		{"string code", `{"type":"exit","code":"killed"}`, -1},
		{"null code", `{"type":"exit","code":null}`, -1},
		{"missing code", `{"type":"exit"}`, -1},
		{"fractional code", `{"type":"exit","code":1.5}`, -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := rawFrame(t, tc.in).exitCode(); got != tc.want {
				t.Errorf("exitCode = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestStartFrameShape(t *testing.T) {
	raw, err := json.Marshal(startFrame{Type: frameStart, Argv: []string{"sh"}, Cwd: "/work"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"cmd", "tty", "rows", "cols", "env"} {
		if _, ok := m[absent]; ok {
			t.Errorf("start frame has %q, want it omitted", absent)
		}
	}
	if m["cwd"] != "/work" {
		t.Errorf("cwd = %v, want /work", m["cwd"])
	}
}

func TestFrameWriterSerialisesWrites(t *testing.T) {
	p, f := newTestProvider(t)
	f.boxes[sessBox] = &fakeBox{ID: sessBox, Status: statusIdle}
	log := &frameLog{}
	const writers = 8
	f.sessionFn = func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		for range writers {
			readFrame(t, conn, log)
		}
	}
	api, _, err := p.clients()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := api.OpenSession(context.Background(), sessBox)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	w := &frameWriter{conn: conn}
	done := make(chan error, writers)
	for i := range writers {
		go func() {
			var frame any = stdinFrame{Type: frameStdin, Data: "eA=="}
			switch i % 3 {
			case 1:
				frame = resizeFrame{Type: frameResize, Rows: 24, Cols: 80}
			case 2:
				frame = terminateFrame{Type: frameTerminate}
			}
			done <- w.json(frame)
		}()
	}
	for range writers {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	// The server reads writers frames and closes; wait for it via a read.
	_, _, _ = conn.ReadMessage()
	if n := len(log.all()); n != writers {
		t.Errorf("server saw %d frames, want %d", n, writers)
	}
}

// openTestSession dials the fake and registers the close.
func openTestSession(t *testing.T, p *Provider) *websocket.Conn {
	t.Helper()
	api, _, err := p.clients()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := api.OpenSession(context.Background(), sessBox)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestOpenSessionTalksToTheSession(t *testing.T) {
	p, f := newTestProvider(t)
	f.boxes[sessBox] = &fakeBox{ID: sessBox, Status: statusIdle}
	log := &frameLog{}
	f.sessionFn = func(t *testing.T, conn *websocket.Conn, _ string) {
		t.Helper()
		readStart(t, conn, log)
		sendStarted(t, conn, 42)
		sendOutput(t, conn, frameStdout, "hi")
		sendError(t, conn, "boom")
		sendExit(t, conn, 0)
	}
	conn := openTestSession(t, p)
	w := &frameWriter{conn: conn}
	if err := w.json(startFrame{Type: frameStart, Argv: []string{"sh"}, TTY: true, Cwd: "/"}); err != nil {
		t.Fatal(err)
	}
	var got [4]serverFrame
	for i := range got {
		if err := conn.ReadJSON(&got[i]); err != nil {
			t.Fatal(err)
		}
	}
	checks := []struct {
		name string
		ok   bool
	}{
		{"started", got[0].Type == frameStarted && got[0].Pid == 42 && got[0].ExecID == "exec-1"},
		{"stdout", got[1].Type == frameStdout && got[1].Data == "aGk="},
		{"error", got[2].Type == frameError && got[2].Message == "boom"},
		{"exit", got[3].Type == frameExit && got[3].exitCode() == 0},
		{"start frame", len(log.all()) == 1 && log.all()[0]["tty"] == true},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("%s frame wrong: %+v, start frames %v", c.name, got, log.all())
		}
	}
}

func TestOpenSessionWrongKeyIsUnauthorized(t *testing.T) {
	f := newFake(t)
	f.boxes[sessBox] = &fakeBox{ID: sessBox, Status: statusIdle}
	c := newRESTClient(f.srv.URL, "wrong-key")
	_, err := c.OpenSession(context.Background(), sessBox)
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusUnauthorized {
		t.Fatalf("err = %v, want APIError 401", err)
	}
	if strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "wrong-key") {
		t.Errorf("error leaks the key: %v", err)
	}
}

func TestOpenSessionMissingBoxIsNotFound(t *testing.T) {
	p, _ := newTestProvider(t)
	api, _, err := p.clients()
	if err != nil {
		t.Fatal(err)
	}
	_, err = api.OpenSession(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	var notFound *APIError
	if !errors.As(err, &notFound) || notFound.Status != http.StatusNotFound {
		t.Errorf("err = %v, want APIError 404", err)
	}
}

func TestOpenSessionFailsWithoutLeakingTheKey(t *testing.T) {
	f := newFake(t)
	down := f.srv.URL
	f.srv.Close()
	tests := []struct{ name, base string }{
		{"invalid base URL", "ftp://example.com"},
		{"unreachable server", down},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newRESTClient(tc.base, testKey).OpenSession(context.Background(), "b")
			if err == nil || strings.Contains(err.Error(), testKey) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
