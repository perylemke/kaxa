package upstash

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/perylemke/kaxa/internal/usererr"
)

var sandboxName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func validateName(name string) error {
	if !sandboxName.MatchString(name) {
		return usererr.New(
			fmt.Sprintf("invalid sandbox name %q", name),
			"use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit",
		)
	}
	return nil
}

// defaultRuntime is the runtime a create uses when it names none.
const defaultRuntime = "node"

var runtimes = []string{
	"node", "python", "golang", "ruby", "rust",
	"node-alpine", "python-alpine", "golang-alpine", "ruby-alpine", "rust-alpine",
}

// validateRuntime accepts an empty name, which means the default runtime.
func validateRuntime(name string) error {
	if name == "" || slices.Contains(runtimes, name) {
		return nil
	}
	return usererr.New(
		fmt.Sprintf("invalid runtime %q", name),
		"use one of: "+strings.Join(runtimes, ", "),
	)
}
