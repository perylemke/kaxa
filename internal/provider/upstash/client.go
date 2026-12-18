package upstash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/perylemke/kaxa/internal/sandbox"
)

const (
	defaultBaseURL = "https://us-east-1.box.upstash.com"
	headerAPIKey   = "X-Box-Api-Key" // #nosec G101 -- header name, not a credential value
	// requestTimeout bounds every REST call.
	requestTimeout = 2 * time.Minute
	maxErrorBody   = 4 << 10
	maxBody        = 8 << 20

	// defaultReadyTimeout bounds the wait for a new Box to leave "creating".
	defaultReadyTimeout = 300 * time.Second
	defaultReadyStart   = 100 * time.Millisecond
	readyBackoffCap     = 2 * time.Second

	statusCreating = "creating"
	statusIdle     = "idle"
	statusError    = "error"
	statusDeleted  = "deleted"

	// millisThreshold separates epoch seconds from epoch milliseconds.
	millisThreshold = 1e12
)

// Box is one Upstash Box as kaxa sees it.
type Box struct {
	ID        string
	Name      string
	Status    string
	Labels    []string
	Runtime   string
	Size      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateParams describes the Box to create.
type CreateParams struct {
	Name    string
	Labels  []string
	Runtime string
	// Env holds KEY=VALUE variables the Box starts with.
	Env []string
}

// apiClient is the REST surface the provider needs. Later operations extend it.
type apiClient interface {
	Create(ctx context.Context, p CreateParams) (Box, error)
	Get(ctx context.Context, id string) (Box, error)
	// List returns the Boxes, filtered by label when label is not empty.
	List(ctx context.Context, label string) ([]Box, error)
	Delete(ctx context.Context, id string) error
	// Exec runs argv in folder and waits for it to finish.
	Exec(ctx context.Context, id string, argv []string, folder string) (ExecResult, error)
	// CreateSnapshot starts a snapshot of a Box; it may still be "creating".
	CreateSnapshot(ctx context.Context, boxID, name string) (BoxSnapshot, error)
	ListSnapshots(ctx context.Context, boxID string) ([]BoxSnapshot, error)
	DeleteSnapshot(ctx context.Context, boxID, snapID string) error
	// CreateFromSnapshot starts a new Box from a snapshot.
	CreateFromSnapshot(ctx context.Context, snapID string, p CreateParams) (Box, error)
	// CreatePreview opens a preview URL for a port. A private preview asks the
	// server for a bearer token, which comes back in Preview.Token.
	CreatePreview(ctx context.Context, id string, port int, private bool) (Preview, error)
	ListPreviews(ctx context.Context, id string) ([]Preview, error)
	// OpenSession dials the exec-session WebSocket of a Box.
	OpenSession(ctx context.Context, boxID string) (*websocket.Conn, error)
}

// restClient is the HTTP client for the Box API.
type restClient struct {
	base, apiKey string
	http         *http.Client
	timeout      time.Duration
}

func newRESTClient(base, apiKey string) apiClient {
	return &restClient{base: strings.TrimRight(base, "/"), apiKey: apiKey, http: &http.Client{}, timeout: requestTimeout}
}

type wireBox struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Labels    []string `json:"labels"`
	Runtime   string   `json:"runtime"`
	Size      string   `json:"size"`
	CreatedAt float64  `json:"created_at"`
	UpdatedAt float64  `json:"updated_at"`
}

func (w wireBox) box() Box {
	return Box{
		ID: w.ID, Name: w.Name, Status: w.Status, Labels: w.Labels, Runtime: w.Runtime, Size: w.Size,
		CreatedAt: timeOf(w.CreatedAt), UpdatedAt: timeOf(w.UpdatedAt),
	}
}

// timeOf converts an API timestamp. The unit is not documented, so a value
// from 1e12 up is milliseconds and anything smaller is seconds.
func timeOf(n float64) time.Time {
	switch {
	case n <= 0:
		return time.Time{}
	case n >= millisThreshold:
		return time.UnixMilli(int64(n))
	default:
		return time.Unix(int64(n), 0)
	}
}

// envVars builds the env_vars object from KEY=VALUE strings. The error names
// the key at most, never the value.
func envVars(env []string) (map[string]string, error) {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		key, value, ok := strings.Cut(kv, "=")
		if !ok || !sandbox.ValidEnvKey(key) {
			return nil, errors.New("upstash: invalid environment variable, want KEY=VALUE with a valid name")
		}
		out[key] = value
	}
	return out, nil
}

func (c *restClient) Create(ctx context.Context, p CreateParams) (Box, error) {
	body := struct {
		Name      string            `json:"name,omitempty"`
		Labels    []string          `json:"labels,omitempty"`
		Runtime   string            `json:"runtime,omitempty"`
		KeepAlive bool              `json:"keep_alive"`
		EnvVars   map[string]string `json:"env_vars,omitempty"`
	}{Name: p.Name, Labels: p.Labels, Runtime: p.Runtime}
	if len(p.Env) > 0 {
		env, err := envVars(p.Env)
		if err != nil {
			return Box{}, err
		}
		body.EnvVars = env
	}
	var out wireBox
	if err := c.do(ctx, http.MethodPost, "/v2/box", nil, body, &out); err != nil {
		return Box{}, err
	}
	return out.box(), nil
}

