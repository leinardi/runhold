# AGENTS.md

## What this is

**Runhold**: IaC-safe Docker Swarm/Compose runtime console. Observes runtime state, safe
interventions (restart, remove, terminal, logs), same-reference image digest refresh, scheduled
maintenance. Never authors or modifies service/stack definitions.

Full spec: [`docs/features/`](docs/features/). Per-feature implementation status:
[`docs/STATUS.md`](docs/STATUS.md) — check before assuming a feature exists or not.

## Components

- **controller** (`cmd/controller/`) — REST API, auth, inventory, audit log, agent hub, embedded web
  UI.
- **agent** (`cmd/agent/`) — per Docker node, local Engine socket, dials controller via WebSocket.
- **web UI** (`web/`) — Vue 3 SPA, embedded via `web/embed.go` (`go:embed` of `web/dist/`).

### Package map

Every Go package in the module appears below, except the meta-tests under `test/`, the generated
`internal/db/sqlcgen` and the test-only helpers. `scripts/check-package-map.sh` (pre-commit hook
`check-package-map`) compares the table against `go list -tags=integration ./...` and fails both
ways: a package with no row, and a row naming a package that is gone. A `path/*` row covers that
whole subtree. Regenerating means editing this table by hand — the checker says which rows are
missing or stale.

<!-- package-map start -->

**Binaries and the embedded UI.**

| Package | Responsibility |
| --- | --- |
| `cmd/controller` | The controller binary: REST API, auth, inventory, audit log and agent hub, serving the embedded web UI |
| `cmd/agent` | The agent binary: one per Docker node, on the local Engine socket, dialing the controller over WebSocket |
| `web` | Embeds the built SPA (`web/dist/`) for the controller to serve |

**Agent side** — runs next to a Docker engine, dials the controller.

| Package | Responsibility |
| --- | --- |
| `internal/agent/*` | `collector` (inventory snapshots and delta events), `executor` (runs dispatched actions), `logstream` and `termsession` (live log and exec sessions), `dockerhealth` (daemon reachability), `composerefresh` and `composereport` (Compose refresh and capability reporting) |
| `internal/agentstate` | Persists the agent's enrolled identity (agent_id + token) |
| `internal/transport/agent` | Agent-side WebSocket transport to the controller |

**HTTP surface** — the controller's API and the router in front of it.

| Package | Responsibility |
| --- | --- |
| `internal/api/*` | One handler package per resource, plus the shared halves: `apierr` (the only error envelope), `resourceremove` (destructive preflight for networks/volumes/configs/secrets), `removedispatch` (the dispatch-and-respond tail the container and service removals share), `consumerview`, `imageview`, `releaseview`, `serviceview`, `inspectdispatch`, `stream` (browser WS and its tickets) |
| `internal/server` | chi router, middleware, route registration, CSRF, enrollment rate limit, SPA serving |
| `internal/auth/*` | `identity`, `localadmin`, `apitoken`, `agenttoken`, `rbac`, `reverseproxy`, and `admission` (the contract between a credential check and the failed-authentication throttle in front of it) |
| `internal/clientip` | Decides which peers are trusted proxies and resolves a request's effective client address — the only reader of `X-Forwarded-For` |
| `internal/ratelimit` | Keyed token bucket whose own key table is bounded, so a limiter cannot become the exhaustion it prevents |
| `internal/wsticket` | Short-lived single-use tickets authenticating a browser WebSocket upgrade |

**Dispatch and transport** — how a controller decision reaches an agent.

| Package | Responsibility |
| --- | --- |
| `internal/dispatcher` | Routes controller→agent actions over the hub; claims the action intent and lease, settles the outcome, **writes audit events** |
| `internal/opctx` | Builds the operation-owned context a mutation runs under, so a disconnect cannot cancel the audit write |
| `internal/transport/hub` | Controller-side agent WebSocket sessions, per-agent fencing, revocation |
| `internal/transport/wire` | Controller↔agent JSON message types |
| `internal/sessionsource` | The one question consumers ask of the hub — which connection an agent has up right now — as a leaf dependency |
| `internal/eventbus` | In-process pub-sub for inventory, audit and log events |

