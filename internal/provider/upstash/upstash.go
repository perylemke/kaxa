// Package upstash is the Upstash Box provider.
//
// Upstash has no Go SDK, so the package talks to the REST API with net/http.
// A Box is persistent: its filesystem survives, and the default runtime is
// node unless a create names another one. A Box pauses on its own when idle
// and wakes on the next exec, so kaxa has no pause or resume step. The console uses the
// exec-session WebSocket of the Box, with the API key only in the handshake
// header. There is no restart and no repository sync.
package upstash

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

// ProviderName is the registry name of the provider.
const ProviderName = "upstash"

// Provider implements sandbox.Provider for Upstash Box.
type Provider struct {
	mu                          sync.Mutex
	apiKey                      string
	api                         apiClient
	readyTimeout, readyInterval time.Duration
	// apiReadyTimeout and apiReadyInterval bound the wait in PublishAPI.
	apiReadyTimeout, apiReadyInterval time.Duration
	// previewTokens holds private preview tokens by sandbox ID until read once.
	previewTokens sync.Map
	// sessionStartTimeout bounds the wait for a console to start, and pingInterval
	// is the console keepalive period; zero means the default.
	sessionStartTimeout, pingInterval time.Duration
}

// New returns an Upstash provider. Call Configure before use.
func New() *Provider { return &Provider{} }

// NewWithClient returns a provider wired to a custom client (tests).
func NewWithClient(api apiClient, apiKey string) *Provider {
	return &Provider{api: api, apiKey: apiKey, readyTimeout: time.Second, readyInterval: time.Millisecond}
}

// NewWithBaseURL returns a provider that calls base instead of the default
// Upstash endpoint. The key only goes to an HTTPS URL or a loopback address,
// so tests can use httptest and nothing else can redirect it.
func NewWithBaseURL(base, apiKey string) (*Provider, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("upstash: invalid base URL %q", base)
	}
	if u.Scheme != "https" && !isLoopback(u.Hostname()) {
		return nil, errors.New("upstash: the API key is only sent to HTTPS URLs or loopback")
	}
	return &Provider{apiKey: apiKey, api: newRESTClient(base, apiKey)}, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Configure sets the API key and builds the client. Configuring the same key
// again keeps the client, so concurrent callers (such as the MCP server) do
// not replace a client that is in use.
func (p *Provider) Configure(apiKey string) error {
	if apiKey == "" {
		return missingCredentialsErr()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.api != nil && subtle.ConstantTimeCompare([]byte(apiKey), []byte(p.apiKey)) == 1 {
		return nil
	}
	p.apiKey = apiKey
	p.api = newRESTClient(defaultBaseURL, apiKey)
	return nil
}

// Name returns the registry name for Upstash.
func (p *Provider) Name() string { return ProviderName }

// Available reports whether an API key is configured.
func (p *Provider) Available() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.api != nil
}

// clients returns the configured client and the secrets to keep out of errors.
func (p *Provider) clients() (apiClient, []string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.api == nil {
		return nil, nil, missingCredentialsErr()
	}
	return p.api, []string{p.apiKey}, nil
}

// markerLabel is on every Box kaxa creates, so List shows only those.
const markerLabel = "kaxa-managed"

const (
	minAPIPort = 1024
	maxAPIPort = 65535
	// cleanupTimeout bounds the delete of a Box that failed to start.
	cleanupTimeout = 30 * time.Second
)

// SupportsTemplate marks Spec.Template as a runtime name.
func (p *Provider) SupportsTemplate() {}

// ListTemplates returns the fixed runtime catalog.
func (p *Provider) ListTemplates(context.Context) ([]sandbox.TemplateOption, error) {
	out := make([]sandbox.TemplateOption, 0, len(runtimes))
	for _, r := range runtimes {
		label := r
		if r == defaultRuntime {
			label += " (default)"
		}
		out = append(out, sandbox.TemplateOption{Name: r, Label: label})
	}
	return out, nil
}

