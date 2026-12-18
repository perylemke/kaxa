package upstash

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const testKey = "test-key-fixture"

func TestAPIErrorMessage(t *testing.T) {
	t.Parallel()
	if got := (&APIError{Status: 500}).Error(); !strings.Contains(got, "500") || strings.HasSuffix(got, ": ") {
		t.Fatalf("got %q", got)
	}
	if got := (&APIError{Status: 400, Message: "bad"}).Error(); !strings.HasSuffix(got, ": bad") {
		t.Fatalf("got %q", got)
	}
}

func TestUserErr(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		err      error
		wantNil  bool
		wantIs   error
		wantUser string
		wantHint string
	}{
		{name: "nil", err: nil, wantNil: true},
		{name: "already exists", err: ErrAlreadyExists, wantIs: ErrAlreadyExists, wantUser: `"box1" already exists`},
		{name: "not found", err: fmt.Errorf("x: %w", ErrNotFound), wantIs: ErrNotFound, wantHint: "kaxa list --provider upstash"},
		{name: "unauthorized", err: &APIError{Status: 401}, wantUser: "Upstash rejected the API key", wantHint: "KAXA_UPSTASH_BOX_API_KEY"},
		{name: "forbidden", err: &APIError{Status: 403}, wantUser: "Upstash rejected the API key", wantHint: "KAXA_UPSTASH_BOX_API_KEY"},
		{name: "rate limited", err: &APIError{Status: 429}, wantUser: "rate limit"},
		{name: "deadline", err: context.DeadlineExceeded, wantUser: "still working", wantHint: "kaxa list --provider upstash"},
		{name: "other status", err: &APIError{Status: 500, Message: "boom"}, wantUser: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := userErr(tt.err, "box1", testKey)
			if tt.wantNil {
				if got != nil {
					t.Fatalf("got %v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("got nil error")
			}
			if tt.wantIs != nil && !errors.Is(got, tt.wantIs) {
				t.Fatalf("errors.Is(%v, %v) = false", got, tt.wantIs)
			}
			if ue, ok := errors.AsType[*usererr.Error](got); ok {
				if !strings.Contains(ue.Message, tt.wantUser) {
					t.Fatalf("message %q lacks %q", ue.Message, tt.wantUser)
				}
				if !strings.Contains(ue.Hint, tt.wantHint) {
					t.Fatalf("hint %q lacks %q", ue.Hint, tt.wantHint)
				}
			} else if tt.wantUser != "" || tt.wantHint != "" {
				t.Fatalf("got %T, want *usererr.Error", got)
			}
		})
	}
}

func TestRedactKeepsKeyOutOfErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
	}{
		{"plain", errors.New("call failed with " + testKey)},
		{"api error", &APIError{Status: 500, Message: "echo " + testKey}},
		{"unauthorized api error", &APIError{Status: 401, Message: "bad " + testKey}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := userErr(tt.err, "box1", testKey)
			if strings.Contains(fmt.Sprint(got), testKey) {
				t.Fatalf("key leaked: %v", got)
			}
		})
	}
	t.Run("untouched error is returned as is", func(t *testing.T) {
		t.Parallel()
		in := errors.New("nothing secret")
		if got := redact(in, testKey, ""); !errors.Is(got, in) {
			t.Fatalf("got %v, want same error", got)
		}
	})
}

func TestMissingCredentialsErr(t *testing.T) {
	t.Parallel()
	err := missingCredentialsErr()
	if !errors.Is(err, sandbox.ErrNotConfigured) || !errors.Is(err, ErrMissingCredentials) {
		t.Fatalf("got %v", err)
	}
	ue, ok := errors.AsType[*usererr.Error](err)
	if !ok || !strings.Contains(ue.Hint, "KAXA_UPSTASH_BOX_API_KEY") {
		t.Fatalf("got %#v", err)
	}
}