**Docker and Compose** — everything that reads or acts on an engine.

| Package | Responsibility |
| --- | --- |
| `internal/dockerclient` | **Sole production Docker SDK boundary** (`github.com/docker/docker/…` and `github.com/moby/moby/…`) — depguard-enforced (exceptions: `agent/collector` read-only, `testenv`, `test/integration`) |
| `internal/composeprobe` | Can this agent run Compose against this project at all — CLI present, files readable, and the file the agent reads is the file the daemon reads |
| `internal/composescan` | Reads a project's own files for the local paths it depends on, and whether the shape is refreshable |
| `internal/composedecl` | The contract for what an agent's Compose projects declare, with the controller-side sanitizing |
| `internal/composecap` | The contract between an agent's capability report and the controller's refresh decision |
| `internal/composeplan` | What a refresh is about, decided from controller state: backing containers, authorization, exact command |
| `internal/composeauth` | What the agent may hand the Compose CLI when `--pull always` needs a registry credential |
| `internal/composecli` | Agent-side preflight: everything that must be true before `compose up` may run |
| `internal/composelabels` | Names the `com.docker.compose.*` labels Compose stamps — read, never written |
| `internal/stacklabels` | Names the `com.docker.stack.*` labels `docker stack deploy` stamps — read, never written |
| `internal/labels` | Central reader for `runhold.*` container and service labels |
| `internal/runtimestats` | On-demand container CPU and memory samples through the agents, retained nowhere |
| `internal/terminal` | Controller-side browser terminal sessions: resolution, hub routing, lifetime, audit |

**Images and registries.**

| Package | Responsibility |
| --- | --- |
| `internal/image` | Image-reference parsing and update-eligibility predicates |
| `internal/imagecheck` | Resolves remote digests and computes each tracked workload's update state |
| `internal/imagecheck/checkmodel` | The check's data model, for code that must agree with the engine without depending on it |
| `internal/imagestate` | Derives a workload's image-policy state from its row and its latest cached check |
| `internal/registry` | Controller-side registry HTTP client; credential material is file-backed and never logged, stored or returned |
| `internal/registry/hostnorm` | One spelling per registry host, shared by config, references and credential lookups |
| `internal/semvertag` | Parses semver-like tags and reports which are newer releases of the one in use |
| `internal/rollout` | Reads Docker's own Swarm rollout state off a service row |

**Persistence and inventory.**

| Package | Responsibility |
| --- | --- |
| `internal/db` | goose migrations, sqlc queries, transactions (`sqlcgen/` is generated — never hand-edit) |
| `internal/db/migrations` | The SQL migration files, embedded at build time |
| `internal/inventorystore` | Persists what agents report, with the per-record guards (tombstones, ordering, partial readings) |
| `internal/workloadid` | Encodes and decodes a workload's identity |

**Product logic.**

| Package | Responsibility |
| --- | --- |
| `internal/maintenance` | The scheduled-maintenance engine: same-reference refresh, prune, retention |
| `internal/scheduler` | Drives configured jobs on their cron schedules through the same engine manual triggers use |
| `internal/consumers` | What is using this network, volume, config or secret, and is removing it safe |
| `internal/removal` | Whether Runhold supports removing a kind of resource at all — an allowlist, never an exclusion list |
| `internal/protectoverride` | Records the audit event a manual removal owes when it overrides `runhold.prune.protect` |
| `internal/problems` | Projects current state into the list an operator should be looking at now |
| `internal/taskfailure` | Whether a long-running Swarm service's failed tasks mean it is failing now — the crash-loop window the problems feed and the workloads list share |
| `internal/notify` | Notification engine: event registry, dedup and flap suppression, route matching, delivery |
| `internal/audit` | Audit events — every mutating action records one |

