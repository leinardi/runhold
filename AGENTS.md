# AGENTS.md

## What this is

**Runhold**: IaC-safe Docker Swarm/Compose runtime console. Observes runtime state, safe
interventions (restart, remove, terminal, logs), same-reference image digest refresh, scheduled
maintenance. Never authors or modifies service/stack definitions.

Full spec: [`docs/features/`](docs/features/). Per-feature implementation status:
[`docs/STATUS.md`](docs/STATUS.md) — check before assuming a feature exists or not.

## Components

- **controller** (`cmd/controller/`) — REST API, auth, inventory, audit log, agent hub, embedded web UI.
- **agent** (`cmd/agent/`) — per Docker node, local Engine socket, dials controller via WebSocket.
- **web UI** (`web/`) — Vue 3 SPA, embedded via `web/static.go` (`go:embed` of `web/dist/`).

### Backend package map (`internal/`)

| Package | Responsibility |
| --- | --- |
| `agent/collector` | Agent-side inventory collection from local Docker engine |
| `agent/executor` | Runs controller-dispatched actions against local Docker engine |
| `agent/logstream` | Agent-side log streaming |
| `agentstate` | Persists agent enrolled identity (agent_id + token) |
| `api/*` | HTTP handler per resource (`containers`, `services`, `nodes`, `tasks`, `volumes`, `networks`, `secrets`, `configs`, `agents`, `audit`, `logs`); `apierr` error envelopes; `stream` browser WS `/api/stream/events` |
| `audit` | Audit events — every mutating action records one |
| `auth/*` | `identity`, `localadmin`, `agenttoken`, `apitoken`, `rbac`, `reverseproxy` |
| `config` | koanf config (YAML + `RUNHOLD_*` env) |
| `db` | goose migrations, sqlc queries, `sqlcgen/` (generated — never hand-edit) |
| `db/dbtest` | Unit-test helper: fresh in-memory DB copied from a once-per-binary migrated image |
| `dispatcher` | Routes controller→agent actions over hub; **writes audit events** |
| `dockerclient` | **Sole production Docker SDK boundary** — depguard-enforced (exceptions: `agent/collector` read-only, `testenv`, `test/integration`) |
| `eventbus` | In-process pub-sub (inventory, audit, log events) |
| `logger` | slog wrapper — only place logging is configured |
| `redact` | Strips credentials (URL userinfo) from free text before it is stored or exported |
| `server` | chi router, middleware, routes, SPA serving |
| `transport/wire` | Controller↔agent JSON message types |
| `transport/hub` | Controller-side agent WS sessions |
| `transport/agent` | Agent-side WS transport |
| `testenv` | Integration-test cluster provisioning (DinD / Multipass) |

### Frontend layout (`web/src/`)

`api/` (typed modules + `types.gen.ts`), `components/`, `components/ui/` (shadcn-vue, generated),
`composables/`, `pages/`, `router/`, `i18n/`, `demo/` (`VITE_DEMO=1`), `styles/` (token bridge).

### Generated — never hand-edit

- `internal/db/sqlcgen/` — regen via `sqlc-generate` pre-commit hook.
- `web/src/api/types.gen.ts` — regen via `make api-types` after editing `api/openapi.yaml`.
- `web/src/components/ui/` — vendored shadcn-vue; extend by composition/variants only
  (see `design-system-guard` skill).

## Common commands

