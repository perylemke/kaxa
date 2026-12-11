package upstash

import (
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		ok    bool
	}{
		{"simple", "dev", true},
		{"with separators", "a1_b-c", true},
		{"max length", strings.Repeat("a", 63), true},
		{"too long", strings.Repeat("a", 64), false},
		{"empty", "", false},
		{"uppercase", "Dev", false},
		{"leading hyphen", "-dev", false},
		{"space", "a b", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := validateName(tt.input) == nil; got != tt.ok {
				t.Fatalf("validateName(%q) ok = %v, want %v", tt.input, got, tt.ok)
			}
		})
	}
}

func TestValidateRuntime(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		ok    bool
	}{
		{"empty is default", "", true},
		{"node", "node", true},
		{"alpine variant", "rust-alpine", true},
		{"unknown", "java", false},
		{"uppercase", "Node", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := validateRuntime(tt.input) == nil; got != tt.ok {
				t.Fatalf("validateRuntime(%q) ok = %v, want %v", tt.input, got, tt.ok)
			}
		})
	}
}

func TestDefaultRuntimeIsListed(t *testing.T) {
	t.Parallel()
	if err := validateRuntime(defaultRuntime); err != nil {
		t.Fatalf("default runtime rejected: %v", err)
	}
}