**Cross-cutting.**

| Package | Responsibility |
| --- | --- |
| `internal/config` | koanf config (YAML + `RUNHOLD_*` env), validation, startup warnings |
| `internal/logger` | slog wrapper — the only place logging is configured |
| `internal/redact` | Strips credentials (URL userinfo, WebSocket tickets) from free text before it is stored or exported, and environment values and log-driver secrets from inspect documents |
| `internal/metrics` | The canonical Prometheus metric set |
| `internal/buildinfo` | What this binary says it is; controller and agent report it the same way |
| `internal/pprofserve` | The loopback-only profiling listener, linked only into a binary built with the `pprof` tag |
| `internal/testenv` | Integration-test cluster provisioning (DinD / Multipass), behind the `integration` build tag |

<!-- package-map end -->

### Frontend layout (`web/src/`)

`api/` (typed modules + `types.gen.ts`), `components/`, `components/ui/` (shadcn-vue, generated),
`composables/`, `pages/`, `router/`, `i18n/`, `demo/` (`VITE_DEMO=1`), `styles/` (token bridge).

### Generated or vendored: never hand-edit

- `internal/db/sqlcgen/` — regen via `sqlc-generate` pre-commit hook.
- `web/src/api/types.gen.ts` — regen via `make api-types` after editing `api/openapi.yaml`.
- `web/src/components/ui/` — vendored shadcn-vue; extend by composition/variants only
  (see `design-system-guard` skill).
- `.mk/{docker,help,go,password,pre-commit,web,parity}.mk`, `.mk/.mk-common-version` and
  `scripts/bootstrap-mk-common.sh` — fetched from make-common; refresh with
  `make mk-common-update`, and port a change upstream instead.
- The vendored skills listed in `skills-lock.json` — byte-exact upstream copies, checked by their
  `computedHash`; every pre-commit hook excludes them.

## Common commands

```bash
make go-build              # controller + agent → ./dist/
make go-test               # go test -race ./...
make verify-go             # go-build + go-test + go-vet (untagged, integration, image) + go-lint
make go-lint               # golangci-lint over the whole module, through the pre-commit hook's pin
make verify-web            # web-lint (ESLint, vue-tsc) + web-test (Vitest)
make verify                # both of the above
make check                 # pre-commit on all files
make check-stage           # pre-commit on staging area only
make run                   # dev stack (controller+agent) on :8080
make docker-run            # same stack from the container images, on 127.0.0.1:8080 (DOCKER_RUN_AGENT_IMAGE=agent|agent-compose)
make docker-run-clean      # remove the containers and network a killed docker-run left behind
make build                 # production: web-build, then go-build (SPA embedded in the controller)
make web-install           # npm ci in web/ (the other web targets run it when the lockfile changes)
make web-dev               # Vite dev server :5173
make web-demo              # Vite dev server with demo fixtures
make web-build             # vite build into web/dist
make web-build-demo        # the demo SPA into web/dist-demo, which never ships
make web-test              # Vitest
make web-lint              # ESLint, then vue-tsc
make demo-parity           # compare the console prototype with the Vue demo against .parity-baseline (SCENARIO=, MATRIX=full)
make demo-parity-full      # the same over all eight theme × density × viewport projects
make demo-parity-update    # drop baseline entries a complete run no longer finds (demo-parity-accept REASON= adds)
make demo-parity-report    # the last run's HTML report: screenshots, heatmaps, snapshots
make demo-parity-servers   # both sites on the harness ports, for playwright-cli triage
make demo-parity-triage    # the parity triage helper over .parity-triage.json and the last run (CMD="drafts", CMD="close <id>", ...)
make api-types             # regen TS types from api/openapi.yaml
make go-test-integration   # DinD integration tests (Docker required; RUN=Test filters)
make go-test-image         # build the shipped images and smoke-test them (Docker required)
make audit-deps            # govulncheck + npm audit against known vulnerabilities (network)
make sweep-test-leaks      # GC leaked DinD containers/networks
make docs-screenshots      # re-render design-system screenshots (only when asked — see below)
make docker-build          # all three container images
make lab-up                # deploy the Runhold lab scenarios on the local engine (lab-up-standalone|compose|swarm); everything it deploys settles
make lab-status            # show the lab's objects and observed states
make lab-churn             # add the fixtures that never settle; deliberately not part of lab-up
make lab-bump              # publish a new digest so the lab's stale-digest fixtures show an update
make lab-run               # make run with an agent that may refresh the lab's Compose projects
make lab-docker-run        # make docker-run with the same agent config
make lab-down              # remove only what the lab created (LAB_PURGE_IMAGES=1 also drops its pulls)
make lab-reset             # lab-down, then lab-up
make idle-measure          # idle CPU windows with event census (IDLE_PIDS="controller=PID agent=PID dockerd=PID"; ~1 hour)
make idle-bench            # dockerd CPU per API call Runhold makes (IDLE_PIDS="dockerd=PID"; nothing else running)
```