func (c *restClient) Get(ctx context.Context, id string) (Box, error) {
	var out wireBox
	if err := c.do(ctx, http.MethodGet, "/v2/box/"+url.PathEscape(id), nil, nil, &out); err != nil {
		return Box{}, err
	}
	return out.box(), nil
}

func (c *restClient) List(ctx context.Context, label string) ([]Box, error) {
	var q url.Values
	if label != "" {
		q = url.Values{"label": {label}}
	}
	var out []wireBox
	if err := c.do(ctx, http.MethodGet, "/v2/box", q, nil, &out); err != nil {
		return nil, err
	}
	boxes := make([]Box, 0, len(out))
	for _, w := range out {
		boxes = append(boxes, w.box())
	}
	return boxes, nil
}

func (c *restClient) Delete(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v2/box/"+url.PathEscape(id), nil, nil, nil)
}

// BoxSnapshot is one snapshot of a Box.
type BoxSnapshot struct {
	ID        string
	Name      string
	BoxID     string
	Status    string
	SizeBytes int64
	CreatedAt time.Time
}

type wireSnapshot struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	BoxID     string  `json:"box_id"`
	SizeBytes int64   `json:"size_bytes"`
	Status    string  `json:"status"`
	CreatedAt float64 `json:"created_at"`
}

func (w wireSnapshot) snapshot() BoxSnapshot {
	return BoxSnapshot{
		ID: w.ID, Name: w.Name, BoxID: w.BoxID, Status: w.Status, SizeBytes: w.SizeBytes, CreatedAt: timeOf(w.CreatedAt),
	}
}

func snapshotsPath(boxID string) string { return "/v2/box/" + url.PathEscape(boxID) + "/snapshots" }

func (c *restClient) CreateSnapshot(ctx context.Context, boxID, name string) (BoxSnapshot, error) {
	var out wireSnapshot
	body := struct {
		Name string `json:"name"`
	}{Name: name}
	if err := c.do(ctx, http.MethodPost, snapshotsPath(boxID), nil, body, &out); err != nil {
		return BoxSnapshot{}, err
	}
	return out.snapshot(), nil
}

func (c *restClient) ListSnapshots(ctx context.Context, boxID string) ([]BoxSnapshot, error) {
	var out struct {
		Snapshots []wireSnapshot `json:"snapshots"`
	}
	if err := c.do(ctx, http.MethodGet, snapshotsPath(boxID), nil, nil, &out); err != nil {
		return nil, err
	}
	snaps := make([]BoxSnapshot, 0, len(out.Snapshots))
	for _, w := range out.Snapshots {
		snaps = append(snaps, w.snapshot())
	}
	return snaps, nil
}

func (c *restClient) DeleteSnapshot(ctx context.Context, boxID, snapID string) error {
	return c.do(ctx, http.MethodDelete, snapshotsPath(boxID)+"/"+url.PathEscape(snapID), nil, nil, nil)
}

func (c *restClient) CreateFromSnapshot(ctx context.Context, snapID string, p CreateParams) (Box, error) {
	body := struct {
		SnapshotID string            `json:"snapshot_id"`
		Name       string            `json:"name,omitempty"`
		Labels     []string          `json:"labels,omitempty"`
		Runtime    string            `json:"runtime,omitempty"`
		KeepAlive  bool              `json:"keep_alive"`
		EnvVars    map[string]string `json:"env_vars,omitempty"`
	}{SnapshotID: snapID, Name: p.Name, Labels: p.Labels, Runtime: p.Runtime}
	if len(p.Env) > 0 {
		env, err := envVars(p.Env)
		if err != nil {
			return Box{}, err
		}
		body.EnvVars = env
	}
	var out wireBox
	if err := c.do(ctx, http.MethodPost, "/v2/box/from-snapshot", nil, body, &out); err != nil {
		return Box{}, err
	}
	return out.box(), nil
}

// ExecResult is the outcome of a finished command.
type ExecResult struct {
	ExitCode int
	Output   string
	Error    string
}

// Exec runs a command with no time limit beyond ctx, since a command may run
// for a long time.
func (c *restClient) Exec(ctx context.Context, id string, argv []string, folder string) (ExecResult, error) {
	body := struct {
		Command []string `json:"command"`
		Folder  string   `json:"folder"`
	}{Command: argv, Folder: folder}
	var out struct {
		ExitCode int    `json:"exit_code"`
		Output   string `json:"output"`
		Error    string `json:"error"`
	}
	if err := c.doWithin(ctx, noLimit, http.MethodPost, "/v2/box/"+url.PathEscape(id)+"/exec", nil, body, &out); err != nil {
		return ExecResult{}, err
	}
	return ExecResult{ExitCode: out.ExitCode, Output: out.Output, Error: out.Error}, nil
}