```bash
make go-build              # controller + agent → ./dist/
make go-test               # go test -race ./...
make verify-go             # go-build + go-test + go-vet
make verify-web            # frontend typecheck + lint + test
make verify                # both of the above
make check                 # pre-commit on all files
make check-stage           # pre-commit on staging area only
make run                   # dev stack (controller+agent) on :8080
make build                 # production: frontend + controller (SPA embedded)
make frontend-install      # npm install in web/
make frontend-dev          # Vite dev server :5173
make frontend-demo         # Vite dev server with demo fixtures
make api-types             # regen TS types from api/openapi.yaml
make go-test-integration   # DinD integration tests (Docker required; RUN=Test filters)
make go-test-image         # build the shipped images and smoke-test them (Docker required)
make audit-deps            # govulncheck + npm audit against known vulnerabilities (network)
make sweep-test-leaks      # GC leaked DinD containers/networks
make docs-screenshots      # re-render design-system screenshots (only when asked — see below)
make docker-build          # all three container images
make lab-up                # deploy the Runhold lab scenarios on the local engine (lab-up-standalone|compose|swarm)
make lab-status            # show the lab's objects and observed states
make lab-bump              # publish a new digest so the lab's stale-digest fixtures show an update
make lab-run               # make run with an agent that may refresh the lab's Compose projects
make lab-down              # remove only what the lab created (LAB_PURGE_IMAGES=1 also drops its pulls)
make lab-reset             # lab-down, then lab-up
```

Makefile pulls shared snippets from `leinardi/make-common@v1` into `.mk/`. Refresh: `make mk-common-update`.

## Commit messages

All commits MUST be Conventional Commits 1.0.0:

`<type>[scope][!]: <description>` + optional blank-line body + optional blank-line footers.

`type` required noun. Use `feat` for features, `fix` for bugs. Other nouns allowed: `docs`,
`test`, `refactor`, `chore`, `build`, `ci`, `perf`, `style`, `revert`.

`scope` optional noun in `()`. Description required after colon + space. Body free-form. Footers use
`Token: value` or `Token #value`; footer tokens use `-` not spaces, except `BREAKING CHANGE`.

Breaking change MUST use either `!` before `:` or footer `BREAKING CHANGE: description`.
`BREAKING-CHANGE` also valid. `BREAKING CHANGE` MUST be uppercase. If `!` used, description
describes break.

Examples: `feat(api): add restart endpoint`, `fix(web): keep filters`,
`feat(api)!: remove legacy token`.

## Validation matrix

Run before considering an edit done:

| You edited | Run |
| --- | --- |
| `**/*.go` | `make verify-go`, then `make check-stage` |
| `web/src/**` | `make verify-web`, then `scripts/check-file-budgets.sh` (ESLint cannot see a budgeted file grow — it is exempt from the ceiling) |
| `api/openapi.yaml` | `make api-types`, then `make verify-web` |
| `internal/db/queries/**` or `migrations/**` | commit → `sqlc-generate` hook regens; never edit `internal/db/sqlcgen/` |
| `internal/dockerclient/**`, `internal/agent/**`, `internal/transport/**` | `make go-test-integration` (Docker required) |
| `deployments/docker/controller.Dockerfile` | `make go-test-image` (Docker required; only the controller image is smoke-tested) |
| `go.mod`, `go.sum`, `web/package.json`, `web/package-lock.json` | `make audit-deps` (network required; the commit hooks run the same targets) |
| `scripts/check-suppressions.sh` | `go test ./test/suppressions/` (drives the script against scratch repositories) |
| `scripts/check-file-budgets.sh`, `.file-budgets`, `web/eslint.config.ts` | `go test ./test/filebudgets/ ./test/toolchain/` |
| `.pre-commit-config.yaml` fallow or audit-deps hooks, `web/package.json` fallow pin, `.fallow-baseline.json`, `.fallow-regression-baseline.json`, `.mk/audit-deps.mk` | `go test ./test/toolchain/` |

Do **not** run `make docs-screenshots` or commit regenerated PNGs under `docs/design_system/screenshots/`
unless the user explicitly asks. Pre-release, keeping screenshots current costs time and repository
space for no benefit; they will be refreshed deliberately before the first public release.

## Suppressions are ratcheted

Every in-file suppression is counted per rule against `.suppressions-baseline` by the
`check-suppressions` pre-commit hook (`scripts/check-suppressions.sh`): `//nolint:<linter>`,
`eslint-disable*`, `fallow-ignore-*`, `# shellcheck disable=`, `# hadolint ignore=`.