Makefile pulls shared snippets from `leinardi/make-common@v1` into `.mk/`. Refresh:
`make mk-common-update`.

## Commit messages

All commits MUST be Conventional Commits 1.0.0 **with a scope**:
`<type>(<scope>)[!]: <description>`, optional blank-line body and footers. Enforced by the
`conventional-pre-commit` `commit-msg` hook (`--force-scope`, installed by
`make pre-commit-install`) and by the `conventional-commits` CI job. Types: `feat`, `fix`, `docs`,
`test`, `refactor`, `perf`, `build`, `ci`, `chore`, `style`, `revert`. Breaking changes use `!`
before `:` or a `BREAKING CHANGE:` footer. Release notes are not built from these messages:
`gh release create --generate-notes` lists the merged pull requests by title. Examples:
`fix(terminal): close the session when the agent disconnects`, `feat(api)!: remove legacy token`,
`ci(release): pin trivy`.

Release versions are derived by `svu` from the commits since the last tag, so a wrong type ships a
wrong version:

| Release | Commit | Example |
| --- | --- | --- |
| major | any type with `!` before the colon, or a `BREAKING CHANGE:` footer | `feat(api)!: remove legacy token` |
| minor | `feat` | `feat(maintenance): add a prune retention window` |
| patch | `fix` | `fix(web): keep filters` |
| none | everything else: `perf`, `refactor`, `build`, `ci`, `chore`, `docs`, `style`, `test`, `revert` | `test(terminal): order the start-versus-close tests with gates` |

The highest bump among the commits wins; with only "none" commits since the last tag, a release with
no version fails with "nothing to bump".

**Pick the type by whether the change should ship, not by what kind of change it is.** Anything that
changes the shipped binaries, images or web UI and that users should receive is `fix` (or `feat`),
even when it is a performance improvement, a refactor or a revert. Use `perf`, `refactor`, `style`
and `revert` only when the commit is deliberately not meant to trigger a release on its own. A
`revert` of a shipped `feat` or `fix` is itself a `fix`. `svu` matches `feat`/`fix` anywhere in the
subject (e.g. `prefix:` counts as `fix:`), so avoid a word ending in `feat` or `fix` directly before
a colon in other subjects. PRs land as merge commits, so every commit counts, not just the PR title.
See [`docs/release.md`](docs/release.md).

## Validation matrix

Run before considering an edit done. `make check` (every pre-commit hook on every file; the
`pre-commit-all` CI job runs the same, minus the hooks a dedicated job runs) applies to every row.

