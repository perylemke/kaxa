package upstash

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Wire keys the exec tests share.
const (
	snapReady  = "ready"
	wireError  = "error"
	wireExit   = "exit_code"
	wireOutput = "output"

	// fakePreviewToken is the bearer token the fake generates for a private preview.
	fakePreviewToken = "srv-token-0123456789abcdef"
)

// fakeBox is one Box the fake holds.
type fakeBox struct {
	ID, Name, Status, Runtime string
	Labels                    []string
	Env                       map[string]string
	KeepAlive                 bool
	Created                   float64
	// Lag is how many reads still report "creating" before Final shows.
	Lag   int
	Final string
}

// fakeUpstash is an Upstash Box API over httptest. Later tasks add routes.
type fakeUpstash struct {
	t     *testing.T
	mu    sync.Mutex
	srv   *httptest.Server
	boxes map[string]*fakeBox
	seq   int
	// failures maps "METHOD /path" patterns to a status that replaces the answer.
	failures map[string]int
	// bodies records the JSON body of each call by route pattern.
	bodies map[string][]map[string]any
	// queries records the query string of each call.
	queries []url.Values
	// newLag and newFinal set the state a created Box goes through.
	newLag   int
	newFinal string
	// execReply is the answer of the exec route.
	execReply map[string]any
	// execFn, when set, answers an exec from its argv instead of execReply.
	execFn func(command []string) map[string]any
	// previews holds the previews by Box ID.
	previews map[string][]map[string]any
	// snaps holds the snapshots by Box ID.
	snaps map[string][]*fakeSnap
	// snapLag and snapFinal set the state a new snapshot goes through.
	snapLag   int
	snapFinal string
	// sessionFn drives the server side of an exec-session WebSocket.
	sessionFn func(t *testing.T, conn *websocket.Conn, boxID string)
}

// fakeSnap is one snapshot the fake holds.
type fakeSnap struct {
	ID, Name, BoxID, Status string
	Lag                     int
	Final                   string
}

func newFake(t *testing.T) *fakeUpstash {
	t.Helper()
	f := &fakeUpstash{
		t: t, boxes: map[string]*fakeBox{}, failures: map[string]int{},
		bodies: map[string][]map[string]any{}, newFinal: statusIdle,
		snaps: map[string][]*fakeSnap{}, snapFinal: snapReady, previews: map[string][]map[string]any{},
	}
	mux := http.NewServeMux()
	f.route(mux, "POST /v2/box", f.create)
	f.route(mux, "GET /v2/box", f.list)
	f.route(mux, "GET /v2/box/{id}", f.get)
	f.route(mux, "DELETE /v2/box/{id}", f.remove)
	f.route(mux, "POST /v2/box/{id}/exec", f.exec)
	f.route(mux, "POST /v2/box/{id}/snapshots", f.createSnapshot)
	f.route(mux, "GET /v2/box/{id}/snapshots", f.listSnapshots)
	f.route(mux, "DELETE /v2/box/{id}/snapshots/{snap}", f.removeSnapshot)
	f.route(mux, "POST /v2/box/from-snapshot", f.fromSnapshot)
	f.route(mux, "POST /v2/box/{id}/preview", f.createPreview)
	f.route(mux, "GET /v2/box/{id}/preview", f.listPreviews)
	f.route(mux, "GET /v2/box/{id}/exec-session", f.session)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// route registers a handler behind the key check, the failure table, and the
// request log. The pattern is also the key in failures and bodies.
func (f *fakeUpstash) route(mux *http.ServeMux, pattern string, fn http.HandlerFunc) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get(headerAPIKey) != testKey {
			f.fail(w, http.StatusUnauthorized, "bad key")
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.queries = append(f.queries, r.URL.Query())
		f.bodies[pattern] = append(f.bodies[pattern], body)
		status := f.failures[pattern]
		f.mu.Unlock()
		if status != 0 {
			f.fail(w, status, "forced failure")
			return
		}
		// A WebSocket handshake is a GET with no body, so it has no content type.
		if r.Header.Get("Upgrade") == "" && r.Header.Get("Content-Type") != "application/json" {
			f.fail(w, http.StatusUnsupportedMediaType, "bad content type")
			return
		}
		fn(w, r)
	})
}

