# driftlock — Tech Stack

## Backend (Go)

- Module: `github.com/leinardi/driftlock`
- Go: 1.26
- Zero external deps today (`go.sum` absent)
- Linter: `golangci-lint` v2 (`default: all`); see `mem:conventions`
- Forbidden deps: `logrus` (use `internal/logger`), `github.com/pkg/errors` (use stdlib), `github.com/instana/testify` (use `stretchr/testify`)

## Frontend (planned, not started)

- Vue 3 + TypeScript, Vite, Vue Router, TanStack Query/Table, xterm.js
- Pure SPA — no Nuxt, no SSR, no GraphQL, no class-based components

## Build

- `make` via `Makefile` + `.mk/` snippets from `leinardi/make-common@v1`
- Binaries → `dist/` via `make go-build`
- Docker images via `make docker-build` (buildx)
- Pre-commit hooks: golangci-lint, actionlint, markdownlint, shellcheck, yamllint, hadolint

## Key tooling versions

- golangci-lint: v2.12.2 (from `.pre-commit-config.yaml`)
- Docker: dind image pins needed — never `:latest`
