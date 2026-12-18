package upstash

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
)

// Names the session tests share.
const (
	wireType = "type"
	sessBox  = "box-1"
)

// session upgrades the request and hands the socket to sessionFn. A Box the
// fake does not hold answers 404 before the upgrade.
func (f *fakeUpstash) session(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f.mu.Lock()
	_, ok := f.boxes[id]
	fn := f.sessionFn
	f.mu.Unlock()
	if !ok {
		f.fail(w, http.StatusNotFound, "box not found")
		return
	}
	up := websocket.Upgrader{}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if fn != nil {
		fn(f.t, conn, id)
	}
}

// frameLog records the frames a fake session receives.
type frameLog struct {
	mu     sync.Mutex
	frames []map[string]any
}

func (l *frameLog) add(m map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.frames = append(l.frames, m)
}

// all returns a copy of the recorded frames.
func (l *frameLog) all() []map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]map[string]any(nil), l.frames...)
}

// readFrame reads one client frame, records it in log (when not nil), and
// returns it.
func readFrame(t *testing.T, conn *websocket.Conn, log *frameLog) map[string]any {
	t.Helper()
	var m map[string]any
	if err := conn.ReadJSON(&m); err != nil {
		t.Errorf("read client frame: %v", err)
		return nil
	}
	if log != nil {
		log.add(m)
	}
	return m
}

// readStart reads the first frame and checks it is a start frame.
func readStart(t *testing.T, conn *websocket.Conn, log *frameLog) map[string]any {
	t.Helper()
	m := readFrame(t, conn, log)
	if m != nil && m[wireType] != frameStart {
		t.Errorf("first frame type = %v, want %s", m["type"], frameStart)
	}
	return m
}

func sendFrame(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	if err := conn.WriteJSON(v); err != nil {
		t.Errorf("write server frame: %v", err)
	}
}

func sendStarted(t *testing.T, conn *websocket.Conn, pid int) {
	t.Helper()
	sendFrame(t, conn, map[string]any{wireType: frameStarted, "pid": pid, "execId": "exec-1"})
}

func sendOutput(t *testing.T, conn *websocket.Conn, kind, text string) {
	t.Helper()
	sendFrame(t, conn, map[string]any{wireType: kind, "data": base64.StdEncoding.EncodeToString([]byte(text))})
}

func sendExit(t *testing.T, conn *websocket.Conn, code any) {
	t.Helper()
	sendFrame(t, conn, map[string]any{wireType: frameExit, "code": code})
}

func sendError(t *testing.T, conn *websocket.Conn, msg string) {
	t.Helper()
	sendFrame(t, conn, map[string]any{wireType: frameError, "message": msg})
}

// rawFrame decodes a JSON text into a serverFrame for the helper tests.
func rawFrame(t *testing.T, text string) serverFrame {
	t.Helper()
	var f serverFrame
	if err := json.Unmarshal([]byte(text), &f); err != nil {
		t.Fatal(err)
	}
	return f
}