Adding one is allowed, but never silently: the hook refuses a commit that adds a suppression line
without changing the baseline in the same commit — including a swap, or a moved file, that leaves
the count unchanged. Prefer fixing the finding. If a suppression really is right, write it with a
reason comment, run `scripts/check-suppressions.sh --update`, and commit the baseline alongside it.
`--update` refreshes the `# reviewed` stamp even when no count moved, so a rearrangement always has
something to stage. A count that has fallen below its baseline fails the same way, with the same
fix: the file is meant to describe the repository, not a past one.

## Frontend files have a line ceiling

ESLint's `max-lines` holds every production `web/src` `.vue` and `.ts` file under the ceiling
declared on the `# ceiling` line of `.file-budgets` (400 today). Generated, vendored, demo-only and
test code is out of scope: `src/api/types.gen.ts`, `src/components/ui/`, `src/demo/`, `src/test/`
and `*.test.ts`/`*.spec.ts`.

The files that already exceeded the ceiling are exempted from the rule, and `.file-budgets` holds
each of them at its exact line count so the exemption can only shrink. The
`check-file-budgets` pre-commit hook (`scripts/check-file-budgets.sh`, also run by
`go test ./test/filebudgets/`) fails when a budgeted file grows, when it shrinks and its budget
still claims the old number, when it reaches the ceiling and the entry is still there, and when a
production file over the ceiling has no entry at all.

```bash
scripts/check-file-budgets.sh            # what the hook runs
scripts/check-file-budgets.sh --update   # after shortening a file: lowers and deletes entries only
```

`--update` never raises a budget and never adds a path — a file that grew has to be shortened, not
re-blessed. `--adopt` is the deliberate exception that records a file over the ceiling which has no
entry yet; it wrote the file in the first place, and reaching for it means arguing in review for a
new long file instead of splitting it.

## Dependency vulnerabilities

`make audit-deps` runs a pinned `govulncheck` over every Go package and `npm audit
--audit-level=high` for `web/` and for the gitignored local `scripts/` npm root when it is
installed. It needs the network. Run it as a mandatory step of the milestone health audit and
before going public, not only when something looks wrong.

The `audit-deps-go` and `audit-deps-web` pre-commit hooks run those same two targets — the Go one
is the full source-aware scan, `./...` and all, so expect a network round trip and minutes, not
seconds — but only when `go.mod`/`go.sum` or `web/package*.json` change. The trigger, not a reduced
scan, is what makes them **dependency-change checks**: they catch a bad upgrade as it is made, and
nothing else. They do not see a CVE disclosed later against a dependency nobody has touched since,
and because they never fire on a `.go` change they do not see new code reaching an
already-vulnerable API. Widening the trigger is not the fix — it would put that scan on every Go
commit. Neither hook runs the `scripts/` audit: that root is gitignored and machine-local, so an
advisory in it would refuse a commit no committed file can fix.

`govulncheck` reports standard-library findings against the toolchain that is installed locally,
not against the `go` directive. A wall of `Found in: net/http@go1.x.y` means the local Go is
behind; upgrade it rather than looking for something to change in the repository.

## Frontend dead-code gate

`fallow` is pinned to an exact version in `web/package.json` and run by the `frontend-fallow`
pre-commit hook through `npm --prefix web exec --no --`: the findings depend on the version, so a
binary of some other version would gate against baselines it never saw. Install the workspace
(`npm --prefix web ci`) before relying on the hook — `--no` keeps npm from fetching a missing
package, but with no local install npm can still reach a globally installed `fallow` of any
version.

Two committed baselines, both of which only ever forgive:

- `.fallow-baseline.json` holds the findings themselves. A finding it carries is accepted; any
  other one fails the commit, whatever its severity.
- `.fallow-regression-baseline.json` holds the issue counts left over once the findings baseline
  has been applied — zero today — and `--fail-on-regression` refuses a total above it.

