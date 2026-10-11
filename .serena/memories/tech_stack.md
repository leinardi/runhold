# runhold — Tech Stack

## Backend (Go)

- Module: `github.com/leinardi/runhold`
- Go: 1.26
- Key deps: chi (router), coder/websocket, docker/docker SDK, koanf (config), goose (migrations),
  sqlc (queries), modernc.org/sqlite (driver, CGO-free), prometheus client, testify
- Linter: `golangci-lint` v2 (`default: all`); see `mem:conventions`
- Forbidden deps (depguard): `logrus` (use `internal/logger`), `github.com/pkg/errors` (use stdlib),
  `github.com/instana/testify` (use `stretchr/testify`); the Docker SDK
  (`github.com/docker/docker/…`, `github.com/moby/moby/…`) outside `internal/dockerclient`,
  `internal/agent/collector`, `internal/testenv`, `test/integration`

## Frontend (implemented, `web/`)

- Vue 3 + TypeScript, Vite 6, Vue Router 4, TanStack Query/Table, shadcn-vue (Reka UI), Tailwind v4,
  vue-i18n, vue-sonner, lucide icons
- Pure SPA — no Nuxt, no SSR, no GraphQL, no class-based components
- Generated: `src/api/types.gen.ts` (from `api/openapi.yaml`, `make api-types`);
  `src/components/ui/` (shadcn-vue, extend by composition)
- Tests: Vitest + Vue Test Utils (jsdom); lint: eslint 9 + vue-tsc
- Demo mode: `VITE_DEMO=1` (`npm run dev:demo`, `make frontend-demo`)

## API

- REST + OpenAPI 3: `api/openapi.yaml` is the contract; browser event stream via WebSocket
  `/api/stream/events`
- ConnectRPC/protobuf rejected (locked decision)

## Build

- `make` via `Makefile` + `.mk/` snippets from `leinardi/make-common@v1`
- Binaries → `dist/` via `make go-build`; production build `make build` (frontend embedded via
  go:embed)
- Docker images via `make docker-build` (buildx)
- Pre-commit hooks: golangci-lint, actionlint, markdownlint, shellcheck, yamllint, hadolint,
  sqlc-generate, frontend eslint/typecheck/test/fallow

## Key tooling versions

- golangci-lint: v2.12.2 (from `.pre-commit-config.yaml`)
- sqlc: v1.29.0 (pre-commit hook pin)
- Docker: dind image pins needed — never `:latest`