| You edited | Run |
| --- | --- |
| `**/*.go` | `make verify-go`, then `make check-stage` |
| `web/src/**` | `make verify-web`, then `scripts/check-file-budgets.sh` (ESLint cannot see a budgeted file grow — it is exempt from the ceiling) |
| `api/openapi.yaml` | `make api-types`, then `make verify-web` |
| `internal/db/queries/**` or `migrations/**` | commit → `sqlc-generate` hook regens; never edit `internal/db/sqlcgen/` |
| `internal/dockerclient/**`, `internal/agent/**`, `internal/transport/**` | `make go-test-integration` (Docker required) |
| `deployments/docker/*.Dockerfile`, `.hadolint.yaml`, `.dockerignore` | `go test ./test/dockerfiles/ ./test/toolchain/` (hadolint runs in `make check`); for the controller, `make go-test-image` (Docker and `dhi.io` required; only the controller image is smoke-tested, embedded UI included) |
| `internal/testenv/**`, `test/integration/**`, `test/image/**` | `go test ./internal/testenv/...` (untagged), `make go-vet-integration go-vet-image`; `make go-test-integration` or `make go-test-image` when Docker is available |
| `go.mod`, `go.sum`, `web/package.json`, `web/package-lock.json` | `make audit-deps` (network required; the commit hooks run the same targets) |
| `.npm-audit-exceptions`, `scripts/npm-audit.mjs` | `go test ./test/npmaudit/ ./test/toolchain/`, `make audit-deps-web` (network required) |
| `scripts/check-suppressions.sh`, `.suppressions-baseline` | `go test ./test/suppressions/` (drives the script against scratch repositories) |
| `scripts/check-license-headers.sh` | `go test ./test/licenseheaders/` |
| `test/**` meta-tests, `test/internal/{gitenv,toolgate}` | `RUNHOLD_REQUIRE_TOOLS=1 go test ./test/...` (needs `web/node_modules` and golangci-lint, as the `repo-gates` CI job has), `make go-lint` |
| `scripts/check-package-map.sh`, the package map in this file | `go test ./test/packagemap/` |
| `.golangci.yaml` `docker-sdk-boundary` rule | `go test ./test/sdkboundary/` (with golangci-lint installed, it runs the linter on a scratch module), then `make go-lint` |
| `scripts/check-file-budgets.sh`, `.file-budgets`, `web/eslint.config.ts` | `go test ./test/filebudgets/ ./test/toolchain/` |
| `docs/design_system/ui_kits/console/**`, `web/src/**` except tests | `make demo-parity` (network on the first run; `make demo-parity-full` after a token, theme, density or layout change; `demo-parity` skill) |
| `web/parity/**`, `web/playwright.parity.config.ts`, `.parity-baseline` | `make verify-web`, then `make demo-parity` (`make demo-parity-full` when findings can change) |
| `web/parity/triage/**`, `.parity-triage.json` | `make verify-web`, then `make demo-parity-triage` |
| `.github/scripts/**` | `bash .github/scripts/binary-attestation-status.test.sh` (also the `release-scripts` CI job) |
| `.github/workflows/release.yaml` | `make check` (actionlint); a dry run of the release is the only end-to-end check, and needs the public repository (see `docs/release.md`) |
| `.github/workflows/**`, `.github/actions/**`, `.github/dependabot.yml` | `pre-commit run actionlint --all-files`, `go test ./test/toolchain/` (action pins, the Go and Node lines, vacuous flags) |
| `.pre-commit-config.yaml`, `Makefile`, `.mk/**` | `make check`, `go test ./test/toolchain/`, `make help` |
| `docs/**/*.md`, root `*.md` | `go test -count=1 ./test/docs/` (every relative link and its fragment resolves); lines wrap at 100 columns |
| `.agents/skills/**` | own skills: the `docs/**` row; vendored skills (`skills-lock.json`) are never edited |
| `.pre-commit-config.yaml` fallow or audit-deps hooks, `web/package.json` fallow pin or `allowScripts`, `web/.npmrc`, `.fallow-baseline.json`, `.fallow-regression-baseline.json`, `.mk/audit-deps.mk` | `go test ./test/toolchain/` |

