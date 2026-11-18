# AGENTS.md

**Runhold** is an IaC-safe Docker Swarm/Compose runtime console. It observes runtime state and
offers safe interventions: restart, remove, terminal, logs, same-reference image digest refresh and
scheduled maintenance. It never authors or modifies a service or stack definition.

- **controller** (`cmd/controller/`): the REST API, auth, inventory, audit log and agent hub, and it
  serves the embedded web UI.
- **agent** (`cmd/agent/`): one per Docker node, on the local Engine socket, dialing the controller
  over WebSocket.
- **web UI** (`web/`): a Vue 3 SPA, embedded through `web/embed.go`. `web/src/` holds `api/`,
  `components/`, `composables/`, `pages/`, `router/`, `i18n/`, `demo/` (`VITE_DEMO=1`) and
  `styles/`.

The spec lives in [`docs/features/`](docs/features/README.md), and the locked decisions in
[`decisions.md`](docs/features/technical-stack/decisions.md), which wins over any summary. Check the
code before assuming that a feature exists.

`docs/features/{principles.md,product.md,ui/,observability/}` are **symlinks** into
`docs/design_system/features/`, the export of the Claude Design project. Either path edits the same
file.

## Never hand-edit

- `internal/db/sqlcgen/`. The `sqlc-generate` hook regenerates it from `internal/db/queries/` and
  the migrations.
- `web/src/api/types.gen.ts`. Run `make api-types` after editing `api/openapi.yaml`.
- `web/src/components/ui/`, vendored shadcn-vue. Extend it by composition and variants only.
- `.mk/{docker,help,go,password,pre-commit,web,parity}.mk`, `.mk/.mk-common-version` and
  `scripts/bootstrap-mk-common.sh`. These come from `leinardi/make-common@v1`: refresh them with
  `make mk-common-update`, and port a change upstream.
- The vendored skills in `skills-lock.json`. They are byte-exact upstream copies.

## Commands

`make help` lists every target. The ones used daily:

```bash
make run                   # dev stack (controller + agent) on :8080
make check                 # every pre-commit hook on every file
make verify                # verify-go, verify-rust, rust-test-testenv and verify-web
make verify-go             # build, go test -race, vet (untagged, integration, image), lint, meta-tests
make verify-rust           # cargo build, fmt --check, clippy, test and doc over the Rust workspace
make verify-web            # ESLint, vue-tsc, Vitest
make meta-tests            # the test/ meta-tests (Go)
make rust-meta-tests       # the meta crate's meta-tests (Rust)
make api-types             # regenerate web/src/api/types.gen.ts from api/openapi.yaml
make go-test-integration   # DinD integration tests (Docker; RUN=Test filters; tiers in testing.md)
make rust-test-integration # the Rust black-box suite on the dist/ binaries (Docker; go/go by default)
make rust-test-testenv     # the Rust harness library's unit tests (no Docker)
make go-test-image         # build the shipped images and smoke-test them (Docker)
make audit-deps            # govulncheck + npm audit (network)
make demo-parity           # prototype vs Vue demo (on demand; MATRIX=full, SCENARIO=)
make lab-up                # deploy the lab scenarios on the local engine (lab-down removes them)
make lab-run               # the dev stack on the lab; AGENT_IMPL=rust runs the Rust agent
make lab-docker-run        # the same in containers; DOCKER_RUN_AGENT_IMAGE=rust-agent-compose
make build                 # production: web-build, then go-build with the SPA embedded
```

Do **not** run `make docs-screenshots` or commit regenerated PNGs under
`docs/design_system/screenshots/` unless the user asks.

## Commit messages

Every commit is a Conventional Commit **with a scope**: `<type>(<scope>)[!]: <description>`. The
`conventional-pre-commit` commit-msg hook enforces it. The types are `feat`, `fix`, `docs`, `test`,
`refactor`, `perf`, `build`, `ci`, `chore`, `style` and `revert`.

`svu` derives the release version from the commits since the last tag, so a wrong type ships a
wrong version:

| Release | Commit | Example |
| --- | --- | --- |
| major | any type with `!` before the colon, or a `BREAKING CHANGE:` footer | `feat(api)!: remove legacy token` |
| minor | `feat` | `feat(maintenance): add a prune retention window` |
| patch | `fix` | `fix(web): keep filters` |
| none | `perf`, `refactor`, `build`, `ci`, `chore`, `docs`, `style`, `test`, `revert` | `test(terminal): order the start-versus-close tests with gates` |

