package upstash

import (
	"fmt"
	"strings"

	"github.com/perylemke/kaxa/internal/usererr"
)

// homeDir is the default working directory of a Box.
const homeDir = "/workspace/home"

// HomeDir is the default working directory of a Box.
func (p *Provider) HomeDir() string { return homeDir }

// RepoDir is the directory for the repository named repo.
func (p *Provider) RepoDir(repo string) (string, error) {
	if err := validateRepoDir(repo); err != nil {
		return "", err
	}
	return homeDir + "/" + repo, nil
}

func validateRepoDir(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return usererr.New(fmt.Sprintf("invalid repository directory %q", name), "use a single path segment")
	}
	return nil
}
