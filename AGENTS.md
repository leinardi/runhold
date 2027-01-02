# AGENTS.md

**Runhold** is an IaC-safe Docker Swarm/Compose runtime console. It observes runtime state and
offers safe interventions: restart, remove, terminal, logs, same-reference image digest refresh and
scheduled maintenance. It never authors or modifies a service or stack definition.

Both binaries are Rust, in one Cargo workspace:

- **controller** (`crates/runhold-controller/`): the REST API, auth, inventory, audit log and agent
  hub, and it serves the embedded web UI.
- **agent** (`crates/runhold-agent/`): one per Docker node, on the local Engine socket, dialing the
  controller over WebSocket.
- **shared crates:** `crates/runhold-protocol/` (the wire protocol and the rules both binaries
  share) and `crates/runhold-docker/` (the only product crate that talks to Docker).
- **test crates:** `contract/` (responses checked against `api/openapi.yaml`), `testenv/` (the
  black-box integration harness and suite) and `meta/` (the repository's meta-tests).
- **web UI** (`web/`): a Vue 3 SPA, built into `web/dist` and compiled into the controller
  (`http/spa.rs`). `web/src/` holds `api/`, `components/`, `composables/`, `pages/`, `router/`,
  `i18n/`, `demo/` (`VITE_DEMO=1`) and `styles/`.

The spec lives in [`docs/features/`](docs/features/README.md), and the locked decisions in
[`decisions.md`](docs/features/technical-stack/decisions.md), which wins over any summary. Check the
code before assuming that a feature exists.

## Never hand-edit

- `.sqlx/`, sqlx's offline query cache. Run `make sqlx-prepare` after changing a query or a
  migration; the `sqlx-prepare-check` hook fails a stale cache.
- `web/src/api/types.gen.ts`. Run `make api-types` after editing `api/openapi.yaml`.
- `web/src/components/ui/`, vendored shadcn-vue. Extend it by composition and variants only.
- `.mk/{docker,help,password,pre-commit,web,parity,rust,rust-release,image}.mk`,
  `.mk/.mk-common-version` and `scripts/bootstrap-mk-common.sh`. These come from
  `leinardi/make-common@v1`: refresh them with `make mk-common-update`, and port a change upstream.
- The vendored skills in `skills-lock.json`. They are byte-exact upstream copies. Where they differ
  from this repository, this file wins: run fallow as
  `npm --prefix web exec --no -- fallow --root web`, the version `web/package.json` pins, never a
  global install; and read `vue-best-practices`' references, and draw up its component map, only
  when the change needs them.
- `docs/design_system/`, the design snapshot, and the fonts, favicon and logomark the app ships
  from it. Fix the design in its claude.ai artifacts, then sync (`design-sync` skill); the
  `design-snapshot` hook checks every file against `docs/design_system/SOURCE.json`.

## Commands

`make help` lists every target. The ones used daily:

```bash
make run                   # dev stack (controller + agent) on :8080
make check                 # every pre-commit hook on every file
make verify                # verify-rust, rust-test-testenv and verify-web
make verify-rust           # cargo build, fmt --check, clippy, test and doc over the Rust workspace
make verify-web            # ESLint, vue-tsc, Vitest
make rust-meta-tests       # the meta crate's meta-tests
make api-types             # regenerate web/src/api/types.gen.ts from api/openapi.yaml
make sqlx-prepare          # regenerate .sqlx/ after a query or migration change
make rust-test-integration # the black-box suite on the built binaries (Docker; RUN=Test filters)
make rust-test-testenv     # the harness library's unit tests (no Docker)
make image-build-test      # build the prebuilt images from dist/ and test them (Docker)
make image-test-controls   # the image tiers' negative controls, after image-build-test (Docker)
make image-source-check    # the controller's runtime image against its build stage (Docker)
make audit-deps            # cargo-deny + npm audit (network)
make rust-deny-offline     # cargo-deny without the advisories, as CI (cargo fetch --locked first)
node scripts/design-import.mjs --check  # the design snapshot and the app's tokens (offline)
make lab-up                # deploy the lab scenarios on the local engine (lab-down removes them)
make lab-run               # the dev stack on the lab
make lab-docker-run        # the same in containers; DOCKER_RUN_{CONTROLLER,AGENT}_IMAGE
make locale-screenshots    # the console in one language (LOCALE=it), to review its translation
make build                 # production: web-build, then dist/controller and dist/agent
make demo-parity           # prototype vs Vue demo (on demand; MATRIX=full, SCENARIO=)
```

## Pull request reviews

[ai-code-review](https://github.com/leinardi/ai-code-review) reviews every pull request with Claude
(`.github/workflows/ai-review.yaml`, settings in `.ai-code-review.yaml`; the versions on `main`
count). The App `leinardi-ai-review-public` posts the results.

- **It starts by itself** when a pull request is opened, marked ready or pushed to. Comment `/review`,
  with nothing else in the comment, to get a review again or after a failed one. Every review uses the
  maintainer's Claude plan, so push finished work, not every small step.
- **One comment is the summary**, edited after each round: the result, the open findings and a prompt
  with all of them. New findings on the diff also get inline comments. Older reviews are hidden.
- **Check each finding against the code.** Fix it, or answer in its conversation why it does not hold:
  the next round reads the answer. Conversations about fixed findings are resolved automatically.
- **The required check `ai-code-review (main)`** is green when nothing blocks the merge, yellow while
  there is no result, and red for blocking findings or a failed review; its text gives the reason.
- **Approvals:** the App approves the maintainer's pull requests when nothing blocks them. It never
  approves those of bots, such as Dependabot, or from forks: they get the comment, the check and,
  where something blocks, a request for changes, and the maintainer decides. A fork's pull request
  needs a `/review` from the maintainer for each commit.
- A push makes the approval outdated, and a pull request has to be up to date with `main`: update it
  once, right before the merge.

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

See [`docs/internal/release.md`](docs/internal/release.md).

## Rules

- **IaC safety, the core invariant.** Runhold may change runtime state but never declared
  deployment intent. Never edit service specs, Compose files, image tags, environment variables,
  mounts, labels, networks, secrets or configs.
- **The Docker SDK boundary.** Only `runhold-docker` and `testenv` depend on the Docker SDK crates
  (bollard and rust-common's docker-client), proved by `deny-shipped-*.toml` and
  `meta/tests/docker_boundary.rs`. Inside `runhold-docker`, every call that changes Docker state is
  a `disallowed-methods` entry; a new runtime mutation goes through `runhold-docker`'s `ops.rs`
  with an `IaC-reviewed` `#[expect]` and is reviewed against the invariant (`mutating-action`
  skill). [`docs/features/technical-stack/rust.md`](docs/features/technical-stack/rust.md#lint-boundary)
  has the whole lint boundary.
- **Every mutating action records an audit event.** The policy depends on the mutation class:
  same transaction, intent before dispatch, 207 on an unrecordable success, or a written retry
  policy (`rust-style-guide` §4).
- **Never log, store or export** secret values, registry credentials or terminal session contents.
  Free text from outside the controller goes through `runhold_protocol::redact::credentials`
  before it is stored.
- **Security-shaped code fails closed** (`trust-boundary` skill): auth, config, the router and its
  middleware, enrollment, tokens, Dockerfiles.
- **Every source file carries the GPL-3.0-or-later header**, with the year of its first commit.
  `.license-headers.conf` lists the exempt trees; the hook that reads it comes from make-common.
- **Before writing a helper, find the one that exists**: `rust-style-guide` §2 for Rust,
  `vue-page-patterns` §3 for composables.
- **A removed user-visible surface needs the spec line that retired it.** A test rewritten to
  assert absence is not that line.
- **A suppression (`#[expect(..., reason = "...")]`, `eslint-disable`, …) says why the fix does
  not apply**, and shows that the extraction was attempted. Rust never uses `#[allow]`.
- **Comments say why; history goes in the commit body.**
- **Rust:** load `rust-style-guide` and `beautiful-rust:rust-best-practices`. `cargo fmt` and
  `cargo clippy -D warnings` with the workspace lints must pass. Persistence goes through sqlx's
  checked macros in the controller's `db::repo`, with no inline SQL in business logic
  (`db-and-migrations`).
- **Frontend:** a pure SPA, with no Nuxt, no SSR and no GraphQL. Composition API and
  `<script setup>` only. Tokens only (`design-system-guard` skill). The design snapshot in
  `docs/design_system/` wins on how the console looks, [`docs/features/`](docs/features/README.md)
  on behavior and copy, and `decisions.md` over both: read
  [`visual/foundations.md`](docs/features/ui/visual/foundations.md), the snapshot README's [Visual
  foundations](docs/design_system/README.md#visual-foundations) and the prototype's board before a
  UI change. A production file stays under ESLint's 400-line `max-lines`. Tests never re-declare
  a query-key factory in a mock.
- **Translations ship with the string.** A new or changed UI string is translated into every
  language in `SUPPORTED_LOCALES` in the same pull request, checked where it is shown
  (`make locale-screenshots LOCALE=`), by the rules in
  [`theming-and-i18n.md`](docs/features/ui/theming-and-i18n.md#internationalisation).
- **The port's record.** [`docs/internal/history/rust-port.md`](docs/internal/history/rust-port.md)
  records the Go-to-Rust port (done 2026-11-27): the findings and the decisions. The intended
  differences from Go are numbered in
  [`docs/features/technical-stack/rust.md`](docs/features/technical-stack/rust.md#intended-differences-from-go).
  A change that touches one of those differences says so, and cites its number.

## Dependencies and dead code

- **`make audit-deps`** needs the network: cargo-deny over the Rust graph and `npm audit` over
  `web/`. The `audit-deps-web` hook runs only when `web/package*.json` changes, and the `cargo-deny`
  hook only when a `Cargo.toml`, `Cargo.lock` or `deny.toml` changes. `.npm-audit-exceptions` holds
  expiring, reasoned exceptions, and only for advisories that production dependencies cannot reach,
  or reach only through the build-time plugins an entry's `build-only:` list names (the script
  checks the list). CI audits only the pull requests that change the dependencies, and the scheduled
  scan audits `main` daily. `make check` runs both audits whatever changed, so an advisory your change
  did not cause can fail it: fix that in its own pull request.
- **cargo-deny** reads `deny.toml` (advisories, licences, bans, sources); each shipped graph's bans
  are `deny-shipped-*.toml`, run by `make rust-deny-shipped`. An accepted advisory is an entry in
  `deny.toml` with its reason.
- **fallow** is pinned exactly in `web/package.json`; Dependabot bumps it and the hook runs that
  exact binary. It checks `web/`: dead code, import cycles and the npm dependencies (unused, unlisted,
  test-only). `web/.fallowrc.json` configures it, and `web/.fallow-baseline.json` holds only
  reviewed, accepted findings; any other finding fails. To accept one, regenerate the file:

```bash
npm --prefix web exec --no -- fallow --root web --quiet --skip-analyses duplication,health \
  --save-baseline web/.fallow-baseline.json
```

## Validation

1. `make check` runs on every commit through the hooks. It includes the Rust tests, the
   meta-tests and the Markdown link check. Run `make verify-rust` or `make verify-web` for the side
   you touched.
2. After editing `api/openapi.yaml`, run `make api-types`, then `make verify-web`.
3. After touching `crates/runhold-docker`, `crates/runhold-agent`, the controller's agent hub
   (`hub/`), `crates/runhold-protocol/src/wire` or `testenv/`, run `make rust-test-integration`.
4. After touching a Dockerfile, run `make image-build-test`, and `make image-source-check` for
   the controller's.
5. After a dependency change, run `make audit-deps`.
6. A new top-level file or folder needs a rule in `.github/ci-changes.rules`, which decides the CI
   jobs a pull request skips. Only a path that no skipped job reads may have `none`
   (`cargo test -p meta --test ci_gates`).
7. After touching `.github/workflows/release.yaml` or `scripts/release-images.sh`, run
   `make rust-meta-tests`, keep [`docs/internal/release.md`](docs/internal/release.md) in step, and
   dispatch a dry run once CI passed on the commit. The `build` job compiles with a read-only token;
   the `release` job, the only one that can write, never runs cargo, zig, npm or make
   (`meta/tests/release.rs`).
8. Docs wrap at 100 columns.
9. Demo parity and QA rounds are on demand, through their skills.
