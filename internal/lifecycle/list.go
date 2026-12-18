package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/perylemke/kaxa/internal/config"
	"github.com/perylemke/kaxa/internal/registry"
	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

// ListTargets returns every available provider that has credentials, keyed by
// name, and their names in registry order. The default provider setting does
// not narrow it. It is a user error when no provider is usable.
func ListTargets(reg *registry.Registry, cfg config.Config) (map[string]sandbox.Provider, []string, error) {
	providers := map[string]sandbox.Provider{}
	var names []string
	for _, name := range reg.Names() {
		p, err := ResolveProvider(reg, cfg, name)
		if errors.Is(err, sandbox.ErrNotConfigured) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if !sandbox.IsAvailable(p) {
			continue
		}
		providers[name] = p
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, nil, usererr.New(
			"no provider is configured",
			"set KAXA_SPRITES_TOKEN, KAXA_E2B_API_KEY, KAXA_DAYTONA_API_KEY, KAXA_MODAL_TOKEN_ID and KAXA_MODAL_TOKEN_SECRET, KAXA_DOCKER_ID and KAXA_DOCKER_PAT for docker, KAXA_BLAXEL_API_KEY and KAXA_BLAXEL_WORKSPACE for blaxel, or KAXA_VERCEL_TOKEN and KAXA_VERCEL_PROJECT for vercel, or KAXA_UPSTASH_BOX_API_KEY for upstash",
		)
	}
	return providers, names, nil
}

// CollectSandboxes lists every named provider at the same time and returns the
// result in the order of names. A provider that fails is returned in failures
// and skipped while another succeeds; if all fail, err joins their errors.
func CollectSandboxes(ctx context.Context, providers map[string]sandbox.Provider, names []string) (infos []sandbox.Info, failures []error, err error) {
	type listed struct {
		infos []sandbox.Info
		err   error
	}
	results := make([]listed, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			results[i].infos, results[i].err = providers[name].List(ctx)
		})
	}
	wg.Wait()

	ok := 0
	for i, name := range names {
		if results[i].err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, results[i].err))
			continue
		}
		ok++
		for _, info := range results[i].infos {
			if info.Provider == "" {
				info.Provider = name
			}
			infos = append(infos, info)
		}
	}
	if ok == 0 {
		return nil, nil, errors.Join(failures...)
	}
	return infos, failures, nil
}