- **Pick the type by whether the change should ship, not by what kind of change it is.** Anything
  users should receive in the binaries, images or web UI is `fix` or `feat`, even when it is a
  refactor, a performance change or a revert of a shipped change.
- `svu` matches `feat`/`fix` anywhere in the subject, so `prefix:` counts as `fix:`. Avoid a word
  ending in either directly before a colon.

See [`docs/release.md`](docs/release.md).

## Rules

- **IaC safety, the core invariant.** Runhold may change runtime state but never declared
  deployment intent. Never edit service specs, Compose files, image tags, environment variables,
  mounts, labels, networks, secrets or configs.
- **The Docker SDK boundary.** depguard (`.golangci.yaml`) allows `github.com/docker/docker/…` and
  `github.com/moby/moby/…` only in `internal/dockerclient`, `internal/agent/collector` (read-only),
  `internal/testenv` and `test/integration`. A new runtime mutation goes through
  `internal/dockerclient` and is reviewed against the invariant (`mutating-action` skill).
- **Every mutating action records an audit event.** The policy depends on the mutation class:
  same transaction, intent before dispatch, 207 on an unrecordable success, or a written retry
  policy (`go-style-guide` §18).
- **Never log, store or export** secret values, registry credentials or terminal session contents.
  Free text from outside the controller goes through `redact.Credentials` before it is stored.
- **Security-shaped code fails closed** (`trust-boundary` skill): auth, config, the router and its
  middleware, enrollment, tokens, Dockerfiles.
- **Every source file carries the GPL-3.0-or-later header**, with the year of its first commit.
  `scripts/check-license-headers.sh` lists the exempt trees.
- **Before writing a helper, find the one that exists**: `go-style-guide` §16 for Go,
  `vue-page-patterns` §3 for composables.
- **A removed user-visible surface needs the spec line that retired it.** A test rewritten to
  assert absence is not that line.
- **A suppression (`//nolint`, `eslint-disable`, …) says why the fix does not apply**, and shows
  that the extraction was attempted.
- **Comments say why; history goes in the commit body.**
- **Go:** golangci-lint v2 with every linter must pass. Persistence goes through sqlc, with no
  inline SQL in business logic.
- **Frontend:** a pure SPA, with no Nuxt, no SSR and no GraphQL. Composition API and
  `<script setup>` only. Tokens only, and the
  [console prototype](docs/design_system/ui_kits/console/) is the visual reference
  (`design-system-guard` skill). A production file stays under ESLint's 400-line `max-lines`.
  Tests never re-declare a query-key factory in a mock.
- **Rust port.** While the port to Rust runs ([`docs/rust-port.md`](docs/rust-port.md) is its
  record), load the `rust-port-go` skill for any Rust work, and record each new Go-to-Rust trap
  in that skill as *trap → fix → evidence*. The skill moves back to the maintainer's user skills
  after the port.

## Dependencies and dead code

- **`make audit-deps`** needs the network. The `audit-deps-*` hooks run it only when `go.mod`,
  `go.sum` or `web/package*.json` change. `.npm-audit-exceptions` holds expiring, reasoned
  exceptions, and only for advisories that production dependencies cannot reach, or reach only
  through the build-time plugins an entry's `build-only:` list names (the script checks the list).
- **govulncheck** reports standard-library findings against the locally installed Go. If it flags
  the standard library, upgrade Go rather than changing the repository.
- **fallow** is pinned exactly in `web/package.json`; Dependabot bumps it and the hook runs that
  exact binary. `.fallow-baseline.json` holds only reviewed, accepted findings; any other finding
  fails. To accept one, regenerate the file:

```bash
npm --prefix web exec --no -- fallow --quiet --skip dupes --skip health \
  --save-baseline .fallow-baseline.json
```

## Validation

1. `make check` runs on every commit through the hooks. It includes the Go product tests, the
   meta-tests and the lychee link check. Run `make verify-go`, `make verify-rust` or
   `make verify-web` for the side you touched.
2. After editing `api/openapi.yaml`, run `make api-types`, then `make verify-web`.
3. After touching `internal/dockerclient`, `internal/agent` or `internal/transport`, run
   `make go-test-integration`. After touching `testenv/`, run `make rust-test-integration`.
4. After touching a Dockerfile, run `make go-test-image`.
5. After a dependency change, run `make audit-deps`.
6. Docs wrap at 100 columns.
7. Demo parity, parity triage and QA rounds are on demand, through their skills.
