package upstash

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

var (
	// ErrMissingCredentials indicates the Upstash Box API key is not configured.
	ErrMissingCredentials = fmt.Errorf("upstash: missing API key: %w", sandbox.ErrNotConfigured)
	// ErrAlreadyExists is returned by a client when a sandbox name is taken.
	ErrAlreadyExists = errors.New("upstash: sandbox already exists")
	// ErrNotFound is returned by a client when a sandbox does not exist.
	ErrNotFound = errors.New("upstash: not found")
)

// APIError is a failed Upstash API call. Message is the text the server sent,
// never the request, so it carries no credentials.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("upstash: API returned status %d", e.Status)
	}
	return fmt.Sprintf("upstash: API returned status %d: %s", e.Status, e.Message)
}

func missingCredentialsErr() error {
	return usererr.Wrap(
		ErrMissingCredentials,
		"missing Upstash Box API key",
		"set KAXA_UPSTASH_BOX_API_KEY",
	)
}

// userErr turns client errors into user-facing errors and keeps credentials
// out of any message.
func userErr(err error, name string, secrets ...string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrAlreadyExists) {
		return usererr.Wrap(err, fmt.Sprintf("sandbox %q already exists", name),
			"choose another name or destroy the existing sandbox")
	}
	if errors.Is(err, ErrNotFound) {
		return usererr.Wrap(err, fmt.Sprintf("%q not found", name),
			"run kaxa list --provider upstash to see the sandboxes")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return usererr.Wrap(errors.New("upstash: request timed out"),
			fmt.Sprintf("upstash is still working on sandbox %q", name),
			"run kaxa list --provider upstash in a minute and retry")
	}
	if api, ok := errors.AsType[*APIError](err); ok {
		if ue := apiUserErr(api, secrets); ue != nil {
			return ue
		}
	}
	return redact(err, secrets...)
}

func apiUserErr(api *APIError, secrets []string) error {
	switch api.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return usererr.Wrap(redact(api, secrets...), "Upstash rejected the API key",
			"check KAXA_UPSTASH_BOX_API_KEY")
	case http.StatusTooManyRequests:
		return usererr.Wrap(redact(api, secrets...), "Upstash rate limit reached", "wait a moment and try again")
	}
	return nil
}

func redact(err error, secrets ...string) error {
	msg := err.Error()
	redacted := msg
	for _, s := range secrets {
		if s != "" {
			redacted = strings.ReplaceAll(redacted, s, "<redacted>")
		}
	}
	if redacted == msg {
		return err
	}
	return errors.New(redacted)
}