Do **not** run `make docs-screenshots` or commit regenerated PNGs under
`docs/design_system/screenshots/` unless the user explicitly asks. Pre-release, keeping screenshots
current costs time and repository space for no benefit; they will be refreshed deliberately before
the first public release.

## Source files carry the licence header

Every tracked Go, shell, SQL, TypeScript, JavaScript and Vue source, Dockerfile, the Makefile and
each repo-local `.mk` fragment starts with the Runhold GPL-3.0-or-later notice (the IntelliJ "GNU
GPLv3" copyright profile in `.idea/copyright/` writes it). The `check-license-headers` pre-commit
hook (`scripts/check-license-headers.sh`, also run by `go test ./test/licenseheaders/`) fails on a
file that lacks it, or that carries a GPL-3.0-only or another project's notice. Generated code, the
shadcn-vue components, the vendored skills, the design-system export, the make-common files and the
MIT-licensed release helper in `.github/scripts/` are exempt; the script lists each with its reason.
A new file takes the year of its first commit.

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
declared on the `# ceiling` line of `.file-budgets`. Generated, vendored, demo-only and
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

`make audit-deps` runs a pinned `govulncheck -test` over every Go package, tests included, and
`npm audit --audit-level=high` for `web/` and for the gitignored local `scripts/` npm root when it
is installed. It needs the network. Run it as a mandatory step of the milestone health audit
([`docs/engineering/health-audit.md`](docs/engineering/health-audit.md)) and before going public
([`docs/engineering/going-public.md`](docs/engineering/going-public.md)), not only when something
looks wrong.

The `audit-deps-go` and `audit-deps-web` pre-commit hooks run those same two targets — the Go one
is the full source-aware scan, `./...` and all, so expect a network round trip and minutes, not
seconds — but only when `go.mod`/`go.sum` or `web/package*.json` change. The trigger, not a reduced
scan, is what makes them **dependency-change checks**: they catch a bad upgrade as it is made, and
nothing else. They do not see a CVE disclosed later against a dependency nobody has touched since,
and because they never fire on a `.go` change they do not see new code reaching an
already-vulnerable API. Widening the trigger is not the fix — it would put that scan on every Go
commit. Neither hook runs the `scripts/` audit: that root is gitignored and machine-local, so an
advisory in it would refuse a commit no committed file can fix.

`npm audit` cannot accept a single advisory, so `audit-deps-web` runs it through
`scripts/npm-audit.mjs`, which applies `.npm-audit-exceptions` and nothing else (the `scripts/`
root keeps the plain `npm audit`). An entry is one GitHub advisory ID, with its reason on the line
above and an expiry at most 92 days ahead. The script refuses an entry without a reason, an expired
or too-distant one, one for an advisory the audit no longer reports, and one for an advisory that a
production dependency reaches (`npm audit --omit=dev`), so only build and test tooling can be
excepted. An exception is the last resort, for an advisory with no fix: an upgrade, an npm
`overrides` entry or dropping the dependency come first. `go test ./test/npmaudit/` drives the
script. **Accepted today:** `GHSA-vfj7-8cjw-p6xm` (`braces`, every release vulnerable, no patched
version), reached only through `fast-glob` in the devDependencies `@intlify/unplugin-vue-i18n` and
`@vue/eslint-config-typescript`, on glob patterns from this repository's own configuration;
re-check by 2026-12-31, when the entry expires.

`govulncheck` reports standard-library findings against the toolchain that is installed locally,
not against the `go` directive. A wall of `Found in: net/http@go1.x.y` means the local Go is
behind; upgrade it rather than looking for something to change in the repository.

## Frontend dead-code gate

`fallow` is pinned to an exact version in `web/package.json` and run by the `web-fallow`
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
`web/node_modules` installed to say anything at all. Duplication and complexity are skipped here and
budgeted separately. This is separate from the suppression ratchet above.

## Project skills

Read the matching skill before editing: `go-style-guide` (any `.go`), `design-system-guard`
(`web/**`, design docs), `mutating-action` (new/changed mutating endpoint or dockerclient
action), `db-and-migrations` (schema/queries), `api-contract` (`api/openapi.yaml`,
`internal/api/*`, `web/src/api/*`), `trust-boundary` (`internal/auth/**`, `internal/config/**`,
`internal/server/router.go` and its middleware, enrollment, tokens, Dockerfiles),
`vue-page-patterns` (any `web/**/*.test.ts` that mocks an `@/api/*` module; `web/src/pages/**`,
`web/src/components/detail/**`), `demo-parity` (prototype vs demo differences,
`docs/design_system/ui_kits/console/**`, `web/src/demo/**`, `web/parity/**`), `parity-triage`
(working through the parity differences as clusters in `.parity-triage.json`; `/parity-triage`),
`qa-round` (an exploratory QA round against the lab, written to `docs/engineering/qa/`;
`/qa-round`).

## Quality rules not enforced by tooling

The hooks catch what a parser can see. These are the rules that decide whether a change is right,
and every one of them is a skill above rather than a linter:

- **Before writing a helper, find the one that exists.** `go-style-guide` §16 lists the shared Go
  helpers and what each replaces; `vue-page-patterns` §3 does the same for composables.
- **Audit policy depends on the mutation class**, not on one universal sentence — same transaction,
  intent before dispatch, 207 on an unrecordable success, or a written retry policy
  (`go-style-guide` §18, `mutating-action`).
- **Security-shaped code fails closed**: `trust-boundary`, before touching auth, config, the router
  and its middleware, enrollment, tokens or a Dockerfile.
- **A removed user-visible surface needs the spec line that retired it.** A test rewritten to
  assert absence is not that line (`adversarial-review` §5b).
- **A new suppression shows the extraction was attempted.** The ratchet proves only that the
  baseline moved deliberately (`adversarial-review` §5c).
- **Frontend tests never re-declare a query-key factory in a mock** (`vue-page-patterns` §1), and
  UI keeps to the design tokens (`design-system-guard`).
- **Comments say why; history goes in the commit body** (`go-style-guide` §17).

## Architecture

Decisions **locked** in
[`docs/features/technical-stack/decisions.md`](docs/features/technical-stack/decisions.md) —
wins over any summary. Key points:

- API: REST + OpenAPI 3 (`api/openapi.yaml`) via chi + WS event stream. ConnectRPC rejected.
- Controller↔Agent: reverse connectivity (agent dials out), agent tokens (bootstrap →
  persistent, hash-at-rest). mTLS deferred to v0.8.
- DB: SQLite (`modernc.org/sqlite`), goose, sqlc. Postgres optional later.
- Frontend: Vue 3 + TS (Vite, Vue Router, TanStack Query, shadcn-vue/Reka UI,
  Tailwind v4, vue-i18n, xterm.js for the browser terminal). Tables are plain markup: every
  list this console shows is filtered and sorted in its own composable, so TanStack Table was
  never wired up and its dependency is gone.

Full section: `docs/features/architecture.md`.

## Docs layout note

`docs/features/{principles.md,product.md,ui/,observability/}` are **symlinks** into
`docs/design_system/features/` (design-system tree mirrors Claude Design uploads). Either path
edits the same file. Windows: `git config core.symlinks true`.

## IaC safety constraint

Runhold may change runtime state but must not change declared deployment intent.
Core invariant. Never edit service specs, Compose files, image tags, environment variables,
mounts, labels, networks, secrets, or configs.

Mechanical guard: depguard (`.golangci.yaml`) restricts `github.com/docker/docker/…` and
`github.com/moby/moby/…` imports to `internal/dockerclient`, `internal/agent/collector`,
`internal/testenv`, `test/integration`. `go test ./test/sdkboundary/` pins the rule.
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
