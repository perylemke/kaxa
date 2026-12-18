---
paths:
  - "**/*.go"
---

# TDD

- Write a failing test before production code when adding behavior.
- Prefer table-driven tests with named subtests (`t.Run`).
- Call `t.Parallel()` in tests that do not share mutable state.
- Unit tests live next to the package; no build tag.
- Integration tests use `//go:build integration` under the package they exercise. They use in-memory fakes and must never call a paid API or need credentials.
- Tests that call the real Sprites, Modal, E2B, Docker, Daytona, Blaxel, Vercel, or Upstash APIs use `//go:build live` (`*_live_test.go`), run only through `make test-live`, and are not part of `make ci`.
- E2E and acceptance tests live under `test/e2e` and `test/acceptance` with `//go:build e2e` and `//go:build acceptance`.
- Use `t.Setenv`, `t.TempDir`, and `t.Helper()` instead of global env or fixed paths.
- Assert errors with `errors.Is` / `errors.As`; avoid brittle string matching on full error text unless necessary.
- Before a commit or push, `make test` and `make coverage` must pass.
- Every Go package you change in the commit must reach at least 90% statement coverage (`go tool cover -func`); packages the commit does not touch are out of scope.