func (f *fakeUpstash) fail(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{wireError: msg})
}

func (f *fakeUpstash) reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// wire renders a box; the caller holds f.mu.
func (b *fakeBox) wire() map[string]any {
	status := b.Status
	if b.Lag > 0 {
		b.Lag--
		status = statusCreating
	} else if b.Final != "" {
		status = b.Final
	}
	return map[string]any{
		"id": b.ID, "name": b.Name, "status": status, "labels": b.Labels, "runtime": b.Runtime,
		"size": "small", "created_at": b.Created, "updated_at": b.Created, "keep_alive": b.KeepAlive,
	}
}

func (f *fakeUpstash) create(w http.ResponseWriter, _ *http.Request) {
	var in struct {
		Name      string            `json:"name"`
		Labels    []string          `json:"labels"`
		Runtime   string            `json:"runtime"`
		KeepAlive bool              `json:"keep_alive"`
		EnvVars   map[string]string `json:"env_vars"`
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// The body was consumed by the route; rebuild from the recording.
	raw, _ := json.Marshal(f.bodies["POST /v2/box"][len(f.bodies["POST /v2/box"])-1])
	_ = json.Unmarshal(raw, &in)
	f.seq++
	b := &fakeBox{
		ID: "box-" + strconv.Itoa(f.seq), Name: in.Name, Status: statusCreating, Runtime: in.Runtime,
		Labels: in.Labels, Env: in.EnvVars, KeepAlive: in.KeepAlive,
		Created: float64(time.Now().Unix()), Lag: f.newLag, Final: f.newFinal,
	}
	f.boxes[b.ID] = b
	f.reply(w, b.wire())
}

func (f *fakeUpstash) get(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.boxes[r.PathValue("id")]
	if !ok {
		f.fail(w, http.StatusNotFound, "box not found")
		return
	}
	f.reply(w, b.wire())
}

func (f *fakeUpstash) list(w http.ResponseWriter, r *http.Request) {
	label := r.URL.Query().Get("label")
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []map[string]any{}
	for _, b := range f.boxes {
		if label == "" || slices.Contains(b.Labels, label) {
			out = append(out, b.wire())
		}
	}
	f.reply(w, out)
}

func (f *fakeUpstash) remove(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.boxes[id]; !ok {
		f.fail(w, http.StatusNotFound, "box not found")
		return
	}
	delete(f.boxes, id)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeUpstash) exec(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	_, ok := f.boxes[r.PathValue("id")]
	reply := f.execReply
	if f.execFn != nil {
		last := f.bodies["POST /v2/box/{id}/exec"][len(f.bodies["POST /v2/box/{id}/exec"])-1]
		raw, _ := last["command"].([]any)
		command := make([]string, 0, len(raw))
		for _, a := range raw {
			s, _ := a.(string)
			command = append(command, s)
		}
		reply = f.execFn(command)
	}
	f.mu.Unlock()
	if !ok {
		f.fail(w, http.StatusNotFound, "box not found")
		return
	}
	if reply == nil {
		reply = map[string]any{wireExit: 0, wireOutput: ""}
	}
	f.reply(w, reply)
}

func (s *fakeSnap) wire() map[string]any {
	status := s.Status
	if s.Lag > 0 {
		s.Lag--
		status = statusCreating
	} else if s.Final != "" {
		status = s.Final
	}
	return map[string]any{
		"id": s.ID, "name": s.Name, "box_id": s.BoxID, "size_bytes": 1024, "status": status, "created_at": 1700000000,
	}
}

func (f *fakeUpstash) createSnapshot(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	boxID := r.PathValue("id")
	if _, ok := f.boxes[boxID]; !ok {
		f.fail(w, http.StatusNotFound, "box not found")
		return
	}
	pattern := "POST /v2/box/{id}/snapshots"
	name, _ := f.bodies[pattern][len(f.bodies[pattern])-1]["name"].(string)
	f.seq++
	s := &fakeSnap{ID: "snap-" + strconv.Itoa(f.seq), Name: name, BoxID: boxID, Status: statusCreating, Lag: f.snapLag, Final: f.snapFinal}
	f.snaps[boxID] = append(f.snaps[boxID], s)
	f.reply(w, map[string]any{"id": s.ID, "name": s.Name, "box_id": boxID, "status": statusCreating})
}

func (f *fakeUpstash) listSnapshots(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []map[string]any{}
	for _, s := range f.snaps[r.PathValue("id")] {
		out = append(out, s.wire())
	}
	f.reply(w, map[string]any{"snapshots": out})
}

func (f *fakeUpstash) removeSnapshot(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	boxID := r.PathValue("id")
	before := len(f.snaps[boxID])
	f.snaps[boxID] = slices.DeleteFunc(f.snaps[boxID], func(s *fakeSnap) bool { return s.ID == r.PathValue("snap") })
	if len(f.snaps[boxID]) == before {
		f.fail(w, http.StatusNotFound, "snapshot not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeUpstash) fromSnapshot(w http.ResponseWriter, _ *http.Request) {
	var in struct {
		SnapshotID string   `json:"snapshot_id"`
		Name       string   `json:"name"`
		Labels     []string `json:"labels"`
		Runtime    string   `json:"runtime"`
		KeepAlive  bool     `json:"keep_alive"`
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	const pattern = "POST /v2/box/from-snapshot"
	raw, _ := json.Marshal(f.bodies[pattern][len(f.bodies[pattern])-1])
	_ = json.Unmarshal(raw, &in)
	f.seq++
	b := &fakeBox{
		ID: "box-" + strconv.Itoa(f.seq), Name: in.Name, Status: statusCreating, Runtime: in.Runtime,
		Labels: in.Labels, KeepAlive: in.KeepAlive, Created: float64(time.Now().Unix()), Lag: f.newLag, Final: f.newFinal,
	}
	f.boxes[b.ID] = b
	f.reply(w, b.wire())
}

func (f *fakeUpstash) createPreview(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	boxID := r.PathValue("id")
	if _, ok := f.boxes[boxID]; !ok {
		f.fail(w, http.StatusNotFound, "box not found")
		return
	}
	const pattern = "POST /v2/box/{id}/preview"
	in := f.bodies[pattern][len(f.bodies[pattern])-1]
	port, _ := in["port"].(float64)
	// The real API takes booleans and rejects anything else.
	bearer := false
	if v, has := in["bearer_token"]; has {
		var isBool bool
		if bearer, isBool = v.(bool); !isBool {
			f.fail(w, http.StatusBadRequest, "Invalid request body")
			return
		}
	}
	p := map[string]any{
		"id": "pv-" + strconv.Itoa(len(f.previews[boxID])+1), "port": port,
		"url": "https://p" + strconv.Itoa(int(port)) + "-" + boxID + ".example.test", "bearer_token": bearer,
	}
	f.previews[boxID] = append(f.previews[boxID], p)
	out := maps.Clone(p)
	if bearer {
		out["token"] = fakePreviewToken
	}
	f.reply(w, out)
}

func (f *fakeUpstash) listPreviews(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.previews[r.PathValue("id")]
	if out == nil {
		out = []map[string]any{}
	}
	f.reply(w, map[string]any{"previews": out})
}

// seedSnap adds a ready snapshot to a Box.
func (f *fakeUpstash) seedSnap(boxID, id, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snaps[boxID] = append(f.snaps[boxID], &fakeSnap{ID: id, Name: name, BoxID: boxID, Status: snapReady})
}

// calls counts the recorded calls of a route.
func (f *fakeUpstash) calls(pattern string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies[pattern])
}

// body returns the n-th recorded JSON body of a route.
func (f *fakeUpstash) body(pattern string, n int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n >= len(f.bodies[pattern]) {
		f.t.Fatalf("no body #%d for %s", n, pattern)
	}
	return f.bodies[pattern][n]
}

// setFailure makes a route answer status until reset.
func (f *fakeUpstash) setFailure(pattern string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[pattern] = status
}

func newTestProvider(t *testing.T) (*Provider, *fakeUpstash) {
	t.Helper()
	f := newFake(t)
	p, err := NewWithBaseURL(f.srv.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	p.readyTimeout, p.readyInterval = 2*time.Second, time.Millisecond
	return p, f
}