When a new finding appears, fix it. When it is genuinely right to keep, regenerate both — in this
order, because the counts are taken with the findings already forgiven:

```bash
npm --prefix web exec --no -- fallow --quiet --skip dupes --skip health \
  --save-baseline .fallow-baseline.json
npm --prefix web exec --no -- fallow --quiet --skip dupes --skip health \
  --baseline .fallow-baseline.json --save-regression-baseline .fallow-regression-baseline.json
```

Bumping the pinned version means regenerating both in the same commit — `go test ./test/toolchain/`
fails when the baseline and the pin disagree, and also drives the gate itself against scratch
projects. That test runs the gate over this repository too, so a `web/src/**` edit that adds an
unbaselined finding fails `make verify-go` as well as `make verify-web`, and needs
`web/node_modules` installed to say anything at all. Duplication and complexity are skipped here and budgeted separately. This is separate
from the suppression ratchet above.

## Project skills

Read the matching skill before editing: `go-style-guide` (any `.go`), `design-system-guard`
(`web/**`, design docs), `mutating-action` (new/changed mutating endpoint or dockerclient
action), `db-and-migrations` (schema/queries), `api-contract` (`api/openapi.yaml`,
`internal/api/*`, `web/src/api/*`), `trust-boundary` (`internal/auth/**`, `internal/config/**`,
`internal/server/router.go` and its middleware, enrollment, tokens, Dockerfiles),
`vue-page-patterns` (any `web/**/*.test.ts` that mocks an `@/api/*` module; `web/src/pages/**`,
`web/src/components/detail/**`).

## Architecture

Decisions **locked** in
[`docs/features/technical-stack/decisions.md`](docs/features/technical-stack/decisions.md) —
wins over any summary. Key points:

- API: REST + OpenAPI 3 (`api/openapi.yaml`) via chi + WS event stream. ConnectRPC rejected.
- Controller↔Agent: reverse connectivity (agent dials out), agent tokens (bootstrap →
  persistent, hash-at-rest). mTLS deferred to v0.8.
- DB: SQLite (`modernc.org/sqlite`), goose, sqlc. Postgres optional later.
- Frontend: Vue 3 + TS (Vite, Vue Router, TanStack Query/Table, shadcn-vue/Reka UI,
  Tailwind v4, vue-i18n). xterm.js planned, not yet a dependency.

Full section: `docs/features/architecture.md`.

## Docs layout note

`docs/features/{principles.md,product.md,ui/,observability/}` are **symlinks** into
`docs/design_system/features/` (design-system tree mirrors Claude Design uploads). Either path
edits the same file. Windows: `git config core.symlinks true`.

## IaC safety constraint

Runhold may change runtime state but must not change declared deployment intent.
Core invariant. Never edit service specs, Compose files, image tags, environment variables,
mounts, labels, networks, secrets, or configs.

Mechanical guard: depguard (`.golangci.yaml`) restricts `github.com/docker/docker` imports to
`internal/dockerclient`, `internal/agent/collector`, `internal/testenv`, `test/integration`.
New runtime mutations go through `internal/dockerclient`; review against the invariant.

## Frontend constraints

Never introduce: Nuxt, SSR (pure SPA), GraphQL (REST + OpenAPI only), class-based Vue
components (Composition API + `<script setup>` only).

Match [`docs/design_system/`](docs/design_system/) visual contracts; tokens from
`colors_and_type.css` + `tokens.md`; mirror
[`ui_kits/console/`](docs/design_system/ui_kits/console/) (canonical prototype). shadcn-vue
primitives for shared chrome.

## Go / backend constraints

- `golangci-lint` v2, all linters, must pass (pre-commit enforced).
- Persistence via explicit interface (sqlc) — no inline raw SQL in business logic.
- Never log/store/export secret values, registry credentials, terminal session contents.
- Every mutating action must produce an audit event.