// Preview is a URL that routes to a port of a Box.
type Preview struct {
	ID   string
	Port int
	URL  string
	// Private is true when the preview asks for a bearer token.
	Private bool
	// Token is the bearer token the server generated; empty for a public preview
	// and in listings.
	Token string
}

type wirePreview struct {
	ID          string `json:"id"`
	Port        int    `json:"port"`
	URL         string `json:"url"`
	BearerToken any    `json:"bearer_token"`
	Token       string `json:"token"`
}

// set reports whether an optional credential field carries a value. The API
// does not document its type, so a string, a bool, and an object all count.
func set(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	}
	return true
}

func (w wirePreview) preview() Preview {
	return Preview{ID: w.ID, Port: w.Port, URL: w.URL, Private: set(w.BearerToken)}
}

func previewPath(id string) string { return "/v2/box/" + url.PathEscape(id) + "/preview" }

func (c *restClient) CreatePreview(ctx context.Context, id string, port int, private bool) (Preview, error) {
	body := struct {
		Port        int  `json:"port"`
		BearerToken bool `json:"bearer_token,omitempty"`
	}{Port: port, BearerToken: private}
	var out wirePreview
	if err := c.do(ctx, http.MethodPost, previewPath(id), nil, body, &out); err != nil {
		return Preview{}, err
	}
	p := out.preview()
	p.Private = private
	p.Token = out.Token
	if p.Port == 0 {
		p.Port = port
	}
	return p, nil
}

func (c *restClient) ListPreviews(ctx context.Context, id string) ([]Preview, error) {
	var out struct {
		Previews []wirePreview `json:"previews"`
	}
	if err := c.do(ctx, http.MethodGet, previewPath(id), nil, nil, &out); err != nil {
		return nil, err
	}
	previews := make([]Preview, 0, len(out.Previews))
	for _, w := range out.Previews {
		previews = append(previews, w.preview())
	}
	return previews, nil
}

// OpenSession dials the exec-session endpoint. Only the API key header goes in
// the handshake. A refused handshake is an *APIError (404 also matches
// ErrNotFound).
func (c *restClient) OpenSession(ctx context.Context, boxID string) (*websocket.Conn, error) {
	target, err := sessionURL(c.base, boxID)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set(headerAPIKey, c.apiKey)
	dialer := websocket.Dialer{HandshakeTimeout: sessionDialTimeout}
	conn, resp, err := dialer.DialContext(ctx, target, header)
	if err != nil {
		if resp != nil {
			defer func() { _ = resp.Body.Close() }()
			return nil, apiErrorOf(resp)
		}
		return nil, err
	}
	return conn, nil
}

// do sends one JSON request. A non-2xx answer is an *APIError; 404 also
// matches ErrNotFound.
func (c *restClient) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	return c.doWithin(ctx, c.timeout, method, path, query, body, out)
}

// noLimit makes doWithin rely on the caller's context alone.
const noLimit time.Duration = -1

// doWithin is do with its own time limit; noLimit sets none.
func (c *restClient) doWithin(ctx context.Context, limit time.Duration, method, path string, query url.Values, body, out any) error {
	if limit == 0 {
		limit = requestTimeout
	}
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set(headerAPIKey, c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return apiErrorOf(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("upstash: decode response: %w", err)
	}
	return nil
}

// notFoundError is an API failure that also matches a sentinel with errors.Is.
type notFoundError struct {
	*APIError
	sentinel error
}

func (e *notFoundError) Unwrap() []error { return []error{e.APIError, e.sentinel} }

// apiErrorOf reads the message of a failed response, {"error":"..."}.
func apiErrorOf(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	msg := body.Error
	if msg == "" {
		msg = fmt.Sprintf("status %d", resp.StatusCode)
	}
	api := &APIError{Status: resp.StatusCode, Message: msg}
	if resp.StatusCode == http.StatusNotFound {
		return &notFoundError{APIError: api, sentinel: ErrNotFound}
	}
	return api
}

// waitReady polls a Box until it leaves "creating". An "error" or "deleted"
// Box fails the wait.
func (p *Provider) waitReady(ctx context.Context, id string) (Box, error) {
	api, _, err := p.clients()
	if err != nil {
		return Box{}, err
	}
	p.mu.Lock()
	limit, delay := p.readyTimeout, p.readyInterval
	p.mu.Unlock()
	if limit <= 0 {
		limit = defaultReadyTimeout
	}
	if delay <= 0 {
		delay = defaultReadyStart
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		box, err := api.Get(ctx, id)
		if err != nil {
			return Box{}, err
		}
		switch box.Status {
		case statusCreating:
		case statusError, statusDeleted:
			return Box{}, fmt.Errorf("upstash: box %s is in status %q", id, box.Status)
		default:
			return box, nil
		}
		select {
		case <-ctx.Done():
			return Box{}, fmt.Errorf("upstash: box %s is still creating: %w", id, ctx.Err())
		case <-time.After(delay):
		}
		delay = min(delay*3/2, readyBackoffCap)
	}
}