// Create starts a Box named after the kaxa sandbox and waits until it is ready.
func (p *Provider) Create(ctx context.Context, spec sandbox.Spec) (sandbox.ID, error) {
	if err := validateName(spec.Name); err != nil {
		return "", err
	}
	if err := validateRuntime(spec.Template); err != nil {
		return "", err
	}
	if spec.ExposeAPI && (spec.APIPort < minAPIPort || spec.APIPort > maxAPIPort) {
		return "", usererr.New(
			fmt.Sprintf("invalid api port %d for upstash", spec.APIPort),
			fmt.Sprintf("use a port from %d to %d", minAPIPort, maxAPIPort),
		)
	}
	if _, err := envVars(spec.Env); err != nil {
		return "", usererr.Wrap(err, "invalid environment variable", "use KEY=VALUE with a valid name")
	}
	api, secrets, err := p.clients()
	if err != nil {
		return "", err
	}
	if _, err := findByName(ctx, api, spec.Name); err == nil {
		return "", userErr(ErrAlreadyExists, spec.Name, secrets...)
	} else if !errors.Is(err, ErrNotFound) {
		return "", userErr(err, spec.Name, secrets...)
	}
	runtime := spec.Template
	if runtime == "" {
		runtime = defaultRuntime
	}
	box, err := api.Create(ctx, CreateParams{
		Name: spec.Name, Labels: append([]string{markerLabel}, spec.Labels...), Runtime: runtime, Env: spec.Env,
	})
	if err != nil {
		return "", userErr(err, spec.Name, secrets...)
	}
	if _, err := p.waitReady(ctx, box.ID); err != nil {
		discard(api, box.ID, err)
		return "", userErr(err, spec.Name, secrets...)
	}
	return sandbox.ID(spec.Name), nil
}

// discard deletes a Box that never became ready, best effort and detached from
// the caller's context so a cancelled create still cleans up. A timeout or an
// API failure leaves the Box alone, since it may still be starting.
func discard(api apiClient, id string, cause error) {
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return
	}
	if _, isAPI := errors.AsType[*APIError](cause); isAPI {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), cleanupTimeout)
	defer cancel()
	_ = api.Delete(ctx, id)
}

// findByName looks a kaxa sandbox up among the Boxes carrying the marker.
func findByName(ctx context.Context, api apiClient, name string) (Box, error) {
	boxes, err := api.List(ctx, markerLabel)
	if err != nil {
		return Box{}, err
	}
	var found []Box
	for _, b := range boxes {
		if b.Name == name {
			found = append(found, b)
		}
	}
	switch len(found) {
	case 0:
		return Box{}, ErrNotFound
	case 1:
		return found[0], nil
	}
	return Box{}, usererr.New(
		fmt.Sprintf("more than one Upstash Box is named %q", name),
		"delete the duplicates in the Upstash console so each name is unique",
	)
}

// publicLabels drops the marker from a Box's labels.
func publicLabels(labels []string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if l != markerLabel {
			out = append(out, l)
		}
	}
	return out
}

// List returns the kaxa Boxes, sorted by name.
func (p *Provider) List(ctx context.Context) ([]sandbox.Info, error) {
	api, secrets, err := p.clients()
	if err != nil {
		return nil, err
	}
	boxes, err := api.List(ctx, markerLabel)
	if err != nil {
		return nil, userErr(err, "", secrets...)
	}
	slices.SortStableFunc(boxes, func(a, b Box) int { return strings.Compare(a.Name, b.Name) })
	out := make([]sandbox.Info, 0, len(boxes))
	for _, b := range boxes {
		out = append(out, sandbox.Info{
			ID: sandbox.ID(b.Name), Provider: ProviderName, Status: b.Status, Labels: publicLabels(b.Labels),
		})
	}
	return out, nil
}

// Inspect returns the details of one sandbox.
func (p *Provider) Inspect(ctx context.Context, id sandbox.ID) (sandbox.Detail, error) {
	api, secrets, err := p.clients()
	if err != nil {
		return sandbox.Detail{}, err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return sandbox.Detail{}, userErr(err, string(id), secrets...)
	}
	d := sandbox.Detail{
		ID: id, Provider: ProviderName, Status: b.Status, Labels: publicLabels(b.Labels),
		CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
	previews, err := api.ListPreviews(ctx, b.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return sandbox.Detail{}, userErr(err, string(id), secrets...)
	}
	if len(previews) > 0 {
		d.URL = previews[0].URL
		d.Auth = authBearer
		if !previews[0].Private {
			d.Auth = sandbox.URLAuthPublic
		}
	}
	d.Fields = upstashDetailFields(b, d.URL, d.Auth)
	return d, nil
}

// Destroy deletes the snapshots of the Box behind a sandbox name, then the Box.
func (p *Provider) Destroy(ctx context.Context, id sandbox.ID) error {
	api, secrets, err := p.clients()
	if err != nil {
		return err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return userErr(err, string(id), secrets...)
	}
	if err := deleteSnapshots(ctx, api, b.ID); err != nil {
		return userErr(err, string(id), secrets...)
	}
	return userErr(api.Delete(ctx, b.ID), string(id), secrets...)
}

// deleteSnapshots removes the snapshots of a Box, so none is left behind.
func deleteSnapshots(ctx context.Context, api apiClient, boxID string) error {
	snaps, err := api.ListSnapshots(ctx, boxID)
	if err != nil {
		return err
	}
	for _, s := range snaps {
		if s.Status == statusDeleted {
			continue
		}
		if err := api.DeleteSnapshot(ctx, boxID, s.ID); err != nil {
			return err
		}
	}
	return nil
}
