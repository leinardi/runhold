# Rust port: design and provenance record

Runhold is being ported from Go to Rust: about 87k lines of Go production code (sqlcgen excluded)
and 127k of tests, in two binaries (the controller and the agent). The Vue SPA (`web/`) stays and
changes only where the API changes. This file is the permanent design and provenance record of the
Rust code: the design decisions with their reasons, the workspace layout, the crates, the lint
boundary, the intended differences from Go, the reuse policy and ledger, the Go fixtures, the
cleanup ledger, the findings made along the way and the milestone status.

- The port is **idiomatic, not literal**. Runhold is unreleased and private, so the Rust convention
  or crate wins wherever Go behaviour is incidental, nothing already built in rust-common or a
  maintained crate is re-implemented, and old databases, the old wire protocol and old agent
  tokens are dropped.
- The Go code stays the **behavioural authority** until the cutover (milestone M7 phase 1). Until
  then the Rust code lands beside it, under non-release commit types, and the shipped binaries,
  images and web UI do not change.
- **Every observable behaviour difference not in the numbered
  [differences table](#intended-differences-from-go) is a defect.** There is no exception for
  improvements: a new difference needs the maintainer's approval, and its next number in the table
  and its note in the owning spec page, before the change that introduces it lands.
- What must hold throughout: the IaC-safety invariant, the audit policy per mutation class, the
  never-log/store rules, fail-closed security code, the REST contract in `api/openapi.yaml` as the
  SPA uses it, and every behaviour the integration suite proves.
- The Go-to-Rust traps found along the way are recorded in the `rust-port-go` skill, kept in this
  repository (`.agents/skills/rust-port-go/`) during the port and moved back to the maintainer's
  user skills after it.
- This file is the port's `PORTING.md`, the one the `rust-port` and `rust-port-go` skills ask for:
  their "Deliberate differences" are rows of the differences table, each approved by the
  maintainer before it lands, never a note an implementer writes alone; their "Open questions" and
  "Preserved quirks" go under [Findings during the port](#findings-during-the-port); their API and
  test mappings are the [API map](#api-map) and [test map](#test-map); its verification is each
  commit body's gate list. No separate `PORTING.md` is written.
- [`engineering/rust-port-conventions.md`](engineering/rust-port-conventions.md) lists the sibling
  conventions the port must land on.

## Contents

- [Design decisions](#design-decisions)
- [Workspace layout](#workspace-layout)
- [Crates](#crates)
- [Lint boundary](#lint-boundary)
- [Intended differences from Go](#intended-differences-from-go)
- [Reuse policy](#reuse-policy)
- [Reuse ledger](#reuse-ledger)
- [Go fixtures](#go-fixtures)
- [Action coverage](#action-coverage)
- [Cleanup ledger](#cleanup-ledger)
- [Findings during the port](#findings-during-the-port)
- [API map](#api-map)
- [Test map](#test-map)
- [Milestone status](#milestone-status)
- [Follow-ups for sibling repositories](#follow-ups-for-sibling-repositories)

## Design decisions

| Area | Decision | Reason |
| --- | --- | --- |
| Persistence | sqlx (SQLite), `query!`/`query_as!` checked against a committed `.sqlx/` offline cache. The 44 goose migrations are squashed into **one baseline**, with no support for old databases; startup refuses a database that carries `goose_db_version`. The migration infrastructure stays, with a tested pattern for future data migrations (`db::testing::at_version(n, seed)`, then migrate, then assert). | Maintainer's decision (2026-11-12). Runhold is unreleased, so there is no installed base to migrate. Difference 11. |
| Execution model | One roadmap in 8 milestones (M0–M7), each run from its own plan file with frozen phases, one commit per phase, and a maintainer review between milestones. The **agent is ported first** and proven against the Go controller. | Maintainer's decision (2026-11-12). |
| Plan premises | Every decision is made in the milestone's plan. Where a premise could prove false, the plan gives a **fixed fallback** instead of a question; the phase applies it, records it under [Findings during the port](#findings-during-the-port) and carries on. Only an environment failure or a new behaviour difference stops a run. | A run never waits on a question its plan could have answered. |
| CI shape | The Rust `ci.yaml`, `integration.yaml` and `release.yaml` are written in BitGauge's shape and validated locally (actionlint, the meta-tests). The workflows stay disabled until the repository goes public (`engineering/going-public.md` §9). Commits go straight to `main`. No release is dispatched before M7 is complete. | Maintainer's decision (2026-11-12). The repository is private and `main` is unprotected; the local gates are the check. |
| Shared code | Code that two projects need goes to rust-common (or make-common) **first**, is released by tag and then pinned here; it is never copied back. Every improvement over a sibling's pattern gets a follow-up for the other repositories. Local work against unreleased rust-common uses an uncommitted `[patch."https://github.com/leinardi/rust-common"]` table. | Keeps the leinardi Rust projects from drifting. |
| Commits | Scoped Conventional Commits; until the cutover only non-release types (`build`, `refactor`, `test`, `docs`, `chore`, `ci`). M7 phase 1 is the one atomic `feat(runtime)!`. Each commit builds alone, names the skills loaded, lists the Go tests ported (every Rust test carries ``/// Go: `TestX` ``) and justifies each Go test not ported. | `svu` derives the version from the commits: a non-release type keeps the port from shipping half done. |
| Go reference values | Taken from Go runs, never from reasoning. Generators run as temporary package-local tests (`zz_portgen_test.go` behind `//go:build portgen`), deleted before `git add`; only their output is committed, and the commit body records each generator's source. See [Go fixtures](#go-fixtures). | A program outside the module cannot import `internal/...`. |
| Go meta-tests | `test/toolchain`, `test/dockerfiles` and `test/sdkboundary` stay mandatory in `make verify-go` until M7. A phase that edits a file they read adapts the affected Go meta-test in the same commit; a Go check is never weakened, only moved to the new content or narrowed to the Go side when the Rust `meta` crate holds an equivalent check. Two checks exist in both languages from M2 phase 3: Go's `TestNoVacuousFlags` and the npm install-script tests (`test/toolchain/{vacuous_flags,install_scripts}_test.go`) and the Rust `meta/tests/{vacuous_flags,install_scripts}.rs`, with the same closed allowlist. The Go ones stay mandatory until M7, the Rust ones take over then, and until then an allowlist change is made in both. | The tooling stays checked while both languages exist; the duplication is temporary, so the Rust checks are proven before the Go ones are deleted. |
| Spec markers | Every spec note for post-cutover behaviour is a blockquote starting with exactly `> **Rust implementation (from the cutover):**`, placed directly after the Go text it qualifies; a section that exists only for Rust carries the marker as its first line. The Go text stays unchanged until the cutover. M7 phase 1 resolves the markers by `grep -rn 'Rust implementation (from the cutover)' docs/`; this row of `docs/rust-port.md` names the convention and is not a marker, so the resolution skips this file. | The spec describes what ships today and what ships after the cutover, without either hiding the other. |
| Licence and provenance | Every Rust source carries Runhold's GPL-3.0-or-later header. A file adapted from a sibling adds `Adapted from <repo>/<path> at <commit>, originally <licence>, Copyright (c) <year> Roberto Leinardi.` below it, with the source's own licence (BitGauge GPL-3.0-or-later, SDA Apache-2.0, SSE and awtrix-controller MIT) and its year, and gets a [reuse ledger](#reuse-ledger) row. Only code the maintainer wrote is adapted: SDA's NVIDIA-derived files (`src/cgroup/{api,ebpf,v1,v2}.rs`) are not sources. rust-common is a dependency, never copied, so it needs no line. | The copyright holder may relicense their own code under GPL-3.0; the line keeps the origin and the original licence visible. `engineering/rust-port-conventions.md` says "originally MIT-licensed" for every source, which is wrong for BitGauge and SDA (finding 8). |

## Workspace layout

A virtual root manifest with six members. **This departs from BitGauge**, whose workspace has its
one product package at the root (`members = [".", "meta", "testenv"]`): Runhold has two binaries
with disjoint dependency graphs (the agent must not link SQLite or the HTTP server, the controller
must not link the Docker SDK), and the crate graph is what enforces that. The multi-crate variant is
recorded in `engineering/rust-port-conventions.md` in M7 phase 2, and in SDA's record template as a
follow-up.

| Crate | Contents | Must not link (checked) |
| --- | --- | --- |
| `crates/runhold-protocol` | The wire envelope `{type,id,ts,payload}`, every message and payload, `PROTOCOL_VERSION`, and the shared vocabulary: compose determinations and audit classes, prune and stats DTOs, accounting enums. Also `labels` (stack, compose and protect-override; replaces `labels`, `stacklabels` and `composelabels`), `image::reference` and `platform`, `redact` and workload ids. Depends on serde, serde_json, jiff, uuid, regex and thiserror. No tokio. | tokio, bollard, sqlx |
| `crates/runhold-docker` | **The SDK boundary**, on `docker-client`: the read side, a closed list of mutations, exec, logs, stats and events. No bollard type appears in its public API. | sqlx, axum |
| `crates/runhold-agent` (lib + bin `agent`) | `config`, `state`, `enroll`, `link` (WS client), `collector`, `executor`, `logstream`, `terminal`, `health`, `compose::{probe,scan,auth,cli,report,refresh}` | sqlx, libsqlite3-sys, axum, reqwest, lettre |
| `crates/runhold-controller` (lib + bin `controller`) | Everything else (tree below) | bollard, docker-client, runhold-docker |
| `meta` | repo-meta checks | — |
| `testenv` | testenv-core harness, the DinD Swarm and the black-box integration suite | — |

The Go controller links `dockerclient` and `composecli` only for **types**. Those types move to
`runhold-protocol`, so the controller never links bollard.

The controller module tree. These consolidations replace the Go cycle-breaker packages:

- `config`
- `db`: pool, `migrations/`, `repo::<table>`, the action-lifecycle transaction
- `auth::{identity,admission,rbac,local_admin,api_token,agent_token,reverse_proxy}`
- `http`
  - `router`: the route table, the single source for both axum and the spec-parity test
  - `csrf`, `client_ip`, `rate_limit`, `spa`
  - `api::<area>`
  - `api::common`: replaces `apierr`, `resourceremove`, `removedispatch` and `inspectdispatch`
- `projections`: `serviceview`, `releaseview`, `consumerview`, `imageview` and workloads `derive`
- `hub`: was `transport/hub`; includes intake and streams
- `wsticket`, `eventbus`
- `dispatcher`: absorbs `opctx`, `sessionsource` and `retryafter`
- `audit` (+`sinks::{syslog,webhook}`)
- `terminal`
- `inventory`: `inventorystore`, `consumers`, `containerstate`, `taskfailure`, `rollout`,
  `workloadid` and `runtimestats`
- `image`: `imagecheck`, `checkmodel`, `imagestate`, `semvertag`, `registry`, `hostnorm` and
  release detection, all in one tree
- `maintenance` (+`scheduler`), `compose_plan` (`composeplan` + `composecap`), `notify`,
  `problems`, `metrics`, `buildinfo`

Go files above about 600 lines are split by responsibility, not carried over whole: `derive.go`,
`collector.go`, `release.go`, `client.go`, `validate.go` and `dispatcher.go`.

## Crates

Each crate is added in the commit that first needs it, with its version pinned in `Cargo.toml` and
`Cargo.lock` and checked by `cargo deny`. rust-common is pinned by its release tag (`v1.3.0` from
M2, `v1.3.1` from M3 with findings 33 and 37, `v1.4.0` from M3 phase 2 with findings 50 and 55)
with `version` its `<major>.<minor>`.

| Concern | Go | Rust |
| --- | --- | --- |
| HTTP server | chi | axum 0.8 (`default-features = false`) on `service_kit::http::serve`, with BitGauge's `ServerConfig` and `.with_upgrades()` |
| WebSocket server | coder/websocket | tokio-tungstenite (`handshake`) on the hyper upgrade, with explicit frame and message caps (`wire.MaxMessageBytes`) |
| WebSocket client (agent) | coder/websocket | tokio-tungstenite with `Connector::Rustls`. rustls uses **ring** (aws-lc needs cmake under zigbuild). Roots come from `rustls-native-certs` plus the `ca_file` PEM. `skip_verify` is one `#[expect]`ed function, ignored when `ca_file` is set, as today. |
| Enrollment HTTP (agent) | net/http | hyper 1 client + hyper-util + tokio-rustls, on the same `ClientConfig`; no reqwest in the agent |
| HTTP client (controller) | net/http | reqwest (`rustls-tls` on ring, no default features), for webhook, gotify, apprise and the audit webhook |
| SQLite, queries, migrations | modernc + sqlc + goose | sqlx sqlite (`runtime-tokio`, `macros`, `migrate`). `query!`/`query_as!` everywhere; `QueryBuilder` only for the audit filter. The `.sqlx/` offline cache is committed, never hand-edited, and regenerated by a hook. `SQLX_OFFLINE=true` in `.cargo/config.toml`. |
| Registry | go-containerregistry | **oci-client** (rustls): manifest and index GET, digest, `list_tags` paging, Basic/Bearer auth from per-host `file`/`env` credentials (no `config.json`, as today). Runhold keeps its per-host 429 backoff, its throttle and its error classes in a wrapper. **Fixed fallback:** if oci-client cannot surface the HTTP status or `Retry-After`, or cannot cap the body size, write `image::registry::client` on reqwest (manifest GET with the Accept list, the `WWW-Authenticate` challenge, `Link` paging, a streaming cap). |
| SMTP | net/smtp STARTTLS | lettre (`tokio1-rustls`, ring), `Tls::Required`, TLS 1.2 minimum |
| Cron | robfig/cron | **croner**, mapped at the boundary from jiff to chrono, with chrono-tz for the maintenance timezone. Standard 5 fields and `@` aliases; `@every` and the `CRON_TZ=` and `TZ=` prefixes (both accepted by robfig's `ParseStandard`) refused with a config problem, since the timezone is a config key. The gate is a robfig next-fire table across DST transitions, generated from Go. **Fixed fallback:** if croner disagrees with any row, wrap it with that row's rule and record the finding. The refused forms (`@every`, `CRON_TZ=`, `TZ=`) are expected refusals in the table, never rows to wrap. |
| Timezones | Go tzdata | jiff `tzdb-bundle-always`; chrono-tz only behind cron |
| Password file (local_admin) | bcrypt | `bcrypt` crate: same `$2a`/`$2b` file, cost check kept, HMAC-SHA256 verified-client cache (`hmac`, `sha2`, `subtle`) |
| Agent tokens | bcrypt (cost 12) of a UUID | 256 random bits (`getrandom`), stored as SHA-256 hex, compared with `subtle` |
| Metrics | client_golang | prometheus-client 0.25 + service-kit `process-metrics`, OpenMetrics |
| Logging | slog wrapper | `tracing-setup`. The redacting writer and the agent's log ring become tracing layers. |
| Config | koanf | rust-common **config-layer** (from M1) + serde, `RUNHOLD_` prefix, `__` separator, case-preserving map paths (`ROLE_MAP__Alice`), `*_file` secrets |
| CLI | flag | clap 4 derive behind BitGauge's single-dash pre-scan |
| SPA | embed.FS | include_dir + `build.rs`, as BitGauge |
| OpenAPI tests | kin-openapi | the spec stays hand-written (OpenAPI 3.1). The route table is compared with the spec's paths and methods. `jsonschema` (2020-12) validates responses in-process and in the black-box suite. |
| Child processes | os/exec + setpgid | `tokio::process::Command::process_group(0)` + `nix` `killpg`, in `compose::cli` only |
| statfs, signals | x/sys | `nix` |
| Clock | `time.Now` | rust-common `clock` (`Clock` injected; `TokioClock` in tests) |
| Errors | errors | thiserror, one enum per module |
| pprof | build tag | **dropped**, as SDA did; spec updated |

The other fixed fallbacks:

| Risk | Fallback | Where |
| --- | --- | --- |
| bollard's typed spec drops fields | raw-JSON inspect/update (docker-client `raw-spec`) | M1 phase 4 |
| No service logs or exec stdin in bollard | raw request on docker-client's hyper path | M1 phases 2–3 |
| cargo-deny cannot scope one package in a virtual workspace | `meta/tests/crate_graph.rs` walks `cargo metadata` normal and build edges per product crate | not taken: M2 phase 1's scoping proof held, so each product crate has its own `deny-shipped-<crate>.toml` |
| libsqlite3-sys fails under zigbuild musl | build that C part in the musl build stage, recorded | M5 phase 6 (first musl controller build), M6 phase 2 |
| A Go integration test asserts internals | a crate test plus a [test map](#test-map) row with the reason | M6 phase 1 |
| Mixed-run JSON drift | Go's encoding is kept until the M7 phase 1 cutover | M3 phase 1 |
| A tooling edit breaks a Go meta-test | adapt that Go meta-test in the same commit, never weaken it | every phase |

## Lint boundary

| Go rule | Rust |
| --- | --- |
| depguard Docker SDK boundary | **Crate graph.** Only `runhold-docker` and `testenv` depend on `docker-client`/bollard. The collector loses its direct read-only exemption and goes through `runhold-docker`. Proved per product crate by `deny-shipped-{protocol,docker,agent,controller}.toml` (`exclude-dev`), each run as `cargo deny --manifest-path crates/runhold-<crate>/Cargo.toml --config deny-shipped-<crate>.toml check bans`: cargo-deny implies `--workspace` only for a virtual manifest, so a member's manifest roots the graph at that crate. Each file's `deny` list is that crate's "must not link" cell plus the test crates. M2 phase 1's scoping proof (cargo-deny 0.20.2, path crates named like the banned ones, offline) took this branch: a banned crate as a normal dependency of `runhold-agent` failed the agent check, as a dev-dependency it passed, on `runhold-controller` it left the agent check green, and through `runhold-protocol` it failed the agent check. The `meta/tests/crate_graph.rs` fallback was not needed. |
| IaC mutation review | In `runhold-docker`, `disallowed-methods` covers every bollard 0.21.1 call that changes Docker state: `create_*`, `update_*` (`update_service`, `update_swarm` and `update_node` among them), `delete_*`, `remove_*`, `prune_*`, `kill_container`, the start, stop, restart, pause, rename and resize calls, `init_swarm`, `join_swarm`, `leave_swarm`, the image, plugin, network-connection and upload calls (finding 40); the reads, the streams and the exports stay allowed. No mutation goes through bollard (M3 phase 3): each is sent as moby sends it, through docker-client's `raw_request` (called from `client.rs` alone), and service restart and digest re-pin use a **raw JSON** inspect→update round trip (docker-client `raw-spec`), so no typed `ServiceSpec` can drop an unknown field. `disallowed-methods` also bans docker-client's `raw_request::{post, delete}`, `raw_spec::update_service_raw` and `exec::create`, and the client's own `post`, `delete` and `update_service_raw` (finding 65): `client.rs` carries one expect per raw call, and each operation that sends a change carries one `#[expect(clippy::disallowed_methods, reason = "IaC-reviewed: …")]`. `meta/tests/docker_boundary.rs` also keeps the change methods to `ops.rs` and `prune.rs`, in method and path form, each rule with a negative control. |
| logging rules | `disallowed-macros`: `print*`, `eprint*`, `dbg`; tracing only |
| (new) wall clock | `SystemTime::now`, `std::time::Instant::now`, `jiff::Timestamp::now` and `jiff::Zoned::now` are banned in product crates. `tokio::time::Instant::now` stays allowed, as in BitGauge. The `SystemClock` is constructed only in each `main` wiring, as awtrix does. |
| (new) filesystem writes | Banned in both product crates. The agent's single exemption is `state.rs`. SQLite files are created by sqlx. Reads (`*_file`, CA PEM, compose files) are allowed. |
| (new) processes | `std`/`tokio` `process::Command` are banned except in agent `compose::cli` |
| workspace lints | BitGauge's set: `unsafe_code = "forbid"`, pedantic, no `unwrap`/`expect`, `allow_attributes(_without_reason)`, `wildcard_enum_match_arm`, `min_ident_chars`, `disallowed_*` |

`meta/tests/lint_inheritance.rs` checks that each product crate's `clippy.toml` holds its required
bans and that the test crates hold none, each with a scratch-crate negative control.

## Intended differences from Go

The numbers are stable: code and tests cite them. A difference not in this table is a defect (see
the introduction).

| # | Difference | Owning spec page |
| --- | --- | --- |
| 1 | Logs: tracing-setup's text and flat JSON, UTC. Messages, fields and levels are kept; the `plain` format, Go's default, is dropped, `text` becomes the default, and `log.format: plain` is a config problem. | [`features/configuration.md`](features/configuration.md#133-environment-variables) §13.3 |
| 2 | CLI: `--` long flags only (single-dash long forms refused, exit 2), help on stdout | [`features/configuration.md`](features/configuration.md#133-environment-variables) §13.3 |
| 3 | Durations: config-layer's (jiff friendly) syntax, which also decides the forms beyond the day unit (finding 32: a leading day part reads as in Go; after it, repeated or out-of-order units, a fraction before the last unit and more than nine fraction digits are refused, and spaces, commas, a decimal comma, unit words and `ago` are accepted) | [`features/configuration.md`](features/configuration.md#131-config-file-first) §13.1 |
| 4 | Cron: 5 fields and `@` aliases; `@every`, `CRON_TZ=` and `TZ=` refused | [`features/technical-stack/backend.md`](features/technical-stack/backend.md#scheduler); pointers in [`features/configuration.md`](features/configuration.md#131-config-file-first) and [`features/maintenance.md`](features/maintenance.md#102-scheduler-requirements) |
| 5 | Config errors: every problem, with its config path and its source (the file and line:col of a YAML span, the variable of an environment problem, the key and file path of a `*_file` problem, never its content, the required path of a missing setting; no line:col is invented where no span exists), in Rust wording; Runhold's own rule texts kept | [`features/configuration.md`](features/configuration.md#keys-that-are-planned-not-read) §13.1 |
| 6 | `/metrics`: OpenMetrics; `process_*` from service-kit, no `go_*` and no `promhttp_metric_handler_*`; family names, types, labels and buckets kept | [`features/observability/metrics.md`](features/observability/metrics.md#78-prometheus-metrics) §7.8; [`features/technical-stack/backend.md`](features/technical-stack/backend.md#metrics) |
| 7 | Malformed HTTP: hyper's 400 and 431 answers (a URI too long also gets 431, since the 16 KiB head limit stops it before hyper's 414); header limits as in BitGauge (100 headers, a 16 KiB request head); Go's 5 s header-read timeout kept; a 30 s write-stall limit in place of Go's 30 s whole-response write deadline (finding 17) | [`features/security.md`](features/security.md#55-network-exposure) §5.5 |
| 8 | pprof removed (`RUNHOLD_PPROF_ADDR` refused as an unknown key, difference 13) | [`features/configuration.md`](features/configuration.md#133-environment-variables) §13.3 |
| 9 | Wire protocol: v5-compatible until the cutover, then reset to 1 with no back-compat paths | [`features/wire-protocol.md`](features/wire-protocol.md#versioning) |
| 10 | Agent tokens: SHA-256 at rest; existing agents re-enroll | [`features/wire-protocol.md`](features/wire-protocol.md#enrollment), [`features/data-model.md`](features/data-model.md#agents); summary in [`features/security.md`](features/security.md#54-agent-authentication) §5.4 |
| 11 | DB: one sqlx baseline; old databases are refused (start on a fresh volume); no custom SQL function, so audit search matches the stored text, which is already redacted at write (`internal/db/queries.go:175`) | [`features/data-model.md`](features/data-model.md) (head, `audit_events`, migration list) |
| 12 | Images: musl static binaries, byte-identical between `dist/` and the image | [`features/technical-stack/build-packaging.md`](features/technical-stack/build-packaging.md#production-build) |
| 13 | Unknown config keys: every unknown YAML key and every unknown `RUNHOLD_*` variable is a config problem and startup fails closed; Go dropped them silently. Deployments carrying stale keys must remove them at the cutover. Not config, and allowed: a `RUNHOLD_*` variable that a `*_env` key of the loaded config names, and a fixed list of known non-config variables (`RUNHOLD_DEBUG_ENDPOINTS`). | [`features/configuration.md`](features/configuration.md#keys-that-are-planned-not-read), §13.5.1 |
| 14 | YAML typing: scalars are typed as written. Kept from Go's loader: a scalar lifted into a one-element list, an integer read as its decimal text, a bare `0` and the day unit `d` in a duration, Go's `strconv.ParseBool` spellings for an environment boolean, and yaml.v3's booleans (`true`, `True`, `TRUE` and their false forms) in YAML. Refused, where Go's koanf and mapstructure (`WeaklyTypedInput`) converted them: a quoted number or boolean, an integer duration (Go: nanoseconds), a boolean or a fraction where text is expected (Go wrote `true` as `"1"`), number for boolean and boolean for number, an empty string for either, and a fraction for an integer (Go truncated). Also refused (findings 33, 34 and 38): an environment integer in another base, with a leading zero or with `_` (`0x10`, `010`, `00`, `1_000`; Go read base 0), a whole float where text is expected (`8.0`), an integer beyond the 64-bit range where text is expected (Go: the digits of a rounded float), a non-UTF-8 secret file, a non-text mapping key, an alias key that repeats a key, and a file holding a second YAML document (Go read the first and ignored the rest, finding 67). Read differently: `1__0` and `1_0.5` are text (Go: numbers), `!!bool` on another case of `true` or `false` is text (Go refused it), and a custom-tagged scalar keeps its typed value (Go: text). | [`features/configuration.md`](features/configuration.md#131-config-file-first) §13.1 |
| 15 | Docker client: `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` are not read for a `tcp://` `DOCKER_HOST`; every request dials the engine directly (finding 6) | [`features/edge-cases.md`](features/edge-cases.md#1516-engine-api-floor) §15.16 |
| 16 | Docker client: a `DOCKER_HOST` with a path (`tcp://host:2375/prefix`) is refused at start, naming the variable (finding 52) | [`features/edge-cases.md`](features/edge-cases.md#1516-engine-api-floor) §15.16 |
| 17 | Enrollment: a `3xx` answer is not followed; it ends the agent as a refusal (`the controller refused this enrollment (HTTP 3xx)`), where Go's `http.Client` followed up to ten redirects (finding 69) | [`features/wire-protocol.md`](features/wire-protocol.md#enrollment) |

## Reuse policy

Binding for every milestone, and for later changes to a reused component:

- Before designing a component, read the existing Rust code and tests listed in the ledger. Copy
  and adapt them; do not rewrite them independently. Keep their structure, naming, error handling
  and dependency choices wherever Runhold's contract allows.
- Every reused component gets a ledger row: source path and commit, the tests that came along,
  the mode (planned, unchanged, adapted or new) and each adaptation with its reason. The commit
  that lands it refines the row from *planned*. The source's tests come in the same commit;
  Runhold's own tests are added on top.
- No feature has two implementations unless this file records the technical reason. Each
  milestone checks the Rust crates for duplicate implementations; the `adversarial-review` skill's
  cross-file duplication pass covers only the Go and web paths until M7 phase 2 extends it to the
  Rust crates.
- Shared code lives in [leinardi/rust-common](https://github.com/leinardi/rust-common) and
  make-common. A behaviour difference between projects is a parameter of the shared crate, never a
  fork here, and a fix to shared code lands upstream first and arrives by moving the pin.
- Runhold's Go code stays the behavioural authority. A reference implementation never overrides
  Runhold's contract, its security boundaries, its audit policy or the IaC-safety invariant.
- Things BitGauge tried and then dropped are not recreated: go-compat formatting, an own accept
  loop, the `production_graph` and `lint_exemptions` meta-tests, docs-facts and harness-of-scripts
  tests, and a transition stub.

## Reuse ledger

Sources are pinned at the revision read when the record was written: BitGauge `9be3b0d20765`
(`main`), SDA `9b3e2a885c13` (`master`), SSE `2b6846a0f521` (`master`), awtrix-controller
`5893948e551f` (`main`), rust-common by tag (`v1.5.0` from M3 phase 3, after M3 phase 2's
`v1.4.0`, `v1.3.1` and M2's `v1.3.0`, which carries M1a's `v1.2.0` additions) and make-common by
tag (`v1.14.0`). The SDA and awtrix pins are the merges of the revisions read, with identical
trees. A later upstream revision is taken only by updating its row.

| Component | Source at commit | Tests | Mode | Adaptation |
| --- | --- | --- | --- | --- |
| Workspace lints, `rustfmt.toml`, `rust-toolchain.toml` | BitGauge `Cargo.toml`, `rustfmt.toml`, `rust-toolchain.toml` at `9be3b0d20765` | — | adapted (M2 phase 1) | Virtual workspace with six explicit members; the lints and profiles in the root `Cargo.toml`, `[lints] workspace = true` in every member; rust-common `v1.3.1` in `[workspace.dependencies]` |
| Per-crate `clippy.toml`, `deny.toml`, `deny-shipped.toml` | BitGauge `clippy.toml`, `meta/clippy.toml`, `testenv/clippy.toml`, `deny.toml`, `deny-shipped.toml` at `9be3b0d20765` | — | adapted (M2 phase 1) | No root `clippy.toml`: one per product crate with BitGauge's file-write and wall-clock bans plus the process bans (and bollard's mutations in `runhold-docker`), the test half in `meta` and `testenv`. `deny.toml` bans the other HTTP clients, databases, RPC frameworks and C TLS stacks. `deny-shipped-{protocol,docker,agent,controller}.toml`, one per product crate, run with `--manifest-path` (branch A of the lint boundary) |
| Make, hooks, rustfmt-on-edit | make-common `rust.mk` (`v1`; `.mk/.mk-common-version` records a commit that predates `rust.mk`, so M2 phase 2 first moves that pin with `make mk-common-update`); BitGauge `.pre-commit-config.yaml`, `scripts/hooks/`, `.claude/settings.json` (the allowlist) at `9be3b0d20765` | — | adapted (M2 phase 2) | `.mk/.mk-common-version` moved to `v1` (`dfe62dd9425b`, make-common `v1.14.1`), refreshing `password.mk` and `web.mk`; `rust.mk` in `MK_COMMON_FILES`; `make verify` runs `verify-go verify-rust verify-web`, `make rust-meta-tests` the meta crate, `make audit-deps` also `rust-deny`. BitGauge's cargo hooks, workspace-wide, plus four `cargo-deny-shipped-<crate>` hooks, `rust-meta-tests` (`always_run`) and `sqlx-prepare-check`, through `scripts/sqlx-prepare.sh` (`make sqlx-prepare`; with no migrations yet it requires `.sqlx/` absent or empty, and `.cargo/config.toml` sets `SQLX_OFFLINE = "true"`); the CI pre-commit job skips them until M6 phase 4. `scripts/hooks/rustfmt-on-edit.sh` from BitGauge, run by a second `PostToolUse` command beside the gofmt one, and BitGauge's cargo and Rust allowlist entries in `.claude/settings.json` (finding 41) |
| `meta` crate | BitGauge `meta/src/{lib,cargo}.rs` and `meta/tests/{toolchain,lint_inheritance,vacuous_flags,install_scripts}.rs` at `9be3b0d20765`; SSE `meta/tests/{docker_boundary,rust_common_pins}.rs` at `2b6846a0f521` (the Rust form of depguard's Docker SDK boundary and Go `test/sdkboundary`; SSE and SDA call `repo_meta::git_pins::root_git_pins` directly, with no wrapper); rust-common `repo-meta` `v1.3.1`; BitGauge `meta/tests/dockerfiles.rs` still planned for M6 phase 2 | their negative controls | adapted (M2 phase 3) | `toolchain.rs` pins only the Rust release and the musl targets (the Go side keeps the Node, Dockerfile and ShellCheck pins); `lint_inheritance.rs` checks six members and one `clippy.toml` per crate, with the bollard mutations in `runhold-docker`'s; `deny_shipped.rs` (new) checks each product crate's deny file against its layout-table cell and its hook, and runs cargo-deny offline on path crates; `docker_boundary.rs` keeps SSE's manifest walk and escape fixtures for two allowed members, the client-call rules waiting for M3 phase 2; `vacuous_flags.rs` carries Go's closed allowlist |
| Black-box harness | SSE `testenv/src/{config,cluster,dind}.rs` and `testenv/tests/integration/{launcher,testing,wait,swarm,harness,main,http}.rs` at `2b6846a0f521` (`http.rs`: `error_chain` only) (the DinD Swarm, itself cut down from Runhold's Go harness; the exporter launcher; the runner); BitGauge `testenv/src/identity.rs` at `9be3b0d20765`; rust-common `testenv-core` `v1.3.1` (the keep-aware sweep came in `v1.3.1`) | the launcher, identity, cluster and fake-agent unit controls (`make rust-test-testenv`); `TestCluster_SwarmSmoke` and `TestHarness_SweepKeepsRetained` | adapted (M2 phase 5) | The DinD Swarm is checked against Go `internal/testenv/dind.go` (finding 9): Go's labels, names, image and variables, plus `runhold.it.pidns`, which Go does not write (a Go leak is then kept by the Rust sweep, never removed on a guess), volumes removed with the containers, readable node hostnames, and the network created before the image pull. No workload image and no overlay network, as in Go. Not taken from SSE: `images.rs`, `metrics_text.rs`, the metrics readiness and its hyper client, the node pause. The launcher keeps SSE's spawn, transcript, three attempts and SIGTERM-then-kill, with a cleared environment (finding 11), `RUNHOLD_TEST_KEEP_ON_FAILURE` refused unless `true` or `false` (Go reads anything but `true` as false), `RUNHOLD_TEST_IMPL_{CONTROLLER,AGENT}` (`go` or `rust`, no default), YAML configs in a temporary directory, and readiness on `/readyz` and on the agent listed online. Identity is BitGauge's shape on a binary, not an image: Go's exact `-help` stderr from `testenv/testdata/identity/`, the Rust refusal fixed until M3 phase 4 and M4 phase 1 bind it |
| Config loader | BitGauge `src/config/{raw,load,decode,types,text,mod}.rs` at `9be3b0d20765` (`report.rs` not extracted: the crate does not log), extracted to rust-common `config-layer` `v1.2.0`, and the leading-zero refusal of finding 33 from the next patch release | — (the loader tests stay in rust-common) | adapted (M3 phase 4, agent); planned (M4 phase 1, controller) | Taken from rust-common, not copied: `yaml::read_file`, `EnvOverlay` (case-preserving map paths, `ListSplit` for the two split keys), `merge`, `Typing` (`QuotedScalars`, `BoolSpelling::GoParseBool`, `IntegerSyntax::Decimal` (finding 33), `IntegerText`, `ScalarLists`, a `DurationSyntax` with `BareZero` and `DayUnit`), `read_secret_file` for `*_file`, `Problems` with their `Source` |
| CLI pre-scan | BitGauge `src/cli.rs` at `9be3b0d20765` | the CLI tests | adapted (M3 phase 4, agent); planned (M4 phase 1, controller) | Two binaries, `--config` only; the agent's in `crates/runhold-agent/src/cli.rs`, its refusal bound to `testenv` (decision 5) |
| HTTP server wiring | BitGauge `src/server/` at `9be3b0d20765` on rust-common `service-kit` `http` | the server tests | planned (M4 phase 4) | Runhold's route table, CSRF, body limits |
| WebSocket server | BitGauge `src/handlers/ws.rs` at `9be3b0d20765` | the WS tests | planned (M4 phase 5) | The agent hub and `/api/stream/events`; `wire.MaxMessageBytes` caps |
| Logging wiring | BitGauge `src/logger.rs` at `9be3b0d20765`; SDA `src/logging.rs` at `9b3e2a885c13`; rust-common `tracing-setup` `v1.3.1` | their capture tests | adapted (M3 phase 4, agent); planned (M4 phase 1, controller) | The redacting layer and the agent's log ring (difference 1): the agent's `crates/runhold-agent/src/logger.rs` from BitGauge's (one redacting `MakeWriter` feeding stdout and the ring) and `logger/ring.rs` from Go's `ring.go`; SDA's not needed |
| Startup and shutdown skeleton | BitGauge `src/command.rs` at `9be3b0d20765`; SDA `src/run.rs` at `9b3e2a885c13`; SSE `src/run.rs` at `2b6846a0f521`; rust-common `service-kit` `v1.3.1` | their startup tests | adapted (M3 phase 4, agent); planned (M4 phase 1, controller) | Go's order from `cmd/controller/main.go` kept: terminal sessions first, on their own budget. The agent's `crates/runhold-agent/src/agent.rs` is written from `cmd/agent/main.go`, in its order, with no sibling code taken; exit 2 for a command line or a configuration that cannot run, 1 with `agent: <error>` otherwise; M3 phase 5 adds the terminal drain after the link, `stop_all` then `wait` on Go's 6 s budget (decision 4) |
| Docker read side and event listener | SSE `src/docker/{api,convert,query,error,types}.rs`, `src/collector/reconciler/listener.rs`, `src/test_support/fake_docker.rs` at `2b6846a0f521`; SDA `src/docker/`, `src/daemon/events.rs` at `9b3e2a885c13`; SDA `src/docker/context.rs` at `9b3e2a885c13` (the call context); rust-common `docker-client` `v1.5.0` (`exec`, `logs`, `stats` and `raw-spec` came in `v1.2.0`, the escaped IDs of finding 37 in `v1.3.1`, the raw reads, moby's ping and its unix `Host` in `v1.4.0`, the raw changes, `raw_request::{post, delete}`, in `v1.5.0`) | rust-common's FakeEngine tests, SSE's and SDA's `DockerApi` fakes | adapted (M3 phase 2: the read side and the subscription; M3 phase 3: the mutations, exec, logs, stats and prune; M3 phase 4: the event listener, written from Go's `internal/agent/collector`, the sibling listeners not taken) | `runhold-docker` with no bollard type in its API; the collector's reconnecting event stream; exec and logs always with an explicit `Framing` (finding 24), service restart and re-pin through `raw-spec`, every other change sent as moby sends it through `raw_request` |
| Client IP and rate limit | BitGauge `src/clientip.rs` + `src/clientip/tests.rs`, `src/ratelimit.rs` + `src/ratelimit/tests.rs` at `9be3b0d20765` | their tests | planned (M4 phase 3) | Runhold's trusted proxies and the bounded failed-auth limiter |
| Maintenance scheduler and timezone | awtrix-controller `src/scheduler/mod.rs`, `src/config/timezone.rs` at `5893948e551f` | their paused-clock tests | planned (M5 phase 4) | croner behind the scheduler; the maintenance timezone key |
| Metrics | SDA `src/metrics/{mod,recorder,testing}.rs` at `9b3e2a885c13`; SSE `src/metrics.rs`, `src/test_support/openmetrics.rs`, `testenv/src/metrics_text.rs` at `2b6846a0f521`; BitGauge `src/metrics.rs` at `9be3b0d20765`; rust-common `service-kit` `process-metrics` `v1.3.1` | their OpenMetrics tests | planned (M5 phase 6) | Runhold's 13 families with names, types, labels and buckets kept (difference 6) |
| SPA embedding | BitGauge `src/web.rs`, `build.rs`, `web/dist/.gitkeep` at `9be3b0d20765` | the SPA tests | planned (M5 phase 6) | — |
| Wall-clock injection | awtrix-controller `src/clock/` and its `src/run/` wiring at `5893948e551f`; rust-common `clock` `v1.3.1` | — | adapted (M3 phase 4, agent); planned (M4 phase 1, controller) | `SystemClock` built only in each binary's `main` wiring (the agent's `agent::main`) |
| Release make files | BitGauge `.mk/rust-release.mk`, `.mk/image.mk` at `9be3b0d20765`; SDA's at `9b3e2a885c13`; extracted to make-common `rust-release.mk` and `image.mk` `v1.14.0` (fetched through `v1`; `v1.14.1` adds the empty-`DOCKER_TARGETS` refusal) | — (make-common's `test-mk.sh` and defaults golden stay there) | planned (M6 phase 2) | `RUST_RELEASE_BINS = controller agent` (one zigbuild run per platform, `<bin>-<os>-<arch>` assets, one `checksums.txt` over every binary); three images through `DOCKER_TARGETS`, with `IMAGE_BIN_agent-compose = agent`; the full image tier only on the host's platform; the pins are `?=` (finding 31) |
| Dockerfiles and image tests | BitGauge `deployments/docker/Dockerfile`, `scripts/image-test.sh` at `9be3b0d20765` | the three tiers | planned (M6 phases 2–3) | Three images; the controller's `web` stage; agent-compose's pinned docker CLI and compose plugin |
| Workflows | BitGauge `.github/workflows/{ci,release}.yaml` at `9be3b0d20765`; SSE `.github/workflows/integration.yaml` at `2b6846a0f521` (BitGauge has none) | actionlint, the meta-tests | planned (M6 phase 4) | Disabled; Go jobs kept beside the Rust ones until M7 phase 1 |
| Release doc | SSE `docs/release.md` at `2b6846a0f521` | — | planned (M6 phase 5) | Runhold's workflow names |
| This record | SDA `docs/rust-port.md` at `9b3e2a885c13` | — | adapted (M0 phase 1) | Numbered differences in this file rather than a README section; action coverage, cleanup ledger, API and test maps added |

## Go fixtures

Go reference values come from Go runs, never from reasoning. A program outside the module cannot
import `internal/...`, so each generator is a **temporary package-local test**: a
`zz_portgen_test.go` behind `//go:build portgen`, in the package whose types it needs, run with
`go test -tags portgen -run TestPortGen ./internal/...` and writing into `testenv/fixtures/`. The
build tag keeps it out of `go test ./...`, golangci-lint and the hooks. It is deleted before
`git add`; only its output is committed, and the commit body records its source as a fenced block
so the fixture can be regenerated. A generator that needs no internal package can be a scratchpad
program instead.

| Fixture | Files | Source | What it pins | Landed |
| --- | --- | --- | --- | --- |
| Wire corpus | `testenv/fixtures/wire/`: `index.json`, `message/<type>.json` (18), `action.request/<action>.json` (27), `action.result/<status>.json` (3) | portgen in `internal/transport/wire` | One envelope per message type, action type and action status, every payload field filled, with a fixed id and ts; the index lists the constants, collected with `go/parser`, so a constant without a sample fails the generator | M2 phase 4 |
| Wire encoding shapes | `testenv/fixtures/wire-encoding.json` | portgen in `internal/transport/wire` (`TestPortGenWireEncoding`) | How `json.Marshal` writes the shapes the corpus does not reach: each payload type zero and with its slices, maps and pointers set but empty, record lists, nested optional objects, escaped text and map keys, bytes, exit codes, times, a compacted raw payload, no payload and a null one, and the texts of the two times `MarshalJSON` refuses (65 cases) | M3 phase 1 |
| Image reference table | `testenv/fixtures/image/references.json` | portgen in `internal/image` (`TestPortGenImage`) | `image.Parse` on 80 inputs (its error text or every field), with `BaseRef`, `BaseRefOf`, `IsSemverPinned`, `IsImageID`, `DigestOf`, the familiar string and `ParseNormalizedNamed`'s error text, SHA-256, SHA-384 and SHA-512 linked | M3 phase 1 |
| Registry host table | `testenv/fixtures/registry/hosts.json` | portgen in `internal/registry/hostnorm` (`TestPortGenHostnorm`) | `hostnorm.Normalize` on 78 inputs: its output or its error text, across schemes, case, Docker Hub aliases, ports, IPv6 brackets, escapes and every byte `net/url` treats specially in a host | M3 phase 1 |
| Cron next-fire table | `testenv/fixtures/cron/next_fire.json` | portgen over robfig/cron v3.0.1 `ParseStandard` (`internal/scheduler`) | Go's parse error or next five fires for 35 inputs from two starts across DST in Berlin, New York, Lord Howe and UTC: five-field forms, the `@` aliases with `@midnight`, `?`, month and weekday names, weekday `7` (refused by Go), a seconds field, `L`, `W` and `#`, and `@every`, `CRON_TZ=` and `TZ=` (accepted by Go, `expect` `refuse` with `difference: 4`, finding 10). The `expect` field is written by hand from difference 4; the Go version and the tzdata source are recorded | M2 phase 4 |
| Redact table | `testenv/fixtures/redact/credentials.json` | portgen in `internal/redact` | `redact.Credentials` over the inputs of `TestURLUserinfo`, `TestQueryTicket` and `TestCredentials_AppliesEveryScrubber`, and edge cases (several userinfo URLs on one line, quotes, `ticket=` at the end and before `#`) | M2 phase 4 |
| Config conversion table | `testenv/fixtures/config/conversions.json` | portgen in `internal/config`, through `Load` and `LoadAgent` | What Go's loader makes of each YAML and environment form difference 14 names, the durations of findings 19, 23 and 32, the integers of finding 33, the forms of finding 34 and the booleans of finding 38: the value read back, or Go's error text. Finding 34's non-UTF-8 secret file has no row, since neither loader reads a secret file | M2 phase 4 |
| Service-spec round trip | `testenv/fixtures/service-spec/` (2 files) | copied byte for byte from `internal/dockerclient/testdata` | The service specs the raw-JSON inspect→update must keep unchanged | M2 phase 4 |

`testenv/fixtures/README.md` lists each file with its generator and how to regenerate it, and
`testenv/tests/fixtures.rs` checks that every file parses, that the README and the tree agree,
that `wire/` matches its index, that the cron expectations follow difference 4 and that the
copied specs equal their Go testdata.

## Action coverage

Every `wire.ActionType` in `internal/transport/wire/wire.go`, the Go executor case that serves it
(`internal/agent/executor/executor.go`) and its Rust home. In Rust, `ActionType` is an enum and the
executor matches it exhaustively; with `wildcard_enum_match_arm` denied, a missing arm fails to
compile. Each row also needs a black-box test in the M3 phase 7 suite, or in M5 for
controller-only paths. M3 phase 1 re-listed the 27 constants (finding 7): none was missing, and
`runhold-protocol/tests/wire_fixtures.rs` fails if `index.json` and the enum stop agreeing. A
constant the enum does not know decodes as `ActionType::Unknown` and is ignored, never refused.
Since M3 phase 5 the executor (`runhold_agent::executor::ActionExecutor`) answers an `Unknown`
action as Go's default case does (`unknown action "<name>"`), and the log and terminal actions are
served by the link (`runhold_agent::link::Sessions`), as Go's client serves them; their executor
arms answer `internal` if one ever reaches it.

| Action | Rust home (`runhold_protocol::wire::ActionType`) | Rust operation | Phase |
| --- | --- | --- | --- |
| `container.restart`, `container.stop`, `container.remove` | `ContainerRestart`, `ContainerStop`, `ContainerRemove` | `Client::{restart_container, stop_container, remove_container}` | M3 phases 3 and 5 (the executor arm) |
| `service.restart` (ForceUpdate++), `service.image_digest_refresh` (re-pin) | `ServiceRestart`, `ServiceDigestRefresh` | `Client::{restart_service, refresh_service_image_digest}`, through `raw-spec` | M3 phases 3 and 5 (the executor arm) |
| `service.remove` | `ServiceRemove` | `Client::remove_service` | M3 phases 3 and 5 (the executor arm) |
| `network.remove`, `volume.remove`, `config.remove`, `secret.remove` | `NetworkRemove`, `VolumeRemove`, `ConfigRemove`, `SecretRemove` | `Client::{remove_network, remove_volume, remove_config, remove_secret}`, the network and the volume re-checked through `removal` | M3 phases 3 and 5 (the executor arm) |
| `node.prune` | `NodePrune` | `Client::prune_node` (networks one by one, never the engine's network prune) | M3 phases 3 and 5 (the executor arm) |
| `inventory.refresh` | `InventoryRefresh` | collector, the executor arm (it triggers a refresh and does not wait) | M3 phases 4 and 5 |
| `inspect.{container,service,node,network,volume,config,secret}` | `InspectContainer`, `InspectService`, `InspectNode`, `InspectNetwork`, `InspectVolume`, `InspectConfig`, `InspectSecret` | read side + redaction, capped at 256 KiB (`too_large`) | M3 phases 2 and 5 |
| `stats.containers` | `StatsContainers` | `Client::container_stats` (M3 phase 3), the executor arm | M3 phase 5 |
| `logs.start`, `logs.stop`, `agentlogs.start`, `servicelogs.start` | `LogsStart`, `LogsStop`, `AgentLogsStart`, `ServiceLogsStart` | `Client::{stream_container_logs, stream_service_logs}` (M3 phase 3), the `logstream` manager (not the executor, as in Go) | M3 phase 5 |
| `terminal.start`, `terminal.stop` | `TerminalStart`, `TerminalStop` | `Client::container_exec_*` (M3 phase 3), `terminal` | M3 phase 5 |
| `compose.image_digest_refresh` | `ComposeDigestRefresh` | `compose::refresh`; until then the arm answers `internal` (`this agent cannot run Compose refreshes`) | M3 phase 6 |

## Cleanup ledger

Changes collected during the port and made after the cutover. Rows owned by M7 phase 3 are made
there, one commit per row, in ledger order. A docs row is owned by M7 phase 2, made in that phase's
`docs` commit, and skipped by M7 phase 3. Each code row's type is fixed when the row is written, by
AGENTS.md's rule (whether the change ships): a row that changes the binaries, the images, the API,
the wire or the UI is `fix` or `feat` (with `!` and a footer if it breaks a contract); a row with no
observable effect is `refactor`. Rows that change the API go spec-first, then `make api-types` and
`make verify-web`.

The drifted areas the roadmap names (the cycle-breaking leaf packages, the ten compose packages, the
image packages and the label packages) are, as far as the roadmap places them, consolidated by the
port's own module tree (see [Workspace layout](#workspace-layout)), with no observable effect, so
they need no row here. Packages the tree does not place yet (for example `internal/composedecl` and
`internal/removal`) are placed by the plan of the milestone that ports them; a placement with an
observable effect gets a row.

| Row | Change | Intended type | Owning milestone |
| --- | --- | --- | --- |
| 1 | Docs left Go-shaped by M0's scope rule: the Go source paths (`internal/...`) and goroutine wording across `docs/`, the Go behaviour Rust keeps (RFC 3339 nanosecond trimming, base64 `[]byte`, Go struct tags), and `features/technical-stack/{backend,build-packaging,testing}.md` rewritten for Rust. The profiling procedure in `engineering/health-audit.md` (the `pprof` build tag, `RUNHOLD_PPROF_ADDR`, `-config`) rewritten or removed, since differences 2, 8 and 13 break it. `engineering/rust-port-conventions.md` gains the multi-crate variant and loses the wrong "originally MIT-licensed" line (finding 8). The agent variable in `features/deployment-example.md` corrected (finding 14), and the undeclared `server.*` keys of `features/configuration.md`'s example (finding 20). Every other Go-shaped mention the spec notes do not mark: the single-dash `-config` (for example `features/configuration.md` §13.1.1 and its upgrade notice, and the `command:` lines of `features/deployment-example.md`) and `RUNHOLD_PPROF_ADDR` (for example `engineering/idle-cost-audit.md`); a search of `docs/` for `-config` and `PPROF` lists them. `features/roadmap.md` is history and is not edited. | `docs`, inside M7 phase 2's `docs(agents)` commit | M7 phase 2 |

## Findings during the port

| # | Date | Finding | Resolution | Owner |
| --- | --- | --- | --- | --- |
| 1 | 2026-11-12 | Go's koanf drops unknown YAML keys and unknown `RUNHOLD_*` variables silently (`features/configuration.md` §13.1 "Keys that are planned, not read", and §13.5.1). Difference 8 assumed the Rust loader refuses unknown keys, which was itself an unlisted difference. | Maintainer's decision: refuse all unknown keys. Recorded as difference 13. | M0 phase 3 (spec); M3 phase 4 (agent loader, `internal/config/agent.go`; applied: `crates/runhold-agent/src/config.rs`); M4 phase 1 (controller loader) |
| 2 | 2026-11-12 | No text in the features spec exists for the duration grammar, the log format key (`log.format`: `json\|text\|plain`, `internal/config/types.go:136`), pprof (`RUNHOLD_PPROF_ADDR`, the debug build tag), the `go_*`/`process_*` metrics or the exposition format. `engineering/health-audit.md` documents a pprof profiling procedure that the cutover breaks. | Their marker notes are new text at the owning section heads; the health-audit procedure is cleanup ledger row 1. | M0 phase 3 (spec notes); M7 phase 2 (health-audit procedure) |
| 3 | 2026-11-12 | The cron dialect is specified in `features/technical-stack/backend.md` ("robfig/cron (5-field standard cron)"), not in `features/configuration.md`. | The difference 4 note goes in `backend.md`, with pointer notes in `configuration.md` and `maintenance.md`. | M0 phase 3 |
| 4 | 2026-11-12 | The agent token at rest is specified in `features/wire-protocol.md` and `features/data-model.md` (bcrypt), not in `features/security.md`. | The difference 10 notes go there; `security.md` §5.4 gets a summary note. | M0 phase 3 |
| 5 | 2026-11-12 | Go applies the custom SQLite function `runhold_redact_credentials` (`internal/db/functions.go`) at query time, so rows stored before write-time redaction still search redacted. With one fresh baseline every row is redacted at write (`internal/db/queries.go` `InsertAuditEvent`), so matching the stored text gives the same answer. | Part of difference 11; `features/ui/activity-settings.md` stays true and is not edited. | M5 phase 2 (audit search) |
| 6 | 2026-11-12 | The Docker API range in `features/edge-cases.md` (the SDK speaks 1.40–1.56, negotiation, proxy variables ignored) is Go-SDK behaviour that bollard may not match. | Resolved (M3 phase 2). The range, the negotiation and the pinned-version check hold as moby's (`client::tests::new_api_version_range`; the negotiation is moby's ping, finding 55). The proxy does not: a Go run shows moby's own calls to a `tcp://` host going through `HTTP_PROXY` (only the raw service list dials directly), and neither docker-client nor bollard reads the proxy variables (`client::negotiation_tests::the_proxy_variables_are_not_read`: never asked for, and a proxy they name sees no connection), so bollard's calls cannot be made to. Maintainer's decision (2026-11-15): difference 15. | M3 phase 2 |
| 7 | 2026-11-12 | `internal/transport/wire/wire.go` defines 27 `ActionType` constants, where the roadmap says 25; its action-coverage table already lists all 27. | Count corrected here; the table is unchanged. Resolved in M3 phase 1: the constants re-listed are 27, unchanged, and the action-coverage table names each one's `ActionType` variant. | M3 phase 1 |
| 8 | 2026-11-12 | `engineering/rust-port-conventions.md` (Provenance) gives every adapted file the line "originally MIT-licensed", but BitGauge is GPL-3.0-or-later and SDA Apache-2.0; only SSE and awtrix-controller are MIT. | This record states each source's licence (Design decisions, Licence and provenance); the conventions page is corrected when it gets the multi-crate variant. | M2 phase 1 (header script); M7 phase 2 (conventions page, cleanup ledger row 1) |
| 9 | 2026-11-12 | The roadmap says no sibling has a DinD Swarm helper, and that one stays in Runhold's testenv until a second project needs it. SSE already has one (`testenv/src/{dind,cluster}.rs` at `2b6846a0f521`, cut down from Runhold's Go harness). | M2 phase 5 adapts SSE's (reuse ledger, Black-box harness) rather than porting `dind.go` afresh. Whether it moves to rust-common `testenv-core` is a follow-up. | M2 phase 5 |
| 10 | 2026-11-12 | Go validates the maintenance schedules with robfig's `cron.ParseStandard` (`internal/config/validate.go`), which accepts a `TZ=` prefix as well as `CRON_TZ=` (robfig/cron v3 `parser.go`). Difference 4 named only `CRON_TZ=`. | Maintainer's decision: refuse both; difference 4 now names `TZ=`. The next-fire table holds `@every`, `CRON_TZ=` and `TZ=` as expected refusals, outside the croner fallback. | M2 phase 4 (table); M5 phase 4 (parser) |
| 11 | 2026-11-12 | Difference 13 as first written would refuse `RUNHOLD_*` variables Go reads outside the config loader: `RUNHOLD_DEBUG_ENDPOINTS` (`internal/server/meta_handlers.go`, the test-only `/_debug/audit` gate, set by the integration suite) and operator-chosen variables named by the registry `username_env`/`password_env` keys (`internal/config/types.go`). The harness's own `RUNHOLD_TEST_*` variables could also reach a launched binary. | Maintainer's decision: strict with named exemptions. Variables a `*_env` key names, and a fixed list of known non-config variables (`RUNHOLD_DEBUG_ENDPOINTS`), are allowed; the black-box launcher starts each binary with a clean environment, without `RUNHOLD_TEST_*`. | M4 phase 1 (controller loader); M3 phase 4 (agent loader; applied, `KNOWN_NON_CONFIG`); M2 phase 5 (launcher) |
| 12 | 2026-11-12 | Every goose migration has a down step, tested step-wise (`db-and-migrations`). The baseline has none, since nothing older exists, and the roadmap's `at_version(n, seed)` pattern only goes forward. | Open: whether migrations after the baseline carry a down step. | M4 phase 2 |
| 13 | 2026-11-12 | The "must not link" column covers the library crates too (`runhold-protocol`: tokio, bollard, sqlx; `runhold-docker`: sqlx, axum), but the checks the roadmap names, `deny-shipped-{agent,controller}.toml` and the `meta/tests/crate_graph.rs` fallback, walk each binary's graph, which links tokio by design. | Resolved in M2 phase 1 (maintainer, 2026-11-15): cargo-deny runs per product crate, the two libraries included, with `deny-shipped-{protocol,docker}.toml` beside the two binaries' files, each rooted at its crate by `--manifest-path`; the scoping proof is in the lint boundary row. M2 phase 3's `deny_shipped.rs` checks each file against its layout cell. | M2 phases 1 and 3 |
| 14 | 2026-11-12 | `features/deployment-example.md` sets `RUNHOLD_CONTROLLER_URL` for the agent; the key is `controller.url`, so the variable is `RUNHOLD_CONTROLLER__URL` (`internal/config/agent.go`, `.mk/run.mk`). Go drops it silently today, so the example does not work now either; under difference 13 it would refuse to start. | Fix the example to `RUNHOLD_CONTROLLER__URL`, outside M0's scope. | M7 phase 2 (cleanup ledger row 1) |
| 15 | 2026-11-12 | Go's default `log.format` is `plain`, for both binaries (`internal/config/defaults.go`, `internal/config/agent.go`), so dropping `plain` (difference 1) changes the default. | Maintainer's decision: the default becomes `text`, and an explicit `plain` is a config problem. Difference 1 says so. | M3 phase 4 (agent; applied); M4 phase 1 (controller) |
| 16 | 2026-11-12 | Go serves `/metrics` with `promhttp.Handler()` on the default registry (`internal/server/router.go`), which also exposes `promhttp_metric_handler_requests_total` and `promhttp_metric_handler_requests_in_flight`. Difference 6 named only `go_*`. | Maintainer's decision: those families go too. Difference 6 says so. | M5 phase 6 |
| 17 | 2026-11-12 | Go's controller server sets a 5 s `ReadHeaderTimeout`, 30 s `ReadTimeout`, 30 s `WriteTimeout` and 2 min `IdleTimeout` (`internal/server/server.go`); BitGauge's `ServerConfig` is 10 s and 30 s. | Maintainer's decision: keep Go's timeouts. service-kit's `ServerConfig` (`v1.1.0`) takes a header-read timeout, a write-stall timeout and a drain: the 5 s header read is kept, but its 30 s write limit is a stall (no byte for 30 s), not Go's whole-response deadline, and Go's whole-request read and idle limits have no setting; hyper's header-read timeout also closes idle keep-alive connections. Open: either service-kit gains a response deadline and the two limits (M1a or later), or difference 7 lists their loss; difference 7 already records the stall in place of the deadline. With no whole-request read limit, a client can trickle a request body for as long as each read makes progress: whichever way it closes, M4 phase 4 bounds the body read (a body deadline or a minimum rate), not only the list of timeouts. | M4 phase 4 |
| 18 | 2026-11-12 | The plan placed the difference 2 note at the `-config` text of `features/configuration.md` §13.1.1, but that paragraph is followed by an upgrade-notice blockquote, and two adjacent blockquotes fail markdownlint (MD028). | The note sits after the `-config` sentence of §13.3 instead, the page's other statement of the flag. | M0 phase 3 |
| 19 | 2026-11-12 | `features/configuration.md` gives a bare `0` a meaning for several durations (`terminal.max_idle`, `terminal.max_session_lifetime`, the agent's `telemetry.*_interval`), and Go's `time.ParseDuration("0")` accepts it; jiff's friendly format refuses a number without a unit. | Requirement on config-layer: accept a bare `0` as the zero duration, both the YAML integer `0` (Go reached it through mapstructure's weak typing, not `ParseDuration`) and the string `"0"` (environment, quoted YAML), so difference 3 does not break it; tested in both forms with those keys. | M1a phase 1 |
| 20 | 2026-11-12 | The canonical example at the top of `features/configuration.md` sets `server.public_url` and `server.timezone`, which `ServerConfig` (`internal/config/types.go`) does not declare, so Go drops them silently; under difference 13 the example would stop the Rust controller, and the zone of the schedules is `maintenance.timezone`. | The difference 13 note on that page says so; the example is corrected (the two keys removed, or `maintenance.timezone` shown) with the other Go-shaped docs. | M7 phase 2 (cleanup ledger row 1) |
| 21 | 2026-11-12 | Go loads YAML through koanf's `Unmarshal`, whose mapstructure decoder has `WeaklyTypedInput`, so it accepts quoted numbers and booleans (`max_sessions: "32"`, `enabled: "true"`) and reads an integer duration as nanoseconds. A typed serde loader refuses them, an unlisted difference. | Maintainer's decisions: strict, recorded as difference 14. Kept as Go has them: the bare `0` duration (finding 19), the day unit (finding 23), a scalar lifted into a one-element list (`nodes: all`, documented in `features/maintenance.md`; a single `trusted_proxies` entry), an integer read as its text, and `strconv.ParseBool`'s spellings for environment booleans. Every other conversion is refused, including a boolean where text is expected, since Go's `"1"`/`"0"` for it silently misses a label such as `runhold.managed=true`. A conversion table generated from the Go loader (Go fixtures) pins each case. | M1a phase 1 (config-layer); M3 phase 4 (agent loader; applied, the agent rows of `conversions.json`), M4 phase 1 (controller loader) |
| 22 | 2026-11-12 | After the protocol reset (difference 9) the Rust controller speaks version 1, and an agent built before the cutover still sends `protocolVersion` 5. | Open: whether a `hello` carrying any version but the current one is refused. | M7 phase 1 |
| 23 | 2026-11-12 | koanf's default decoder expands a day unit before `time.ParseDuration` (`transformDurationStrHook`, `expandDurationDays`), so Go accepts `30d`, `1.5d` and `7d12h` in YAML strings and environment variables; jiff's friendly format refuses days for a duration. | Maintainer's decision: config-layer keeps the day unit as exactly 24 hours; tested with a retention key. | M1a phase 1 |
| 24 | 2026-11-12 | bollard's attached-stream decoder guesses the framing (`bollard-0.21.1/src/read.rs:50-99`): a chunk whose first byte is 0, 1 or 2 is read as an 8-byte stdcopy header. `start_exec` uses it for TTY output (`exec.rs:270`), so a TTY chunk starting with `\x01` or `\x02` stalls or corrupts the session; `logs` uses it with newline buffering. Go decides the framing from what it knows (the TTY flag; `servicelogs.go` `Multiplexed = !spec.TTY`). | Exec start and logs go through docker-client's own hyper path with an explicit `Framing` the caller chooses: `exec` (`e3ec25651fcb`) and `logs` (`3d75e37a69b0`) released in rust-common v1.2.0; `demux` reads as moby's `stdcopy.StdCopy`. A live TTY session on Docker 29.9.3 got a prompt starting with `\x01` raw and unbuffered. Also a `rust-port-go` trap. | M1a phases 2–3 |
| 25 | 2026-11-12 | Go has no streaming stats (`internal/dockerclient/stats.go:159-167`: `stream=false`, the previous sample included). | `stats::stats_once` only (`c80a602ea03b`), sending Go's exact `?stream=false`; no stream API without a consumer. | M1a phase 4 |
| 26 | 2026-11-12 | Go's restart and digest re-pin send the typed spec back (`actions.go:175-256`); field preservation is proven by `specroundtrip_internal_test.go` fixtures, not by the code path. | `raw-spec` (`c80a602ea03b`) keeps the spec as JSON (bollard's typed `ServiceSpec` drops the fields newer than its model and writes `HealthCheck`); a synthetic spec with unknown fields at three depths survives inspect → `ForceUpdate + 1` → update, and a live round trip in DinD returned the spec sent. Runhold's fixtures are ported in M3 phase 3, not copied into rust-common. Done in M3 phase 3: `ops.rs` restarts and re-pins through `raw_spec`, sending back the inspected JSON with only `TaskTemplate.ForceUpdate` or the image changed, and Go's two fixtures survive both round trips (`ops_tests.rs` `service_spec_round_trip_*`). | M3 phase 3 |
| 27 | 2026-11-12 | BitGauge's loader is narrower than the roadmap assumed (`bitgauge/src/config/load.rs`, `raw.rs`): no `*_file` indirection, the whole env path lowercased, every list key split and trimmed, problems printed without their location, a variable without `__` ignored. Go reads `*_file`/`*_env` in five consumers with two trimming rules and splits only `terminal.default_shells` and `server.trusted_proxies`, untrimmed (`load.go:95-97`). | Each is a parameter of `config-layer` (`5165ea41e034`): `EnvOverlay` map paths that keep their case and `ListSplit` per key (`ItemTrim`, `EmptyValue`), `Unseparated`, `Source` with the location; `*_file` is `read_secret_file` with `SecretTrim::{TrailingWhitespace, Whitespace}`, a helper the consumer calls. | M1a phase 1 |
| 28 | 2026-11-12 | Licence: BitGauge is GPL-3.0, rust-common is MIT OR Apache-2.0. | Maintainer's decision (2026-11-12): the sole author relicenses the extracted BitGauge config files; each `config-layer` module doc carries the extraction line and that sentence, and the commit body says so. | M1a phase 1 |
| 29 | 2026-11-12 | make-common's local clone was stale: the remote had `v1.13.1` (and `v1`/`latest` on it) while the local `origin/main` was behind. | M1b fetched before branching `feat/rust-release-image` from the fresh `origin/main`. | M1b |
| 30 | 2026-11-12 | Finding 17 (service-kit response deadline, "M1a or later") is not M1a's: M1a does not touch service-kit. | It stays with M4 phase 4, as difference 7 says. | M4 phase 4 |
| 31 | 2026-11-12 | make-common's `rust-release.mk` sets its pins (zig, cargo-zigbuild, rust-std and their sha256s), `RUST_RELEASE_DIR`, the shipped platforms (`RUST_RELEASE_SHIPPED_PLATFORMS`; `RUST_RELEASE_PLATFORMS` was already `?=`) and the triples with `?=`, where the BitGauge and SDA copies used `:=`: a consumer sets them before the include, and an exported environment variable of the same name now wins too; `RUST_RELEASE_DIR` is recursive, so a `DIST_DIR` set after the include counts. `make -n rust-release-dist` with fixed stamps in SDA and BitGauge differs from their copies only in the "not on PATH" message; SDA's real build gives the same `checksums.txt` byte for byte (its amd64 and its arm64 entries); the two-binary build was checked in a scratch workspace. | M6 phase 2 sets no pin of its own and keeps CI free of variables with those names; a pin Runhold's meta-tests read is set before the include. | M6 phase 2 |
| 32 | 2026-11-12 | jiff refuses a repeated unit, so the plan's day fallback (`7d12h` → `168h12h`, then jiff) cannot parse finding 23's `7d12h`. Beyond finding 23's forms, jiff's grammar decides: `1h1d` and `1d1d` are refused (Go: 25h, 48h), `1.5h30m` is refused (Go: 2h), more than nine fraction digits are refused (Go cuts them); after the day part, `7d 12h`, `1h, 30m`, `1,5h`, `2 hours` and `2h ago` (negative) are accepted (Go refuses them). The day part itself is config-layer's, so `1.5d12h` and `-1d` read as in Go, and `7d, 12h`, `2 days` and `1d ago` are refused, as in Go. | `config-layer` turns a leading day part into hours with koanf's digit-wise product (checked against a Go run of `expandDurationDays`) and parses it apart from the rest. Maintainer's decision (2026-11-13): jiff's grammar decides the forms beyond finding 23, listed in difference 3; no stricter port. | M3 phase 4 (applied for the agent; the controller in M4 phase 1) |
| 33 | 2026-11-12 | Go reads an environment integer with `strconv.ParseInt(s, 0, 64)` (mapstructure weak decode), so `0x10`, `010` and `1_000` load; difference 14 does not list refusing them. | `config-layer` offers `IntegerSyntax::GoBaseZero` (a port of `ParseUint`/`underscoreOK`) beside `Decimal`. Maintainer's decision (2026-11-13): Runhold's loaders use `IntegerSyntax::Decimal`, so a non-decimal environment integer is a config problem (difference 14). `Decimal` was `str::parse`, which reads `010` as 10 where Go read 8; a second decision makes it refuse a leading zero, in the rust-common patch release M3 phase 4 pins. | M3 phase 4 (applied for the agent; the controller in M4 phase 1) |
| 34 | 2026-11-12 | `config-layer`'s typing differs from Go's loader on four forms difference 14 does not name: a whole float where text is expected (`8.0`; Go writes `8`) is refused; a YAML integer beyond the 64-bit range read as text is refused, as a float (Go writes the digits of the float it rounds to; one between `i64::MAX` and `u64::MAX` keeps its digits in both); YAML `1__0` and `1_0.5` stay text (yaml.v3 reads numbers); a non-UTF-8 secret file is refused (Go keeps the bytes). | Maintainer's decision (2026-11-13): config-layer's reading stays and the four forms are listed in difference 14. | M3 phase 4 (applied for the agent; the controller in M4 phase 1) |
| 35 | 2026-11-12 | moby's client rewrites some requests on its side: `ContainerLogs`/`ServiceLogs` send no `tail` for `""` or `all` (Runhold's wire pins show `tail=all` only because the recorder normalises it, `applyWireAllowances`) and turn `since` (and, for containers, `until`) into `<seconds>.<nanoseconds>` against the wall clock and the local timezone (`timestamp.GetTimestamp`); `ServiceUpdate` runs `validateServiceSpec` and normalises the container spec image or plugin remote to its familiar form (`reference.TagNameOnly`, then `FamiliarString`: `:latest` added to a name with neither tag nor digest, `docker.io/library/nginx:1@sha256:…` sent as `nginx:1@sha256:…`); `ServiceInspect` without `InsertDefaults` sends no query. | docker-client sends what moby sends on the wire but leaves the conversions to the caller (it reads no clock and keeps the spec as given): M3 phase 5 converts `since`/`until` through the injected clock; M3 phase 3 ports the spec checks and the image normalisation before a raw update. Done in M3 phase 3, phase 5's part included: `logstream::engine_timestamp` converts a container log's `since` and `until` and a service log's `since` as moby does, from the text alone (an RFC 3339 time, or a Unix timestamp as it is; finding 60 for the other forms), and the wire pins hold moby v0.6.2's own query; `ops::update_service` runs `validate_service_spec` and `normalise_image` before the raw update. | M3 phase 3 |
| 36 | 2026-11-12 | A service update with a stale `version` is answered 500 `rpc error: code = Unknown desc = update out of sequence` by Docker 29.8.1, not 409 as the M1 plan assumed. | It is `ErrorKind::Other` in docker-client, as Go sees it (`errdefs.IsConflict` is false); a 409 stays `Conflict`. M3 phase 3's retry code does not expect `Conflict` there. Done in M3 phase 3: no update is retried, as in Go; a stale version reads as `update service "<id>": …` with `ErrorKind::Other`. | M3 phase 3 |
| 37 | 2026-11-12 | docker-client's request bodies and paths, compared with moby's: an empty exec `cmd` or `env` is sent as `null` where Go sends `[]` for a non-nil empty slice (both decode to an empty `[]string` in the engine's request struct); IDs go into paths unescaped where moby escapes them (`url.URL{Path}`), so an ID holding `?` or `#` reaches another endpoint where Go gets a 404, one holding `%` names another ID (Go sends `%25`), and one holding a space is refused before sending (Go sends `%20` and gets the engine's 404); `create`, `resize`, logs, stats and raw-spec trim the ID and refuse an empty one, as moby's `trimID`. | Maintainer's decision (2026-11-13): docker-client's own calls (exec, logs, stats, raw-spec, the container wait) escape IDs in paths as moby does, in a rust-common patch release that M3 phase 2 pins. Open: bollard's calls (container inspect, restart, remove and the rest) still build the path with `Url::join`, so an ID holding `?`, `#` or `%` still differs there, and Runhold's Go code does not validate IDs before the call; the maintainer's call (validate in `runhold-docker`, route those calls through docker-client's own path, or a difference) before M3 phase 2. An empty `cmd` or `env` stays `null`: Runhold's Go `ContainerExecRun` passes a nil `Env`, which Go writes as `null` too, so `[]` would differ from Runhold's own requests. Resolved (M3 phase 2) by decision 2: every bollard call with an ID goes through `runhold_docker::ids::check`, which answers a container, service, volume, config, secret, node or task ID holding a byte moby escapes with the engine's 404 text before anything is sent, and escapes a network's ID as moby does (finding 54); the reads go through `raw_get` with moby's escaping. `TestDocker_NamesRefuseEscapedCharacters` proves the premise on a DinD Swarm. | M3 phase 2 |
| 38 | 2026-11-12 | serde-saphyr's `strict_booleans` reads `true` and `false` in any case, so `config-layer` read YAML `tRuE` as a boolean, where koanf with yaml.v3 reads it as text: a label value Go accepted would fail as text. | `config-layer` takes a `yaml::Booleans` (`cf92463`): `AnyCase` keeps BitGauge's reading, `GoYamlV3` reads only `true`, `True`, `TRUE`, `false`, `False`, `FALSE` as booleans, values and keys; Runhold's loaders use `GoYamlV3`. Maintainer's decision (2026-11-13): what still differs from yaml.v3 is listed in difference 14, with no fix: `!!bool` on another case of `true` or `false` (`!!bool tRuE`) is text where Go refuses it (`!!bool yes` is refused by both); a custom tag (`!x TRUE`, `!x 12`) keeps the typed value where Go gives text; a key that is not text (`true:`, `010:`, `null:`) is refused where koanf takes its `%v` text (nested) or its spelling (top level); an alias key repeating a key is a duplicate where Go lets the last win. | M3 phase 4 (applied for the agent; the controller in M4 phase 1) |
| 39 | 2026-11-12 | make-common's `rust-release.mk` copied the binaries from `<repo>/target` whatever directory cargo wrote to, so a `CARGO_TARGET_DIR` or `build.target-dir` packaged stale binaries or failed. | The copy reads cargo's effective target directory from `cargo metadata`, and a target or build directory other than the checkout's `target/` is remapped to `/src/target`, so the bytes match a default build (make-common `f741270`, released in v1.14.0; v1.14.1 makes `rust.mk`'s `rust-dist` read the same target directory from cargo metadata). | M1b |
| 40 | 2026-11-15 | The IaC mutation ban lists bollard's `update_service`, `create_*`, `update_*`, `remove_*`, `prune_*`, `kill_container`, `update_swarm` and `update_node`, but bollard 0.21.1 names its service, config, secret, node and checkpoint removals `delete_*` (`delete_service`, `delete_config`, `delete_secret`, `delete_node`, `delete_checkpoint`), and also mutates through `init_swarm`, `join_swarm`, `leave_swarm`, `restart_container`, `stop_container`, `start_container`, `rename_container`, `pause_container`, `unpause_container`, `commit_container`, `tag_image`, `push_image`, `connect_network`, `disconnect_network`, `upload_to_container` and the plugin calls. | M2 phase 1 banned the list as written (27 methods). M2 phase 3 extends the ban to every bollard 0.21.1 call that changes Docker state, 60 methods in `crates/runhold-docker/clippy.toml`, each with `allow-invalid`, and `meta/tests/lint_inheritance.rs` requires them all. Resolved; M3 phase 2 reviews each one an operation uses. | M2 phases 1 and 3 |
| 41 | 2026-11-15 | M2 phase 2 could not edit `.claude/settings.json`: the agent's auto-mode permission classifier refuses changes to the permission allowlist and hooks. So `scripts/hooks/rustfmt-on-edit.sh` is added but not yet run by any `PostToolUse` hook, and BitGauge's cargo and Rust allowlist entries are missing. | Done (2026-11-15, by the maintainer): `.claude/settings.json` runs `"$CLAUDE_PROJECT_DIR"/scripts/hooks/rustfmt-on-edit.sh` as a second `PostToolUse` command beside the gofmt one, and allows `make verify-rust`, `make rust-{build,test,clippy,fmt,fmt-check,doc}`, `make rust-meta-tests`, `cargo {build,test,clippy,fmt,tree,doc} *` and `rustfmt *`. | Maintainer |
| 42 | 2026-11-15 | The cron table (`testenv/fixtures/cron/next_fire.json`) records robfig/cron v3.0.1 skipping days that exist around `Australia/Lord_Howe`'s half-hour DST shift: `@daily`, `@midnight` and `0 0 ? * *` fire on Apr 5 and then Apr 7 (no Apr 6), and on Oct 4 and then Oct 6; `@weekly` goes from Apr 5 to Apr 19 and from Oct 4 to Oct 18; `0 3 * * *`, `5 4 * * *` and `0 6 * * SUN-SAT` from the Apr 4 and Oct 3 starts first fire on Apr 6 and Oct 5, skipping Apr 5 and Oct 4. The rows are `same`, since the plan writes `expect` from difference 4 only, so under the croner fallback (Design decisions, Cron) M5 would wrap croner to skip those maintenance runs too. | For the maintainer, before M5: whether these rows become a numbered difference (croner's fires, with `expect` changed) or a rule to wrap. The fixture keeps what Go does either way. | M5 |
| 43 | 2026-11-15 | The harness library's unit controls (the launcher, identity, cluster and fake-agent tests the plan asks for) need its `integration` feature, and make-common's `rust-test` runs the default features only, so `make verify` would not run them. | `make rust-test-testenv` runs `cargo test -p testenv --features integration --lib` (no Docker); `make verify` and `make rust-test-integration` run it. | M2 phase 5 |
| 44 | 2026-11-15 | Three tests of the first go/go slice seed or read state through internals: `TestInventory_ContainerState` and `TestInventory_MovedTagKeepsDeclaredReference` read the inventory through the agent's own Docker client (`dockerclient.ListContainers`), and `TestInventory_NodesAndAudit` enrolls the agent's credentials itself and runs the agent in-process with them. | Fixed fallback: the same state through config and the API. The agent under test runs on the manager, enrolling itself with the bootstrap token, and the containers are read back from `GET /api/containers`, polled until the agent reports them (Go read once, right after the retag). No test needed a crate test. | M2 phase 6 |
| 45 | 2026-11-15 | M3's plan gives `ErrorCode` 14 constants, but `internal/transport/wire/wire.go` defines 13; the longer list in `internal/audit/outcome.go` is the controller's audit vocabulary, not the wire's. | `runhold_protocol::wire::ErrorCode` has the 13, with `Unknown` for any other text; the audit codes belong to M5. | M3 phase 1 |
| 46 | 2026-11-15 | Go's `json.Unmarshal` matches an object key to a field case-insensitively (an exact match first) and lets the last of two duplicate keys win; serde matches keys exactly and refuses a duplicate field of a struct. Every peer the agent has is the Go or the Rust controller, which write the exact names once, so the difference is reachable only by a hand-made message. | Not ported, the case-insensitive and duplicate-key rules; unknown keys are ignored as in Go. If a peer ever writes other spellings, the fix is a decoding visitor per struct, as `labels::decode_json` already has for label maps. | M3 phase 1 |
| 47 | 2026-11-15 | A decode error's text is serde_json's, not `encoding/json`'s (`invalid type: integer, expected a string at line 1 column 7` against `json: cannot unmarshal number into Go struct field …`). In Go it reaches only an `err` log field (`internal/transport/agent/client.go`: `terminal start: unmarshal params`); the wire carries fixed messages (`invalid terminal start params`). | Kept in Rust wording, as difference 5 does for config errors: the messages and the fixed wire texts are Go's. M3 phase 5 checks each decode site keeps Go's fixed wire message. | M3 phases 1 and 5 |
| 48 | 2026-11-15 | serde_json with `arbitrary_precision` keeps a number's digits but writes its exponent back as `e+`/`e-` (`1E5` becomes `1e+5`), where Go's `UseNumber` round trip in `redact.InspectEnv` keeps `1E5`. Docker encodes its inspect documents with Go, which writes only `e+`/`e-`, so no document reaches it. | Not ported; the `redact::inspect` module doc and its test say so. | M3 phase 1 |
| 49 | 2026-11-15 | jiff's civil `DateTime` stops at year 9999 and its `Timestamp` a day earlier, so a `GoTime` cannot hold year 10000, which Go's `MarshalJSON` refuses with `Time.MarshalJSON: year outside of range [0,9999]`. `time.Parse` cannot read such a year back either. | `GoTime` keeps a civil time and an offset, so every time Go can parse is held; marshalling a negative year gives Go's refusal text, which the fixture's year-10000 case pins. | M3 phase 1 |
| 50 | 2026-11-15 | bollard-stubs 1.53.1 closes every enum (a task state, a container state, a node role) with no fallback arm, so one value it does not know fails a whole list, where moby's Go client decodes those fields as strings. The agent speaks up to API 1.56. | Maintainer's decision (2026-11-15): docker-client gains raw reads (`raw_get::get`, rust-common `v1.4.0`), and `runhold-docker` decodes every read into its own serde types with open strings. The event stream stays on bollard's `EventMessage`: the filter asks for the four types it models, and its `scope` enum (`local`, `swarm`) is all Docker writes. | M3 phase 2 |
| 51 | 2026-11-15 | Two more `encoding/json` rules serde does not share, past finding 46's: a `null` map value is kept by Go as the key with a zero value, and dropped by `runhold-docker`'s null pass (`client::first_value`, which leaves a `null` member at its zero value as Go does); serde's derive reads a JSON array into a struct field by field, where Go refuses it. Docker writes neither into the answers read. | Not ported, as finding 46. | M3 phase 2 |
| 52 | 2026-11-15 | A `DOCKER_HOST` with a path (`tcp://host:2375/prefix`): moby puts the path in front of every request, docker-client reads it as part of the address, and bollard drops a base path (`Url::join`). | Maintainer's decision (2026-11-15): refused when the client is built, with a text naming the variable; difference 16. | M3 phase 2 |
| 53 | 2026-11-15 | `netip.ParseAddr` explains each refusal (`IPv4 field has value >255`, `unexpected character (at "%eth0")`); `runhold_docker`'s `netip` gives the values and every `ParsePrefix` text of a Go run (40 cases), but for an address only Go's catch-all `unable to parse IP` and the empty-zone text. Docker writes its addresses canonically, so the text reaches only a failed list's error, which Go too only logs. | Not ported. | M3 phase 2 |
| 54 | 2026-11-15 | Decision 2 assumed the engine refuses `?`, `#`, `%`, a space and `/` in every name. `TestDocker_NamesRefuseEscapedCharacters` shows it does for containers, services, volumes, configs and secrets, and that a network takes all five; moby reaches such a network because it escapes the path, and bollard passes an ID escaped beforehand through as it is (the test inspects and removes each). The not-found text kept for a volume (`get <id>: no such volume`) was not Docker 29's either. | Maintainer's decision (2026-11-15): `ids::check` escapes a network's ID as moby does and keeps the refusal for the other kinds; the volume text is Docker 29's (`volume <id> not found`), each kind's checked by the DinD test. | M3 phase 2 |
| 55 | 2026-11-15 | moby negotiates with `HEAD /_ping` (then `GET /_ping`) and reads the `Api-Version` header; bollard and the first draft of `runhold-docker` used `GET /version`, which a socket proxy may refuse while it allows the ping. Over a unix socket moby sends `Host: api.moby.localhost`, docker-client sent `docker`; moby's `User-Agent` is `moby-client/v0.6.2 <GOOS>/<GOARCH>`. moby's own calls discard a failed negotiation and go out at 1.56 (`getAPIPath`), while Go's raw service list fails with `negotiate API version: …`. | Maintainer's decision (2026-11-15): rust-common `v1.4.0` adds `raw_get::ping` and sends moby's `Host` over a unix socket; `runhold-docker` negotiates with it, lenient for every read and strict for the service list as Go is, and sends moby's `User-Agent` on every request. Not kept: Go's raw service list carried net/http's default `User-Agent` (`Go-http-client/1.1`); the Rust list carries moby's. `NewWithHost` is not ported: it has no production caller. | M3 phase 2 |
| 56 | 2026-11-15 | docker-client hands a refusal over as its body's `message`, or the body itself when it has none, and drops the `Content-Type`. moby's `checkResponseErr` words an empty body, a JSON body without a message and a trimmed text body each its own way. | `error::refusal_text` rebuilds moby's texts from the status and the message (`services::list_tests::list_services_error_class_matches_the_sdk` holds Go's eight). Not reachable from the message alone, and not ported: a JSON body whose `message` is empty reads as an empty body (Go: `API returned a <status> … but provided no error-message`), and an `application/json` body that is not JSON keeps its text (Go: `error reading JSON: …`). | M3 phase 2 |
| 57 | 2026-11-15 | The event subscription, compared with moby's: docker-client's stream reports a line it cannot decode and goes on, where moby's decoder ends the subscription at it; moby writes the type filter as `{"type":{"container":true,…}}` and bollard as `{"type":["container",…]}`; moby asks for JSON lines with an `Accept` header and docker-client sends none. | `Events::next` ends the subscription at the first failure and answers `EOF` after the stream's end, as moby's channel does. The daemon's `filters.FromJSON` reads both filter forms as one filter, and without an `Accept` header it writes the newline-delimited JSON docker-client reads, so neither request reaches the engine differently. | M3 phase 2 |
| 58 | 2026-11-15 | M3's plan names SDA's event reconnect, a new subscription from the last event's time plus 1 ns. Go's `Subscribe` (`internal/dockerclient/events.go`) takes no `since`: after a dropped stream the collector re-probes, subscribes afresh and sends a full baseline, so an event lost in the gap is covered by the new snapshot. | Not ported: `Client::subscribe` takes no `since`, as Go's; the reconnect is the collector's, ported as Go's in M3 phase 4. | M3 phases 2 and 4 |
| 59 | 2026-11-15 | Go reads every container's log stream as multiplexed (`StreamContainerLogs` always demultiplexes with `stdcopy`), a TTY container's included, which the engine sends raw; the service stream picks its framing from the service's TTY. | Preserved quirk: `stream_container_logs` always asks docker-client for `Framing::Multiplexed`, and `stream_service_logs` takes the framing from `ServiceLogInfo`. Open for the maintainer: whether a TTY container's log is read raw after the cutover (a `fix` row). | M3 phase 3 |
| 60 | 2026-11-15 | moby's `GetTimestamp` also reads a duration against the clock (`10m`) and a time with no zone in the local one. The controller forwards only RFC 3339 times and Unix timestamps (`parseOptionalTime`). | Not ported: `engine_timestamp` refuses the other forms with moby's own text (`invalid value for "since": failed to parse value as time or duration: "<value>"`), before anything is sent, so no clock and no zone is read. | M3 phase 3 |
| 61 | 2026-11-15 | Go's `RefreshServiceImageDigest` dereferences `Spec.TaskTemplate.ContainerSpec`, which is nil on a plugin service, and panics. | `refresh_service_image_digest` reads the image as empty and answers `parse spec image "": …`; nothing is sent. | M3 phase 3 |
| 62 | 2026-11-15 | Go's wire pins hold the requests of the moby client before v0.6.2; the recorder rewrites seven v0.6.2 forms back into them (`wireAllowances`, W3 to W6 and W9 to W11): no exec `Detach`, no empty build-prune `filters`, no `tail` for `all`, `verbose=1` on the disk usage, `stream=false` for stats, no `insertDefaults=false` on a service inspect, and the disk-usage categories in moby's order. | The Rust pins hold moby v0.6.2's own requests, as a Go run records them before the allowances (the prune ones from a portgen run), so no allowance is ported and `TestWireAllowances_LeaveThePinsAlone` has no Rust form. | M3 phase 3 |
| 63 | 2026-11-15 | Go's `refuseLegacyNetworks` decodes the raw inspect into a typed shim, so a `Spec.Networks` that is not a list, or a `PreviousSpec` that does not decode, fails the action with `decode service networks: …`. The first Rust draft read only a list and let any other shape through to the update. | `refuse_legacy_networks` decodes Go's shim, a `null` entry counting as Go's zero element, and fails closed the same way, nothing sent; the decoder's words are serde's (finding 47). | M3 phase 3 |
| 64 | 2026-11-15 | Go ends a log stream through its body: the context's end closes the body, and the scanner first returns what it already read. The first Rust draft also selected on the context's end while reading, which dropped the frames already queued, among them a service's lines that arrive as its `until` deadline fires (`TestStreamServiceLogs_LinesAtDeadlineStillAttributed`). | `deliver_lines` reads until its source ends; the stream ends through docker-client's token (`CallContext::cancellation_at_deadline`), after the frames already read. Recorded in the `rust-port-go` skill. | M3 phase 3 |
| 65 | 2026-11-16 | The plan's IaC review marks each bollard mutation with one `#[expect(clippy::disallowed_methods, reason = "IaC-reviewed: …")]`. No mutation goes through bollard any more (finding 50 and rust-common `v1.5.0`), so the bollard bans match nothing and the first phase 3 draft carried no marker on any change. | The marker moves to what the changes go through: `crates/runhold-docker/clippy.toml` bans docker-client's raw changes, the raw service update and exec's create, and `Client::{post, delete, update_service_raw}`. Each of the 13 operations that sends a change (the container actions, the service update, the removals, the five prune categories, exec's create) carries one IaC-reviewed expect, and `client.rs` one per raw call. | M3 phase 3 |
| 66 | 2026-11-16 | The plan keeps rust-common work to its phase 0 (`v1.3.1`), but the mutations need a raw `POST` and `DELETE` sent as moby sends them (bollard's typed calls differ on the wire, finding 50), and `TestResources_Removal` needs a fake engine answering a `DELETE` apart from the `GET` on the same path. | Maintainer's decision (2026-11-15): rust-common `v1.5.0` adds `raw_request::{post, delete}` (feature `raw-request`) and method-prefixed `FakeEngine` routes (`"DELETE /networks/n1"`); the runhold pins move to it. | M3 phase 3 |
| 67 | 2026-11-16 | A YAML file with a second document: yaml.v3 reads the first and koanf ignores the rest; config-layer refuses the file. | Maintainer's decision (2026-11-16): refuse; listed in difference 14 and the `features/configuration.md` note. The agent's conversion row is tagged with it. | M3 phase 4 |
| 68 | 2026-11-16 | runhold's lock resolved serde-saphyr 2.1.1 with granit-parser 2.1.0, under which five config-layer tests fail (`!!bool tRuE` and the mixed-case boolean rules of `Booleans::GoYamlV3`); rust-common's own lock has 2.0.0. | Fixed fallback: both are locked at 2.0.0 (`cargo update --precise`). Recorded in the `rust-port-go` skill; rust-common pins `=2.0.0` or adapts (follow-ups). | M3 phase 4 |
| 69 | 2026-11-16 | Go's enrollment client follows a `3xx` (up to ten, re-sending the body on 307 and 308); the hyper connection follows none. | Maintainer's decision (2026-11-16): refuse; difference 17, with the `features/wire-protocol.md` note (`enroll::tests::enroll_controller_decisions_are_fatal` holds a 307). | M3 phase 4 |
| 70 | 2026-11-16 | Go accepts a self-signed `CA:TRUE` certificate that is in `controller.tls.ca_file` as the server's own; webpki refuses it (`CaUsedAsEndEntity`). | Maintainer's decision (2026-11-16): accept as Go does. `tls::PinnedOrChained` runs webpki first and, on that refusal alone, accepts a leaf byte-equal to a `ca_file` certificate after checking its name; webpki has already checked its validity. Not checked for such a leaf: its extended key usage, which Go checks. | M3 phase 4 |
| 71 | 2026-11-16 | The plan names tokio-tungstenite's `Connector::Rustls` for the link, which needs the crate's rustls features and their own `tokio-rustls` set-up. | Fixed fallback: the agent dials TCP and TLS itself, with the `ClientConfig` enrollment uses, and calls `client_async_with_config` (feature `handshake` only), with `MAX_MESSAGE_BYTES` as the message and frame caps. Every envelope ends in a newline, as `wsjson.Write`'s encoder writes it. | M3 phase 4 |
| 72 | 2026-11-16 | The plan names `nix` for the disk telemetry's statfs; rustix, already in the workspace through `testenv`, reads it without unsafe code too. | Fixed fallback: `rustix::fs::statfs` (and `rustix::system::uname` for the hostname). | M3 phase 4 |
| 73 | 2026-11-16 | Go's `buildinfo.Version` falls back to the module version or VCS revision its toolchain recorded; cargo records neither. Go logs a duration field as `1m0s` in text and as nanoseconds in JSON; tracing has no duration value. | `buildinfo::version` reads `RUNHOLD_VERSION` at build time, else `devel` (the image builds stamp it in M6). The agent's `retry_in` fields are written as Rust's `Debug` of the duration (`60s`), the value rendering of difference 1's formats. | M3 phase 4 |
| 74 | 2026-11-16 | `runhold-docker`'s log streams took an `AsyncFnMut` sink and an `AsyncFnOnce` service source. The future of a borrowing async closure cannot be shown `Send` for every lifetime, so the agent could not spawn a stream over them (rustc 1.98: "implementation of `Send` is not general enough"). | Fixed fallback: `stream_container_logs` and `stream_service_logs` take an `FnMut(Vec<LogLine>) -> Fut` sink whose `Fut` is `Send + 'static`, and the service source is an `FnOnce(bool, CallContext) -> Fut`; inside the crate a `Deliver` trait carries the chunking and the task attribution, and `LogResolver` returns `impl Future + Send`. The bytes on the wire and the docker tests are unchanged. Recorded in the `rust-port-go` skill. | M3 phase 5 |
| 75 | 2026-11-16 | `node.prune` reads `until` with `time.ParseDuration` and its flags with `strconv.ParseBool`, and their error texts reach the action's failure message; no crate writes either text. | Ported into `runhold_protocol::go_text` (`parse_duration`, `parse_bool`, with the `time` package's own quote), checked against a Go run: 43 durations and every boolean spelling. | M3 phase 5 |
| 76 | 2026-11-16 | Go's `stats.containers` with no container ID marshals a nil slice, so its result is `null`, not `[]`; its CPU and memory figures are Go floats (`0`, not `0.0`). | Kept: the empty list is written as `null` and the figures go through `go_json`, checked against a Go run. | M3 phase 5 |
| 77 | 2026-11-16 | Go's terminal session closes the hijacked exec stream with `Close()` and logs `termsession: close stream` or `termsession: close probe stream` when it fails. A Rust stream is closed by dropping it, which cannot fail. | Fixed fallback: the stream is dropped and the two warnings are never written. Go's first `Close` of a hijacked connection fails only when the connection is already closed, which this path never does; an explicit `shutdown` would warn where Go stays silent, on a peer that has gone. | M3 phase 5 |

## API map

Each Go package or exported item and its Rust home, filled in by the commit that ports it.

| Go | Rust | Milestone |
| --- | --- | --- |
| `internal/transport/wire`: `Envelope`, `MessageType`, `ActionType`, `ActionStatus`, `ErrorCode`, `InventoryKind`, `ProcessOutcome`, every payload and record, `ProtocolVersion` and its feature gates, `MaxMessageBytes`, the report and compose versions, the terminal budgets, `ValidSwarmObjectID`, `ValidLogNode` | `runhold_protocol::wire` (`Envelope::{new,payload,message}`, the `Message` enum, open string enums with an `Unknown` arm; submodules `messages`, `actions`, `events`, `logs`, `terminal`, `inventory`) | M3 phase 1 |
| `encoding/json` as the wire uses it: `omitempty`, nil against empty, HTML escaping, float layout, `[]byte` as base64, `json.RawMessage` compaction, `time.Time` as RFC3339Nano | `runhold_protocol::go_json` (`to_vec`, `to_string`, `to_raw_value`, `GoTime`, `base64_bytes`, `base64_bytes_opt`, the `skip_serializing_if` helpers) | M3 phase 1 |
| `strconv.Quote`, `strings.ToLower` (Unicode 15 tables from go1.26.11) | `runhold_protocol::go_text::{quote, to_lower}` | M3 phase 1 |
| `internal/labels`, `internal/stacklabels`, `internal/composelabels` | `runhold_protocol::labels` (with `labels::stack` and `labels::compose`) | M3 phase 1 |
| `internal/image`, and distribution/reference v0.6.0 with go-digest as it uses them | `runhold_protocol::image` (`image::reference::Reference`) | M3 phase 1 |
| `internal/platformname` | `runhold_protocol::platform` | M3 phase 1 |
| `internal/registry/hostnorm` (with go-containerregistry's `checkRegistry` under Go 1.26 `net/url`) | `runhold_protocol::registry::hostnorm` | M3 phase 1 |
| `internal/redact`: `URLUserinfo`, `QueryTicket`, `Credentials`, `InspectEnv`, `ConfigData`, `Marker` | `runhold_protocol::redact` | M3 phase 1 |
| `internal/dockerclient`, the read side: `New` (`FromEnv`, the API version range, moby's ping), `Info`, `EngineInspect`, `CgroupAccounting`, `ListContainers`, `ListNetworks`, `ListVolumes`, `ListConfigs`, `ListSecrets`, `NodeList`, `ListTasks`, `ListServices` (the raw list with its legacy networks), the `Inspect*JSON` documents, `InspectContainerHealth`, `DiskUsage`, `ContainerLogDriver`, `ServiceLogTarget`, `ResolveTask`, `NodeHostname`, `Subscribe` | `runhold_docker::Client` (`from_env`, `daemon_host`, `info`, `engine_inspect`, `cgroup_accounting`, `list_containers`, `list_networks`, `list_volumes`, `list_configs`, `list_secrets`, `node_list`, `list_tasks`, `list_services`, `inspect_*_json`, `inspect_container_health`, `disk_usage`, `container_log_driver`, `service_log_target`, `resolve_task`, `node_hostname`, `subscribe`), with `CallContext` for Go's `ctx`, `Error` with an `ErrorKind`, `ids` for decision 2, and the `*Info` types | M3 phase 2 |
| `internal/dockerclient`, the mutations and the streams: `RestartContainer`, `StopContainer`, `RemoveContainer`, `RestartService`, `RefreshServiceImageDigest`, `RemoveService`, `RemoveNetwork`, `RemoveVolume`, `RemoveConfig`, `RemoveSecret`, `ContainerExecStart`, `ContainerExecResize`, `ContainerExecInspect`, `ContainerExecRun`, `ContainerStats`, `StreamContainerLogs`, `StreamServiceLogs`, `PruneNode`; `internal/removal` | `runhold_docker::Client` (`restart_container`, `stop_container`, `remove_container`, `restart_service`, `refresh_service_image_digest`, `remove_service`, `remove_network`, `remove_volume`, `remove_config`, `remove_secret`, `container_exec_start`, `container_exec_resize`, `container_exec_inspect`, `container_exec_run`, `container_stats`, `stream_container_logs`, `stream_service_logs`, `prune_node`), with `ExecOptions`, `ExecState`, `ExecStream`, `ContainerStats`, `LogStreamOptions`, `ServiceLogOptions`, `LogStreamError`, `PrunePolicy`, `PruneResult`, `PruneCategoryResult`; `runhold_docker::removal` (`Verdict`, `network`, `volume`, `swarm_object`) | M3 phase 3 |
| `internal/config`, the agent's half: `LoadAgent`, `AgentConfig` and its sections, the agent defaults and validation | `runhold_agent::config` (`load`, `AgentConfig`, `Controller`, `Tls`, `Telemetry`, `Log`, `ComposeProject`, `BootstrapToken`, `LoadError`) | M3 phase 4 |
| `cmd/agent`: the flags, `run`, `buildHello`, `buildTLSConfig`, `enroll` and its policy; `internal/buildinfo` for the agent | `runhold_agent::cli` (`parse`, `Parsed`, `CliError`), `runhold_agent::agent::main`, `runhold_agent::tls::client_config`, `runhold_agent::enroll` (`Attempt`, `EnrollBody`, `enroll`, `EnrollError`), `runhold_agent::buildinfo::version` | M3 phase 4 |
| `internal/logger` for the agent: `ConfigureWithRing`, `ParseLevel`, the redacting writer, `Ring` | `runhold_agent::logger` (`build`, `level_filter`, `Output`, `Ring`, `Subscription`) | M3 phase 4 |
| `internal/agentstate` | `runhold_agent::state` (`load`, `save`, `State`) | M3 phase 4 |
| `internal/agent/dockerhealth` | `runhold_agent::health` (`Probe`, `Snapshot`, `EngineInfoSource`) | M3 phase 4 |
| `internal/agent/collector` | `runhold_agent::collector` (`Collector`, `DockerApi`, `EventStream`, `DiskUsageSource`); `collector.SendFn` is `runhold_agent::outbound::Outbound` | M3 phase 4 |
| `internal/transport/agent`: `Client`, `CapabilityFunc`, `DeclarationsFunc`, `TelemetryFunc`, the executor it calls, and its log and terminal handlers (`handleLogsStart` to `handleTerminalResize`) | `runhold_agent::link` (`Link`, `LinkBuilder`, `Endpoint`, `ComposeReporter` with the phase 4 `NoProjects`, `DiskSampler`, `Executor`, `Sessions`) | M3 phases 4 and 5 |
| `time.ParseDuration`, `strconv.ParseBool` (go1.26.11) | `runhold_protocol::go_text::{parse_duration, parse_bool}` (`DurationError`, `BoolError`) | M3 phase 5 |
| `internal/agent/executor` | `runhold_agent::executor` (`ActionExecutor`, `Operations`, `RefreshTrigger`); the engine's errors as `runhold_agent::engine::Failure` | M3 phase 5 |
| `internal/agent/logstream` | `runhold_agent::logstream` (`LogStreams`, `LogSource`, `Chunks`) | M3 phase 5 |
| `internal/agent/termsession` | `runhold_agent::terminal` (`Terminals`, `Timing`, `ExecRunner`, `ExecIo`, `Started`) | M3 phase 5 |

## Test map

Each Go test and the Rust test that replaces it, or the reason it is not ported, filled in by the
commit that ports it. Every Rust test also names its Go test in ``/// Go: `TestX` ``.

| Go test | Rust test | Reason if not ported |
| --- | --- | --- |
| `TestCluster_SwarmSmoke` (`test/integration/cluster_smoke_test.go`) | `testenv/tests/integration/cluster_smoke.rs` `swarm_smoke`, `TestCluster_SwarmSmoke` with its three subtests |  |
| (none: decision 8's keep control) | `testenv/tests/integration/harness.rs` `sweep_keeps_retained`, `TestHarness_SweepKeepsRetained` |  |
| `TestController_Healthz` (`test/integration/enrollment_test.go`) | `testenv/tests/integration/enrollment.rs` `controller_healthz` |  |
| `TestAgent_Enrollment` (`enrollment_test.go`) | `enrollment.rs` `agent_enrollment`, with its three subtests |  |
| `TestAuth_RolesAndTokens` (`auth_test.go`) | `testenv/tests/integration/auth.rs` `roles_and_tokens`, with its four subtests |  |
| `TestInventory_NodesAndAudit` (`inventory_test.go`) | `testenv/tests/integration/inventory.rs` `nodes_and_audit`, with its five subtests; the agent enrolls itself with the bootstrap token (finding 44) |  |
| `TestInventory_Read` (`inventory_test.go`) | `inventory.rs` `read`, with its eight subtests |  |
| `TestInventory_ContainerState` (`inventory_test.go`) | `inventory.rs` `container_state`, read through `GET /api/containers` (finding 44) |  |
| `TestInventory_MovedTagKeepsDeclaredReference` (`inventory_test.go`) | `inventory.rs` `moved_tag_keeps_declared_reference`, read through `GET /api/containers` (finding 44) |  |
| (none: the fake agent's control) | `testenv/tests/integration/harness.rs` `fake_agent_hello`, `TestHarness_FakeAgentHello` |  |
| `TestParse` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `parse_cases` |  |
| `TestIsSameReferenceUpgrade` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `is_same_reference_upgrade_cases` |  |
| `TestIsImageID` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `is_image_id_cases` |  |
| `TestIsDigestPinned` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `is_digest_pinned_cases` |  |
| `TestIsSemverPinned` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `is_semver_pinned_cases` |  |
| `TestBaseRef` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `base_ref_ignores_the_digest` |  |
| `TestBaseRefOf` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `base_ref_of_cases` |  |
| `TestDigestOf` (`internal/image/ref_test.go`) | `crates/runhold-protocol/src/image/mod.rs` `digest_of_cases` |  |
| `TestRead_UpdatePolicy` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `read_update_policy` |  |
| `TestRead_OptionalFields` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `read_optional_fields` |  |
| `TestRead_GroupAndDescriptionAreVerbatim` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `read_group_and_description_are_verbatim` |  |
| `TestIsProtected` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `is_protected_reads_only_true` |  |
| `TestRead_ReleaseCheckPolicy` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `read_release_check_policy` |  |
| `TestRead_ReleaseCheckIsIndependentOfUpdate` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `read_release_check_is_independent_of_update` |  |
| `TestRead_UnknownReleaseCheckWarnsOnce` (`internal/labels/labels_test.go`) | `crates/runhold-protocol/src/labels.rs` `read_unknown_release_check_warns_once` |  |
| `TestDecodeJSON` (`internal/labels/decode_test.go`) | `crates/runhold-protocol/src/labels.rs` `decode_json_cases` |  |
| `TestDecodeNullJSON_NullYieldsNil` (`internal/labels/decode_test.go`) | `crates/runhold-protocol/src/labels.rs` `decode_null_json_null_yields_nil` |  |
| `TestIsProtectedJSON` (`internal/labels/decode_test.go`) | `crates/runhold-protocol/src/labels.rs` `is_protected_json_cases` |  |
| `TestIsProtectedNullJSON_NullIsUnprotected` (`internal/labels/decode_test.go`) | `crates/runhold-protocol/src/labels.rs` `is_protected_null_json_null_is_unprotected` |  |
| `TestNormalize` (`internal/platformname/platformname_test.go`) | `crates/runhold-protocol/src/platform.rs` `normalize_cases` |  |
| `TestArch` (`internal/platformname/platformname_test.go`) | `crates/runhold-protocol/src/platform.rs` `arch_cases` |  |
| `TestInspectEnv_NoSecretSurvives` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `inspect_env_no_secret_survives` |  |
| `TestInspectEnv_EnvKeepsTheNames` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `inspect_env_env_keeps_the_names` |  |
| `TestInspectEnv_LogOptions` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `inspect_env_log_options` |  |
| `TestInspectEnv_KeepsTheRest` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `inspect_env_keeps_the_rest` |  |
| `TestInspectEnv_RefusesWhatDoesNotParse` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `inspect_env_refuses_what_does_not_parse` |  |
| `TestConfigData` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `config_data_cases` |  |
| `TestConfigData_RefusesWhatDoesNotParse` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/inspect.rs` `config_data_refuses_what_does_not_parse` |  |
| `TestURLUserinfo` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/mod.rs` `url_userinfo_cases` |  |
| `TestQueryTicket` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/mod.rs` `query_ticket_cases` |  |
| `TestCredentials_AppliesEveryScrubber` (`internal/redact/redact_test.go`) | `crates/runhold-protocol/src/redact/mod.rs` `credentials_applies_every_scrubber` |  |
| `TestNormalize` (`internal/registry/hostnorm/hostnorm_test.go`) | `crates/runhold-protocol/src/registry/hostnorm.rs` `normalize_cases` |  |
| `TestEnvelope_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `envelope_round_trip` |  |
| `TestEnvelope_UnknownType_Tolerated` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `envelope_unknown_type_tolerated` |  |
| `TestInventorySnapshotPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `inventory_snapshot_payload_round_trip` |  |
| `TestInventorySnapshotPayload_NetworksVolumesConfigsSecrets` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `inventory_snapshot_payload_networks_volumes_configs_secrets` |  |
| `TestInventorySnapshotPayload_GenerationAndCompleteness_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `inventory_snapshot_payload_generation_and_completeness_round_trip` |  |
| `TestHelloPayload_SelfNodeID_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `hello_payload_self_node_id_round_trip` |  |
| `TestHeartbeatPayload_AgentReport_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `heartbeat_payload_agent_report_round_trip` |  |
| `TestHeartbeatPayload_PreV06_ReportDecodesToZeroValue` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `heartbeat_payload_pre_v06_report_decodes_to_zero_value` |  |
| `TestSecretRecord_NoValueField` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `secret_record_no_value_field` |  |
| `TestConfigRecord_NoValueField` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `config_record_no_value_field` |  |
| `TestActionRequestPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `action_request_payload_round_trip` |  |
| `TestActionResultPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `action_result_payload_round_trip` |  |
| `TestActionResultPayload_Failure_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `action_result_payload_failure_round_trip` |  |
| `TestLogsChunkPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `logs_chunk_payload_round_trip` |  |
| `TestLogsEndPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `logs_end_payload_round_trip` |  |
| `TestLogsEndPayload_RoundTrip_WithCodeAndMessage` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `logs_end_payload_round_trip_with_code_and_message` |  |
| `TestTerminalStartParams_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_start_params_round_trip` |  |
| `TestTerminalOutputPayload_RoundTrip_Base64Bytes` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_output_payload_round_trip_base64_bytes` |  |
| `TestTerminalInputPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_input_payload_round_trip` |  |
| `TestTerminalResizePayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_resize_payload_round_trip` |  |
| `TestTerminalStartedPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_started_payload_round_trip` |  |
| `TestTerminalEndPayload_RoundTrip_WithExitCode` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_end_payload_round_trip_with_exit_code` |  |
| `TestTerminalEndPayload_RoundTrip_ShellNotFound` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `terminal_end_payload_round_trip_shell_not_found` |  |
| `TestErrorPayload_RoundTrip` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `error_payload_round_trip` |  |
| `TestContainerRecord_RoundTrip_NilVersusEmptyRefs` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `container_record_round_trip_nil_versus_empty_refs` |  |
| `TestContainerRecord_RoundTrip_AttachmentsAndPlatform` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `container_record_round_trip_attachments_and_platform` |  |
| `TestMountRef_CarriesNoHostSource` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `mount_ref_carries_no_host_source` |  |
| `TestServiceRecord_RoundTrip_SanitizedRefs` (`internal/transport/wire/wire_test.go`) | `crates/runhold-protocol/tests/wire.rs` `service_record_round_trip_sanitized_refs` |  |
| (none: the corpus round trip) | `crates/runhold-protocol/tests/wire_fixtures.rs`: every `testenv/fixtures/wire/` file and every `wire-encoding.json` case encodes to Go's bytes, the index lists exactly the enum variants, and the two refused times give Go's texts |  |
| (none: the Go tables) | `crates/runhold-protocol/tests/go_tables.rs`: `registry/hosts.json`, `redact/credentials.json` and `image/references.json` row by row |  |
| `TestNew_APIVersionRange` (`internal/dockerclient/client_internal_test.go`) | `crates/runhold-docker/src/client.rs` `new_api_version_range` |  |
| `TestListServices_FailedNegotiationIsRetried` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/client.rs` `list_services_failed_negotiation_is_retried` |  |
| `TestListServices_PrefixedHost` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/client.rs` `list_services_prefixed_host` |  |
| `TestConfigInfo_NoDataField` (`internal/dockerclient/dockerclient_test.go`) | `crates/runhold-docker/src/configs.rs` `config_info_no_data_field` |  |
| `TestContainerInfo_LabelExtraction` (`internal/dockerclient/dockerclient_test.go`) | `crates/runhold-docker/src/containers.rs` `container_info_label_extraction` |  |
| `TestContainerNetworkRefs_SortedAndIdentityOnly` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `container_network_refs_sorted_and_identity_only` |  |
| `TestContainerNetworkRefs_StableAcrossCalls` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `container_network_refs_stable_across_calls` |  |
| `TestContainerNetworkRefs_Empty` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `container_network_refs_empty` |  |
| `TestContainerMountRefs_DropsHostSource` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `container_mount_refs_drops_host_source` |  |
| `TestContainerPlatform` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `container_platform` |  |
| `TestRefIsImageID` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `ref_is_image_id_cases` |  |
| `TestApplyImageFacts` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `apply_image_facts_cases` |  |
| `TestRealExtractionPathsNeverReturnNilForEmpty` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `real_extraction_paths_never_return_nil_for_empty` |  |
| `TestZeroAddresses_StayEmpty_Ports` (`internal/dockerclient/netip_internal_test.go`) | `crates/runhold-docker/src/containers.rs` `zero_addresses_stay_empty_ports` |  |
| `TestComputedPin_ContainerPortsAndState` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/containers_pin_tests.rs` `computed_pin_container_ports_and_state` |  |
| `TestComputedPin_MovedTagKeepsDeclaredReference` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/containers_pin_tests.rs` `computed_pin_moved_tag_keeps_declared_reference` |  |
| `TestReclaimableImageBytes` (`internal/dockerclient/diskusage_internal_test.go`) | `crates/runhold-docker/src/diskusage.rs` `reclaimable_image_bytes_cases` |  |
| `TestReclaimableBuildCacheBytes` (`internal/dockerclient/diskusage_internal_test.go`) | `crates/runhold-docker/src/diskusage.rs` `reclaimable_build_cache_bytes_cases` |  |
| `TestDiskUsageRequest` (`internal/dockerclient/diskusage_internal_test.go`) | `crates/runhold-docker/src/diskusage.rs` `disk_usage_request` |  |
| `TestWirePin_DiskUsage` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/diskusage.rs` `disk_usage_request` |  |
| `TestComputedPin_DiskUsage` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/diskusage.rs` `computed_pin_disk_usage` |  |
| `TestDiskUsage_SameFiguresInBothResponseShapes` (`internal/dockerclient/diskusageshape_internal_test.go`) | `crates/runhold-docker/src/diskusage.rs` `disk_usage_same_figures_in_both_response_shapes` |  |
| `TestSanitizeEngineInfo_NeverCarriesCredentials` (`internal/dockerclient/engine_inspect_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `sanitize_engine_info_never_carries_credentials` |  |
| `TestSanitizeEngineInfo_KeepsOnlyTheAllowList` (`internal/dockerclient/engine_inspect_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `sanitize_engine_info_keeps_only_the_allow_list` |  |
| `TestZeroAddresses_StayEmpty_InsecureRegistryCIDRs` (`internal/dockerclient/netip_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `sanitize_engine_info_keeps_only_the_allow_list` |  |
| `TestSanitizeEngineInfo_EmptyListsAreNotNull` (`internal/dockerclient/engine_inspect_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `sanitize_engine_info_empty_lists_are_not_null` |  |
| `TestComputedPin_EngineInspect` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `computed_pin_engine_inspect` |  |
| `TestComputedPin_ArchIsNormalisedAtTheBoundary` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `computed_pin_arch_is_normalised_at_the_boundary` |  |
| `TestCgroupAccounting` (`internal/dockerclient/stats_internal_test.go`) | `crates/runhold-docker/src/engine.rs` `cgroup_accounting_cases` |  |
| `TestInspectConfigJSON_RedactsThePayload` (`internal/dockerclient/inspect_internal_test.go`) | `crates/runhold-docker/src/inspect.rs` `inspect_config_json_redacts_the_payload` |  |
| `TestServiceLogTarget_Framing` (`internal/dockerclient/servicelogs_daemon_internal_test.go`) | `crates/runhold-docker/src/logs.rs` `service_log_target_framing` |  |
| `TestServiceLogTarget_NoContainerSpec` (`internal/dockerclient/servicelogs_daemon_internal_test.go`) | `crates/runhold-docker/src/logs.rs` `service_log_target_no_container_spec` |  |
| `TestServiceLogTarget_Driver` (`internal/dockerclient/servicelogs_daemon_internal_test.go`) | `crates/runhold-docker/src/logs.rs` `service_log_target_driver` |  |
| `TestResolveTaskAndNodeHostname_ThroughTheEngine` (`internal/dockerclient/servicelogs_daemon_internal_test.go`) | `crates/runhold-docker/src/logs.rs` `resolve_task_and_node_hostname_through_the_engine` |  |
| `TestZeroAddresses_StayEmpty_IPAM` (`internal/dockerclient/netip_internal_test.go`) | `crates/runhold-docker/src/networks.rs` `zero_addresses_stay_empty_ipam` |  |
| `TestComputedPin_NetworkIPAM` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/networks.rs` `computed_pin_network_ipam` |  |
| `TestSecretInfo_NoDataField` (`internal/dockerclient/dockerclient_test.go`) | `crates/runhold-docker/src/secrets.rs` `secret_info_no_data_field` |  |
| `TestServiceInfoFromSwarm_NoUpdateInProgress` (`internal/dockerclient/services_internal_test.go`) | `crates/runhold-docker/src/services.rs` `service_info_from_swarm_no_update_in_progress` |  |
| `TestServiceInfoFromSwarm_CreatedAt` (`internal/dockerclient/services_internal_test.go`) | `crates/runhold-docker/src/services.rs` `service_info_from_swarm_created_at` |  |
| `TestServiceInfoFromSwarm_ZeroCreatedAtIsUnknown` (`internal/dockerclient/services_internal_test.go`) | `crates/runhold-docker/src/services.rs` `service_info_from_swarm_zero_created_at_is_unknown` |  |
| `TestServiceInfoFromSwarm_RollbackInProgress` (`internal/dockerclient/services_internal_test.go`) | `crates/runhold-docker/src/services.rs` `service_info_from_swarm_rollback_in_progress` |  |
| `TestServiceInfoFromSwarm_DesiredCount` (`internal/dockerclient/services_internal_test.go`) | `crates/runhold-docker/src/services.rs` `service_info_from_swarm_desired_count` |  |
| `TestResolveServiceMode_JobModesUseTheAPISpelling` (`internal/dockerclient/services_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_mode_job_modes_use_the_api_spelling` |  |
| `TestResolveServiceNetworkRefs_IDsAndNamesNotGuessed` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_network_refs_ids_and_names_not_guessed` |  |
| `TestRealExtractionPathsNeverReturnNilForEmpty` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `real_extraction_paths_never_return_nil_for_empty` |  |
| `TestResolveServiceNetworkRefs_DNSRRServiceHasNoVirtualIPs` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_network_refs_dnsrr_service_has_no_virtual_ips` |  |
| `TestResolveServiceNetworkRefs_DeprecatedTopLevelSpec` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_network_refs_deprecated_top_level_spec` |  |
| `TestResolveServiceNetworkRefs_DeduplicatesAcrossSources` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_network_refs_deduplicates_across_sources` |  |
| `TestResolveServiceNetworkRefs_None` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_network_refs_none` |  |
| `TestResolveServiceConfigAndSecretRefs_IdentityOnly` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_config_and_secret_refs_identity_only` |  |
| `TestResolveServiceRefs_InFlightRolloutIncludesPreviousSpec` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_refs_in_flight_rollout_includes_previous_spec` |  |
| `TestResolveServiceRefs_ConvergedRolloutRetiresPreviousSpec` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_refs_converged_rollout_retires_previous_spec` |  |
| `TestResolveServiceRefs_UnknownUpdateStateKeepsPreviousSpec` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_refs_unknown_update_state_keeps_previous_spec` |  |
| `TestResolveServiceRefs_NeverUpdatedIgnoresPreviousSpec` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_refs_never_updated_ignores_previous_spec` |  |
| `TestResolveServiceRefs_DeduplicatesAcrossSpecs` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_refs_deduplicates_across_specs` |  |
| `TestResolveServiceConfigAndSecretRefs_NilContainerSpec` (`internal/dockerclient/refs_internal_test.go`) | `crates/runhold-docker/src/services.rs` `resolve_service_config_and_secret_refs_nil_container_spec` |  |
| `TestListServices_OneRequestAfterNegotiation` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/services_list_tests.rs` `list_services_one_request_after_negotiation` |  |
| `TestListServices_SocketHost` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/services_list_tests.rs` `list_services_one_request_after_negotiation` |  |
| `TestListServices_LegacyNetworksByRolloutState` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/services_list_tests.rs` `list_services_legacy_networks_by_rollout_state` |  |
| `TestListServices_LegacyNetworksInTheList` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/services_list_tests.rs` `list_services_legacy_networks_in_the_list` |  |
| `TestListServices_ErrorClassMatchesTheSDK` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/services_list_tests.rs` `list_services_error_class_matches_the_sdk` |  |
| `TestListServices_GlobalDesiredComesFromTheDaemon` (`internal/dockerclient/servicelist_internal_test.go`) | `crates/runhold-docker/src/services_list_tests.rs` `list_services_global_desired_comes_from_the_daemon` |  |
| `TestTaskInfoFromSwarm_ExitCodeOnlyOnceTheTaskEnded` (`internal/dockerclient/tasks_internal_test.go`) | `crates/runhold-docker/src/tasks.rs` `task_info_from_swarm_exit_code_only_once_the_task_ended` |  |
| `TestTaskInfoFromSwarm_StartOnlyWhileRunningAsAsked` (`internal/dockerclient/tasks_internal_test.go`) | `crates/runhold-docker/src/tasks.rs` `task_info_from_swarm_start_only_while_running_as_asked` |  |
| `TestListServices_DecodesAsTheSDKDoes` (`internal/dockerclient/servicelist_internal_test.go`) | (none) | Go decodes its raw list and the SDK's typed list and compares them; the Rust list has one decoder, whose fields the list tests above pin |
| `TestWirePin_PrefixedHost` (`internal/dockerclient/servicelist_internal_test.go`) | (none) | a prefixed `DOCKER_HOST` is refused (difference 16), `client::negotiation_tests::list_services_prefixed_host` |
| (none: decision 2's DinD proof) | `testenv/tests/integration/docker_names.rs` `names_refuse_escaped_characters`, `TestDocker_NamesRefuseEscapedCharacters` with its three subtests |  |
| (none: the client-call rule) | `meta/tests/docker_boundary.rs` `the_docker_crate_calls_the_engine_only_through_its_client`, with its negative controls in `the_client_call_rule_rejects_each_escape` |  |
| `TestWirePin_ContainerActions` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `wire_pin_container_actions` |  |
| `TestWirePin_ServiceRestart` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `wire_pin_service_restart` |  |
| `TestWirePin_ServiceRefresh` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `wire_pin_service_refresh` |  |
| `TestWirePin_ResourceRemovals` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `wire_pin_resource_removals` |  |
| `TestResources_Removal` (`test/integration/resource_removal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `resources_removal`, on a fake engine |  |
| `TestRefuseLegacyNetworks` (`internal/dockerclient/legacynetworks_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `refuse_legacy_networks` |  |
| `TestLegacyNetworks_UpdateIsNeverSent` (`internal/dockerclient/legacynetworks_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `legacy_networks_update_is_never_sent` |  |
| `TestRefreshServiceImageDigest_DigestOnlyPinGuard` (`internal/dockerclient/dockerclient_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `refresh_digest_only_pin_guard` |  |
| `TestServiceSpecRoundTrip_ContainerRestart` (`internal/dockerclient/specroundtrip_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `service_spec_round_trip_container_restart` |  |
| `TestServiceSpecRoundTrip_ContainerRefresh` (`internal/dockerclient/specroundtrip_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `service_spec_round_trip_container_refresh` |  |
| `TestServiceSpecRoundTrip_PluginRestart` (`internal/dockerclient/specroundtrip_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `service_spec_round_trip_plugin_restart` |  |
| `TestServiceSpecRoundTrip_KitchenSinkSetsEveryField` (`internal/dockerclient/specroundtrip_internal_test.go`) | `crates/runhold-docker/src/ops_tests.rs` `service_spec_round_trip_kitchen_sink_sets_every_field` |  |
| `TestWirePin_Exec` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/exec.rs` `wire_pin_exec` |  |
| `TestWirePin_ExecRun` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/exec.rs` `wire_pin_exec_run` |  |
| `TestWirePin_Stats` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/stats.rs` `wire_pin_stats` |  |
| `TestContainerStats_Accounting` (`internal/dockerclient/stats_internal_test.go`) | `crates/runhold-docker/src/stats.rs` `container_stats_accounting` |  |
| `TestContainerStats_FailedSampleCarriesNoAccounting` (`internal/dockerclient/stats_internal_test.go`) | `crates/runhold-docker/src/stats.rs` `container_stats_failed_sample_carries_no_accounting` |  |
| `TestContainerStats_EmptyBatchAsksNothing` (`internal/dockerclient/stats_internal_test.go`) | `crates/runhold-docker/src/stats.rs` `container_stats_empty_batch_asks_nothing` |  |
| `TestContainerStats_CanceledBeforeInfo` (`internal/dockerclient/stats_internal_test.go`) | `crates/runhold-docker/src/stats.rs` `container_stats_canceled_before_info` |  |
| `TestContainerStats_CancelledReturnsContextError` (`internal/dockerclient/streamend_internal_test.go`) | `crates/runhold-docker/src/stats.rs` `container_stats_cancelled_returns_context_error` |  |
| `TestDemuxLogs_PropagatesStreamError` (`internal/dockerclient/logs_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `demux_logs_propagates_stream_error` |  |
| `TestDemuxLogs_CleanEOFReturnsNilError` (`internal/dockerclient/logs_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `demux_logs_clean_eof_returns_nil_error` |  |
| `TestScanLines_TimestampPrefix` (`internal/dockerclient/logs_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `scan_lines_timestamp_prefix` |  |
| `TestDemuxLogs_LinesBeforeSystemErrorAllDelivered` (`internal/dockerclient/logs_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `demux_logs_lines_before_system_error_all_delivered` |  |
| `TestStreamContainerLogs_CancelledReturnsContextError` (`internal/dockerclient/streamend_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `stream_container_logs_cancelled_returns_context_error` |  |
| `TestEndingStream` (`internal/dockerclient/streamend_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `ending_stream` |  |
| `TestWirePin_ContainerLogs` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/logstream_tests.rs` `wire_pin_container_logs` |  |
| `TestServiceLineParser_ExtractsTaskAndNode` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_extracts_task_and_node` |  |
| `TestServiceLineParser_TimestampOnlyWhenAsked` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_timestamp_only_when_asked` |  |
| `TestServiceLineParser_OtherDetailsNeverEmitted` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_other_details_never_emitted` |  |
| `TestServiceLineParser_MalformedIDsRejected` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_malformed_ids_rejected` |  |
| `TestServiceLineParser_EmptyDetailsHasNoAttribution` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_empty_details_has_no_attribution` |  |
| `TestServiceLineParser_UnexpectedShapeFails` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_unexpected_shape_fails` |  |
| `TestServiceLineParser_DaemonErrorLineIsAnError` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_daemon_error_line_is_an_error` |  |
| `TestStreamServiceLogs_UnexpectedShapeEmitsNoLine` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_unexpected_shape_emits_no_line` |  |
| `TestStreamServiceLogs_DriverUnsupportedClassifiedInBothFramings` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_driver_unsupported_classified_in_both_framings` |  |
| `TestStreamServiceLogs_OtherDaemonErrorIsPlain` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_other_daemon_error_is_plain` |  |
| `TestStreamServiceLogs_LinesBeforeReadErrorStay` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_lines_before_read_error_stay` |  |
| `TestStreamServiceLogs_RawNeverThroughStdcopy` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_raw_never_through_stdcopy` |  |
| `TestStreamServiceLogs_MultiplexedKeepsStreams` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_multiplexed_keeps_streams` |  |
| `TestStreamServiceLogs_UntilFiltersEachLine` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_until_filters_each_line` |  |
| `TestStreamServiceLogs_PastUntilForcesFollowOff` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_past_until_forces_follow_off` |  |
| `TestStreamServiceLogs_FutureUntilKeepsFollow` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_future_until_keeps_follow` |  |
| `TestStreamServiceLogs_UntilDeadlineReturnsNil` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_until_deadline_returns_nil` |  |
| `TestStreamServiceLogs_ParentCancelKeepsItsError` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_parent_cancel_keeps_its_error` |  |
| `TestStreamServiceLogs_ErrorAtDeadlineIsNotEOF` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_error_at_deadline_is_not_eof` |  |
| `TestServiceLogAttributor_ResolvesOncePerTaskAndNode` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_log_attributor_resolves_once_per_task_and_node` |  |
| `TestServiceLogAttributor_Fallbacks` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_log_attributor_fallbacks` |  |
| `TestServiceLogAttributor_BadTaskCarriesNoSlot` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_log_attributor_bad_task_carries_no_slot` |  |
| `TestServiceLogAttributor_LookupFailureEndsStream` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_log_attributor_lookup_failure_ends_stream` |  |
| `TestServiceLineParser_JoinsPartials` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_joins_partials` |  |
| `TestServiceLineParser_OtherTaskAfterPartial` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_other_task_after_partial` |  |
| `TestServiceLineParser_OtherTaskOutsideUntil` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_other_task_outside_until` |  |
| `TestServiceLineParser_ApplicationTextMentioningTheKey` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_application_text_mentioning_the_key` |  |
| `TestServiceLineParser_TrailingTokenFailsClosed` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `service_line_parser_trailing_token_fails_closed` |  |
| `TestStreamServiceLogs_MultiplexedFailureEndsQuietStream` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_multiplexed_failure_ends_quiet_stream` |  |
| `TestStreamServiceLogs_LinesAtDeadlineStillAttributed` (`internal/dockerclient/servicelogs_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_lines_at_deadline_still_attributed` |  |
| `TestStreamServiceLogs_ThroughTheEngine` (`internal/dockerclient/servicelogs_daemon_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_through_the_engine` |  |
| `TestStreamServiceLogs_CancelledReturnsContextError` (`internal/dockerclient/streamend_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `stream_service_logs_cancelled_returns_context_error` |  |
| `TestWirePin_ServiceLogs` (`internal/dockerclient/wirepin_internal_test.go`) | `crates/runhold-docker/src/servicelogs_tests.rs` `wire_pin_service_logs` |  |
| `TestPruneCutoff_ZeroUntil_ReturnsZeroTime` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_cutoff_zero_until_returns_none` |  |
| `TestPruneCutoff_PositiveUntil_ReturnsPastTime` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_cutoff_positive_until_returns_past_time` |  |
| `TestTooRecent` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `too_recent_cases` |  |
| `TestPruneRealFilters_ProtectLabelAlwaysPresent` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_real_filters_protect_label_always_present` |  |
| `TestPruneRealFilters_UntilOmittedWhenNotIncluded` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_real_filters_until_omitted_when_not_included` |  |
| `TestBuildCacheFilters` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `build_cache_filters_cases` |  |
| `TestNetworkPassesStaticFilters` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `network_passes_static_filters_cases` |  |
| `TestNetworkPassesStaticFilters_TooRecentExcluded` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `network_passes_static_filters_too_recent_excluded` |  |
| `TestNetworkPassesStaticFilters_ProtectOverrideAllowsProtectedNetwork` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `network_passes_static_filters_protect_override_allows_protected_network` |  |
| `TestPruneRealFilters_OverrideDropsProtectFilter` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_real_filters_override_drops_protect_filter` |  |
| `TestPruneFilters_AreAddable` (`internal/dockerclient/prune_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_filters_are_addable` |  |
| `TestComputedPin_PruneRealRun` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `computed_pin_prune_real_run` |  |
| `TestComputedPin_PrunePlan` (`internal/dockerclient/computedpin_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `computed_pin_prune_plan` |  |
| `TestPrunePlan_SameFiguresInBothResponseShapes` (`internal/dockerclient/diskusageshape_internal_test.go`) | `crates/runhold-docker/src/prune_tests.rs` `prune_plan_same_figures_in_both_response_shapes` |  |
| `TestNetwork` (`internal/removal/removal_test.go`) | `crates/runhold-docker/src/removal.rs` `network_verdicts` |  |
| `TestVolume` (`internal/removal/removal_test.go`) | `crates/runhold-docker/src/removal.rs` `volume_verdicts` |  |
| `TestSwarmObject` (`internal/removal/removal_test.go`) | `crates/runhold-docker/src/removal.rs` `swarm_objects_are_eligible` |  |
| `TestWireAllowances_LeaveThePinsAlone` (`internal/dockerclient/wirepin_internal_test.go`) | (none) | the Rust pins hold moby v0.6.2's own requests, with no allowance to check (finding 62) |
| (none: the change rules) | `meta/tests/docker_boundary.rs` `the_docker_crate_calls_the_engine_only_through_its_client`, the raw-change and change-method rules with their negative controls in `the_client_call_rule_rejects_each_escape` |  |
| `TestBuildHelloReportsTheBuild` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/agent/tests.rs` `build_hello_reports_the_build` |  |
| `TestDockerEventPayload_ContainerEventCorrelatesService` (`internal/agent/collector/docker_events_test.go`) | `crates/runhold-agent/src/collector/events/tests.rs` `docker_event_payload_container_event_correlates_service` |  |
| `TestDockerEventPayload_DropsNonAllowlistedAttributes` (`internal/agent/collector/docker_events_test.go`) | `crates/runhold-agent/src/collector/events/tests.rs` `docker_event_payload_drops_non_allowlisted_attributes` |  |
| `TestDockerEventPayload_IgnoresUntrackedTypes` (`internal/agent/collector/docker_events_test.go`) | `crates/runhold-agent/src/collector/events/tests.rs` `docker_event_payload_ignores_untracked_types` |  |
| `TestDockerEventPayload_DropsExecActionsAndKeepsHealthStatus` (`internal/agent/collector/docker_events_test.go`) | `crates/runhold-agent/src/collector/events/tests.rs` `docker_event_payload_drops_exec_actions_and_keeps_health_status` |  |
| `TestDiskTelemetry_ReportsBothHalves` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_reports_both_halves` |  |
| `TestDiskTelemetry_UnreadableRootIsUnavailableNotEmpty` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_unreadable_root_is_unavailable_not_empty` |  |
| `TestDiskTelemetry_EngineFailureKeepsTheFilesystemReading` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_engine_failure_keeps_the_filesystem_reading` |  |
| `TestDiskTelemetry_NoRootDirTakesNoReading` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_no_root_dir_takes_no_reading` |  |
| `TestDiskUsage_NoSampleWhileDockerIsUnreachable` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_usage_no_sample_while_docker_is_unreachable` |  |
| `TestDiskTelemetry_VolumesOnTheirOwnCadence` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_volumes_on_their_own_cadence` |  |
| `TestDiskTelemetry_FailedVolumeMeasurementIsNotCarried` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_failed_volume_measurement_is_not_carried` |  |
| `TestDiskTelemetry_HeldFigureBelongsToOneEngine` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_held_figure_belongs_to_one_engine` |  |
| `TestDiskTelemetry_ZeroVolumeIntervalSkipsTheEngine` (`internal/agent/collector/telemetry_test.go`) | `crates/runhold-agent/src/collector/telemetry/tests.rs` `disk_telemetry_zero_volume_interval_skips_the_engine` |  |
| `TestRunSubscribesBeforeTheSnapshot` (`internal/agent/collector/run_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `run_subscribes_before_the_snapshot` |  |
| `TestRunHandlesAnEventRaisedDuringTheSnapshot` (`internal/agent/collector/run_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `run_handles_an_event_raised_during_the_snapshot` |  |
| `TestRunTakesTheFailurePathForAFailedSubscription` (`internal/agent/collector/run_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `run_takes_the_failure_path_for_a_failed_subscription` |  |
| `TestRunRetriesAFailedBaselineWithoutProcessingEvents` (`internal/agent/collector/run_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `run_retries_a_failed_baseline_without_processing_events` |  |
| `TestRunKeepsTheEventLoopThroughAFailedPeriodicSnapshot` (`internal/agent/collector/run_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `run_keeps_the_event_loop_through_a_failed_periodic_snapshot` |  |
| `TestBuildFollowsARoleChange` (`internal/agent/collector/identity_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `build_follows_a_role_change` |  |
| `TestContainersFollowANodeIDChange` (`internal/agent/collector/identity_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `containers_follow_a_node_id_change` |  |
| `TestBuildReadsTheIdentityOnce` (`internal/agent/collector/identity_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `build_reads_the_identity_once` |  |
| `TestNothingIsSentWhileTheProbeIsUnavailable` (`internal/agent/collector/identity_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `nothing_is_sent_while_the_probe_is_unavailable` |  |
| `TestIdentityUnderConcurrentCollections` (`internal/agent/collector/identity_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `identity_under_concurrent_collections` |  |
| `TestNetworkRemovalIsReportedAsAList` (`internal/agent/collector/network_update_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `network_removal_is_reported_as_a_list` |  |
| `TestNetworkListLeadership` (`internal/agent/collector/network_update_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `network_list_leadership` |  |
| `TestHandleEvent_ExecActionsSendNothing` (`internal/agent/collector/docker_events_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `handle_event_exec_actions_send_nothing` |  |
| `TestTriggerRefresh_NonBlocking` (`internal/agent/collector/collector_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `trigger_refresh_non_blocking` |  |
| `TestInventorySnapshot_SecretNoValue` (`internal/agent/collector/collector_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `inventory_snapshot_secret_no_value` |  |
| `TestInventorySnapshot_ConfigNoValue` (`internal/agent/collector/collector_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `inventory_snapshot_config_no_value` |  |
| `TestContainerInfoToRecord_CarriesTheRunState` (`internal/agent/collector/container_record_test.go`) | `crates/runhold-agent/src/collector/tests.rs` `container_info_to_record_carries_the_run_state` |  |
| `TestLoadAgent_Defaults` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_defaults` |  |
| `TestLoadAgent_TLSFromYAML` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_tls_from_yaml` |  |
| `TestLoadAgent_TLSSkipVerify` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_tls_skip_verify` |  |
| `TestLoadAgent_ComposeProjects` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_compose_projects` |  |
| `TestLoadAgent_DefaultsToNoComposeProjects` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_defaults_to_no_compose_projects` |  |
| `TestLoadAgent_RejectsUnusableComposeProjects` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_rejects_unusable_compose_projects` |  |
| `TestLoadAgent_HeartbeatIntervalDefault` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_heartbeat_interval_default` |  |
| `TestLoadAgent_HeartbeatIntervalFromYAML` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_heartbeat_interval_from_yaml` |  |
| `TestLoadAgent_HeartbeatIntervalBelowFloorRejected` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_heartbeat_interval_below_floor_rejected` |  |
| `TestLoadAgent_DiskIntervalDefault` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_disk_interval_default` |  |
| `TestLoadAgent_DiskIntervalZeroDisables` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_disk_interval_zero_disables` |  |
| `TestLoadAgent_DiskIntervalBelowFloorRejected` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_disk_interval_below_floor_rejected` |  |
| `TestLoadAgent_VolumeIntervalDefault` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_volume_interval_default` |  |
| `TestLoadAgent_VolumeInterval` (`internal/config/agent_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_volume_interval` |  |
| `TestLoadAgent_EnvComposeProjectKeyKeepsItsCase` (`internal/config/auth_test.go`) | `crates/runhold-agent/src/config/tests.rs` `load_agent_env_compose_project_key_keeps_its_case` |  |
| `TestEnroll_RetriesWhileTheControllerIsNotListening` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_retries_while_the_controller_is_not_listening` |  |
| `TestEnroll_RetriesWhenRateLimited` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_retries_when_rate_limited` |  |
| `TestEnroll_HonoursRetryAfter` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_honours_retry_after` |  |
| `TestEnroll_BackoffDoublesToItsCeiling` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_backoff_doubles_to_its_ceiling` |  |
| `TestEnroll_ControllerDecisionsAreFatal` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_controller_decisions_are_fatal` |  |
| `TestEnroll_ConnectionClosedWithoutAnAnswerIsFatal` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_connection_closed_without_an_answer_is_fatal` |  |
| `TestEnroll_ControllerThatNeverAnswersIsFatal` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_controller_that_never_answers_is_fatal` |  |
| `TestEnroll_CancelDuringBackoffReturnsPromptly` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_cancel_during_backoff_returns_promptly` |  |
| `TestClassifySendError_DialTimeoutRetries` (`cmd/agent/enroll_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `classify_send_error_dial_timeout_retries` |  |
| `TestEnroll_SucceedsWithConfiguredCA` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_succeeds_with_configured_ca` |  |
| `TestEnroll_FailsWithoutConfiguredCA` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/enroll/tests.rs` `enroll_fails_without_configured_ca` |  |
| `TestProbe_InitiallyUnavailable` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_initially_unavailable` |  |
| `TestProbe_Recheck_BecomesAvailable` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_recheck_becomes_available` |  |
| `TestProbe_Recheck_BecomesUnavailable` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_recheck_becomes_unavailable` |  |
| `TestProbe_OnChange_FiresOnTransition` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_on_change_fires_on_transition` |  |
| `TestProbe_WaitAvailable_ReturnImmediatelyWhenAvailable` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_wait_available_return_immediately_when_available` |  |
| `TestProbe_WaitAvailable_BlocksUntilAvailable` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_wait_available_blocks_until_available` |  |
| `TestProbe_WaitAvailable_RespectsCancelation` (`internal/agent/dockerhealth/probe_test.go`) | `crates/runhold-agent/src/health/tests.rs` `probe_wait_available_respects_cancelation` |  |
| `TestCurrentHello_UsesCurrentProbeSnapshot` (`internal/transport/agent/client_hello_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `current_hello_uses_current_probe_snapshot` |  |
| `TestHeartbeatEvery_UsesTheConfiguredIntervalAndFallsBackToTheDefault` (`internal/transport/agent/client_ping_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `heartbeat_every_uses_the_configured_interval_and_falls_back_to_the_default` |  |
| `TestCapabilityBudget_NeverDisplacesTheNextHeartbeat` (`internal/transport/agent/client_ping_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `capability_budget_never_displaces_the_next_heartbeat` |  |
| `TestHeartbeatLoop_ReportsCapabilityImmediatelyOnConnect` (`internal/transport/agent/client_capability_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `heartbeat_loop_reports_capability_immediately_on_connect` |  |
| `TestHeartbeatLoop_ASlowReporterDoesNotStopTheHeartbeat` (`internal/transport/agent/client_capability_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `heartbeat_loop_a_slow_reporter_does_not_stop_the_heartbeat` |  |
| `TestDeclarationsLoop_PublishesImmediatelyOnConnect` (`internal/transport/agent/client_declarations_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `declarations_loop_publishes_immediately_on_connect` |  |
| `TestDeclarationsLoop_RetriesSoonerWhileCoverageIsUnknown` (`internal/transport/agent/client_declarations_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `declarations_loop_retries_sooner_while_coverage_is_unknown` |  |
| `TestDeclarationsLoop_StopsWhenTheSessionIsGoing` (`internal/transport/agent/client_declarations_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `declarations_loop_stops_when_the_session_is_going` |  |
| `TestDeclarationsLoop_PublishesNothingWithoutAProducer` (`internal/transport/agent/client_declarations_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `declarations_loop_publishes_nothing_without_a_producer` |  |
| `TestHeartbeat_CarriesNothingUntilSomethingIsSampled` (`internal/transport/agent/client_telemetry_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `heartbeat_carries_nothing_until_something_is_sampled` |  |
| `TestTelemetryLoop_SamplesImmediatelyAndTheHeartbeatCarriesIt` (`internal/transport/agent/client_telemetry_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `telemetry_loop_samples_immediately_and_the_heartbeat_carries_it` |  |
| `TestTelemetryLoop_AReconnectDoesNotResample` (`internal/transport/agent/client_telemetry_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `telemetry_loop_a_reconnect_does_not_resample` |  |
| `TestTelemetryLoop_AStaleHeldSampleIsRefreshedOnConnect` (`internal/transport/agent/client_telemetry_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `telemetry_loop_a_stale_held_sample_is_refreshed_on_connect` |  |
| `TestSampleDisk_AFailedSampleKeepsThePreviousReading` (`internal/transport/agent/client_telemetry_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `sample_disk_a_failed_sample_keeps_the_previous_reading` |  |
| `TestTelemetryLoop_SamplesNothingWhenDisabled` (`internal/transport/agent/client_telemetry_test.go`) | `crates/runhold-agent/src/link/beat/tests.rs` `telemetry_loop_samples_nothing_when_disabled` |  |
| `TestHandlePing_AnswersWithPongEchoingTheSendTime` (`internal/transport/agent/client_ping_test.go`) | `crates/runhold-agent/src/link/tests.rs` `handle_ping_answers_with_pong_echoing_the_send_time` |  |
| `TestHandlePing_AnswersEvenWhenThePayloadIsUnreadable` (`internal/transport/agent/client_ping_test.go`) | `crates/runhold-agent/src/link/tests.rs` `handle_ping_answers_even_when_the_payload_is_unreadable` |  |
| `TestRingEvictsOldestPastItsBudget` (`internal/logger/ring_test.go`) | `crates/runhold-agent/src/logger/ring/tests.rs` `ring_evicts_oldest_past_its_budget` |  |
| `TestRingCapsALongLine` (`internal/logger/ring_test.go`) | `crates/runhold-agent/src/logger/ring/tests.rs` `ring_caps_a_long_line` |  |
| `TestSnapshotAndSubscribeLosesAndRepeatsNothing` (`internal/logger/ring_test.go`) | `crates/runhold-agent/src/logger/ring/tests.rs` `snapshot_and_subscribe_loses_and_repeats_nothing` |  |
| `TestSlowSubscriberIsDroppedNotWaitedFor` (`internal/logger/ring_test.go`) | `crates/runhold-agent/src/logger/ring/tests.rs` `slow_subscriber_is_dropped_not_waited_for` |  |
| `TestRingLimitsSubscribersAndReleasesOnCancel` (`internal/logger/ring_test.go`) | `crates/runhold-agent/src/logger/ring/tests.rs` `ring_limits_subscribers_and_releases_on_cancel` |  |
| `TestParseLevel` (`internal/logger/logger_test.go`) | `crates/runhold-agent/src/logger/tests.rs` `parse_level` |  |
| `TestTimeStripper_IncludeTime_ReturnsNil` (`internal/logger/logger_test.go`) | `crates/runhold-agent/src/logger/tests.rs` `time_stripper_include_time_returns_nil` |  |
| `TestTimeStripper_ExcludeTime_DropsTimeKey` (`internal/logger/logger_test.go`) | `crates/runhold-agent/src/logger/tests.rs` `time_stripper_exclude_time_drops_time_key` |  |
| `TestTimeStripper_ExcludeTime_PassesOtherAttrs` (`internal/logger/logger_test.go`) | `crates/runhold-agent/src/logger/tests.rs` `time_stripper_exclude_time_passes_other_attrs` |  |
| `TestRedactedOutputReachesStdoutAndRing` (`internal/logger/ring_test.go`) | `crates/runhold-agent/src/logger/tests.rs` `redacted_output_reaches_stdout_and_ring` |  |
| `TestBuildTLSConfig_NoCA_NoSkipVerify` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/tls/tests.rs` `build_tls_config_no_ca_no_skip_verify` |  |
| `TestBuildTLSConfig_ValidCA` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/tls/tests.rs` `build_tls_config_valid_ca` |  |
| `TestBuildTLSConfig_InvalidCAPath` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/tls/tests.rs` `build_tls_config_invalid_ca_path` |  |
| `TestBuildTLSConfig_MalformedPEM` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/tls/tests.rs` `build_tls_config_malformed_pem` |  |
| `TestBuildTLSConfig_SkipVerifyAndCA` (`cmd/agent/main_test.go`) | `crates/runhold-agent/src/tls/tests.rs` `build_tls_config_skip_verify_and_ca` |  |
| `TestPlainHandler_BasicLine` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_WithAttr` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_QuotedValue` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_LevelVariants` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_Enabled` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_WithGroup` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_WithAttrs` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_WithAttrs_Empty_ReturnsSelf` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_WithGroup_EmptyName_ReturnsSelf` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_OriginalUnmutatedByWithAttrs` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_GroupAttr` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestPlainHandler_IncludeTime` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestLevelToUpper` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestQualify_NoGroups` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestQualify_WithGroups` (`internal/logger/plain_handler_test.go`) | (none) | the `plain` format is dropped (difference 1) |
| `TestStartPprofDoesNothingWhenTheAddressIsUnset` (`cmd/agent/pprof_debug_test.go`) | (none) | pprof is removed (difference 8) |
| `TestStartPprofRefusesANonLoopbackAddress` (`cmd/agent/pprof_debug_test.go`) | (none) | pprof is removed (difference 8) |
| `TestExecute_ContainerRestart_Success` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_container_restart_success` |  |
| `TestExecute` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_changes_succeed` |  |
| `TestExecute_InventoryRefresh_CallsTrigger` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_inventory_refresh_calls_trigger` |  |
| `TestExecute_DockerFailure_ReturnsFailure` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_docker_failure_returns_failure` |  |
| `TestExecute_InspectContainer_Success` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_inspect_container_success` |  |
| `TestExecute_InspectNode_AnswersWithTheEngine` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_inspect_node_answers_with_the_engine` |  |
| `TestExecute_InspectNode_TooLarge` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_inspect_node_too_large` |  |
| `TestExecute_InspectService_TooLarge` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_inspect_service_too_large` |  |
| `TestExecute_ResourceInspects_ReachTheirOwnReader` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_resource_inspects_reach_their_own_reader` |  |
| `TestExecute_UnknownAction_ReturnsFailure` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_unknown_action_returns_failure` |  |
| `TestExecute_NodePrune_Success_RealRun_ComputesPlanFirst` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_node_prune_success_real_run_computes_plan_first` |  |
| `TestExecute_NodePrune_DryRun_NeverComputesASeparatePlan` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_node_prune_dry_run_never_computes_a_separate_plan` |  |
| `TestExecute_NodePrune_RealRun_PlanFailure_ReturnsFailureBeforeExecuting` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_node_prune_real_run_plan_failure_returns_failure_before_executing` |  |
| `TestExecute_NodePrune_InvalidParam_ReturnsFailure` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_node_prune_invalid_param_returns_failure` |  |
| `TestExecute_NodePrune_DockerFailure_ReturnsFailure` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_node_prune_docker_failure_returns_failure` |  |
| `TestExecute_ContainerStats_ParsesIDListAndReturnsSamples` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_container_stats_parses_id_list_and_returns_samples` |  |
| `TestExecute_ContainerStats_DoesNotBlockOtherActions` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `execute_container_stats_does_not_block_other_actions` |  |
| `TestExecutor_ResourceRemovals_DispatchToTheMatchingOperation` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `executor_resource_removals_dispatch_to_the_matching_operation` |  |
| `TestExecutor_ResourceRemoval_UnsupportedIsItsOwnErrorCode` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `executor_resource_removal_unsupported_is_its_own_error_code` |  |
| `TestExecutor_ServiceUpdate_UnsupportedIsItsOwnErrorCode` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `executor_service_update_unsupported_is_its_own_error_code` |  |
| `TestExecutor_ResourceRemoval_DaemonRefusalIsAFailure` (`internal/agent/executor/executor_test.go`) | `crates/runhold-agent/src/executor/tests.rs` `executor_resource_removal_daemon_refusal_is_a_failure` |  |
| `TestManager_Stop_SendsStoppedEnd` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_stop_sends_stopped_end` |  |
| `TestManager_NaturalEnd_SendsEOFEnd` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_natural_end_sends_eof_end` |  |
| `TestManager_StreamError_SendsErrorEnd` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_stream_error_sends_error_end` |  |
| `TestManager_StopAll_CancelsAllStreams` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_stop_all_cancels_all_streams` |  |
| `TestManager_UnsupportedDriver_EndsWithoutStreaming` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_unsupported_driver_ends_without_streaming` |  |
| `TestManager_Stop_Noop_UnknownStream` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_stop_noop_unknown_stream` |  |
| `TestManager_Service_NaturalEndIsEOF` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_natural_end_is_eof` |  |
| `TestManager_Service_UntilDeadlineIsEOF` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_until_deadline_is_eof` |  |
| `TestManager_Service_StreamErrorIsError` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_stream_error_is_error` |  |
| `TestManager_Service_StopIsStopped` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_stop_is_stopped` |  |
| `TestManager_Service_UnreadableDriverBeforeStream` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_unreadable_driver_before_stream` |  |
| `TestManager_Service_UnreadableDriverMidStream` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_unreadable_driver_mid_stream` |  |
| `TestManager_Service_NoContainerSpec` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_no_container_spec` |  |
| `TestManager_Service_TargetLookupFailureIsError` (`internal/agent/logstream/logstream_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `manager_service_target_lookup_failure_is_error` |  |
| `TestStartAgentLogs_SnapshotThenEOF` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_snapshot_then_eof` |  |
| `TestStartAgentLogs_FollowsUntilStoppedAndReleases` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_follows_until_stopped_and_releases` |  |
| `TestStartAgentLogs_StopAllEndsEveryStreamOnDisconnect` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_stop_all_ends_every_stream_on_disconnect` |  |
| `TestStartAgentLogs_SlowReaderEndsWithOverflow` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_slow_reader_ends_with_overflow` |  |
| `TestStartAgentLogs_RefusesPastTheRingsReaderCap` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_refuses_past_the_rings_reader_cap` |  |
| `TestStartAgentLogs_SplitsALargeSnapshot` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_splits_a_large_snapshot` |  |
| `TestStartAgentLogs_StopFreesTheReaderSlotAtOnce` (`internal/agent/logstream/agentlogs_test.go`) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_stop_frees_the_reader_slot_at_once` |  |
| `TestManager_ProbesCandidatesInOrder_PicksFirstWorking` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_probes_candidates_in_order_picks_first_working` |  |
| `TestManager_ExitCodeClassification_TriesNextCandidate` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_exit_code_classification_tries_next_candidate` |  |
| `TestManager_AllCandidatesFail_SendsShellNotFound` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_all_candidates_fail_sends_shell_not_found` |  |
| `TestManager_StartFailuresThatAreNotAMissingShell` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_start_failures_that_are_not_a_missing_shell` |  |
| `TestManager_ShellProbeTrace` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_shell_probe_trace` |  |
| `TestManager_CustomCommand_NoFallback` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_custom_command_no_fallback` |  |
| `TestManager_CustomCommand_WithArgs_Succeeds` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_custom_command_with_args_succeeds` |  |
| `TestManager_NaturalEOF_SendsExitCode` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_natural_eof_sends_exit_code` |  |
| `TestManager_Output_ForwardsChunksInOrder` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_output_forwards_chunks_in_order` |  |
| `TestManager_Output_SplitsAtChunkSize` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_output_splits_at_chunk_size` |  |
| `TestManager_Input_WritesToStream` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_input_writes_to_stream` |  |
| `TestManager_Start_AppliesStartSizeOnceRunning` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_start_applies_start_size_once_running` |  |
| `TestManager_Resize_DuringNegotiationWinsOverStartSize` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_resize_during_negotiation_wins_over_start_size` |  |
| `TestManager_Start_NoStartSizeForFailedCandidate` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_start_no_start_size_for_failed_candidate` |  |
| `TestManager_Resize_CallsRunnerWithExecID` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_resize_calls_runner_with_exec_id` |  |
| `TestManager_StopAll_EndsAllSessions` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_stop_all_ends_all_sessions` |  |
| `TestManager_Stop_Noop_UnknownSession` (`internal/agent/termsession/termsession_test.go`) | `crates/runhold-agent/src/terminal/tests.rs` `manager_stop_noop_unknown_session` |  |
| `TestManager_Stop_ShellExitsOnEndOfTransmission` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_shell_exits_on_end_of_transmission` |  |
| `TestManager_Stop_AfterTheSessionOutlivedTheBudget` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_after_the_session_outlived_the_budget` |  |
| `TestManager_Stop_FinalInspectAfterTheDeadline` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_final_inspect_after_the_deadline` |  |
| `TestManager_Stop_SignalsAShellThatIgnoresEndOfTransmission` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_signals_a_shell_that_ignores_end_of_transmission` |  |
| `TestManager_Stop_ImageWithNoSh` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_image_with_no_sh` |  |
| `TestManager_Stop_FinalInspectFails` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_final_inspect_fails` |  |
| `TestManager_Stop_TeardownDeadlineExpires` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_teardown_deadline_expires` |  |
| `TestManager_Stop_BeforeTheExecExists` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_before_the_exec_exists` |  |
| `TestManager_Stop_WhileTheExecIsCreated` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_while_the_exec_is_created` |  |
| `TestManager_Stop_IsIdempotent` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_is_idempotent` |  |
| `TestManager_Stop_ReturnsWithoutWaitingOnDocker` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_stop_returns_without_waiting_on_docker` |  |
| `TestManager_End_IsSentOnceAfterTheFinalInspect` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_end_is_sent_once_after_the_final_inspect` |  |
| `TestManager_Wait_LetsTeardownsFinish` (`internal/agent/termsession/teardown_test.go`) | `crates/runhold-agent/src/terminal/tests/teardown.rs` `manager_wait_lets_teardowns_finish` |  |
| `TestHandleServiceLogsStart_StartsTheServiceStream` (`internal/transport/agent/client_logs_test.go`) | `crates/runhold-agent/src/link/routes/tests.rs` `handle_service_logs_start_starts_the_service_stream` |  |
| `TestHandleServiceLogsStart_NoUntilIsUnbounded` (`internal/transport/agent/client_logs_test.go`) | `crates/runhold-agent/src/link/routes/tests.rs` `handle_service_logs_start_no_until_is_unbounded` |  |
| `TestHandleServiceLogsStart_RefusesAnUnreadableUntil` (`internal/transport/agent/client_logs_test.go`) | `crates/runhold-agent/src/link/routes/tests.rs` `handle_service_logs_start_refuses_an_unreadable_until` |  |
| (none: decision 4: one change at a time) | `crates/runhold-agent/src/executor/tests.rs` `execute_changes_take_the_executor_mutex` |  |
| (none: an agent that keeps no log) | `crates/runhold-agent/src/logstream/tests.rs` `start_agent_logs_without_a_ring_refuses` |  |
| (none: a custom command, and an empty start) | `crates/runhold-agent/src/terminal/tests.rs` `manager_custom_command_and_empty_start_ends` |  |
| (none: the link's refusals of a malformed start) | `crates/runhold-agent/src/link/routes/tests.rs` `malformed_starts_are_refused` |  |
| (none: the link serves only its own actions) | `crates/runhold-agent/src/link/routes/tests.rs` `other_actions_are_the_executors` |  |
| (none: `time.ParseDuration` against a Go run) | `crates/runhold-protocol/src/go_text/parse/tests.rs` `durations_parse_as_go` |  |
| (none: `strconv.ParseBool` against a Go run) | `crates/runhold-protocol/src/go_text/parse/tests.rs` `booleans_parse_as_go` |  |
| (none: the session) | `crates/runhold-agent/src/link/tests.rs` `a_session_starts_with_the_hello_then_a_heartbeat`, `a_session_answers_pings_and_actions_with_the_request_id`, against a fake controller |  |
| (none: finished action requests are reaped) | `crates/runhold-agent/src/link/tests.rs` `finished_action_requests_do_not_accumulate` |  |
| (none: decision 6) | `testenv/src/launcher/tests.rs` `the_config_flag_follows_the_implementation` |  |

## Milestone status

| Run | Repository | Scope | Status |
| --- | --- | --- | --- |
| M0 | runhold | Spec first and the port record (docs) | done |
| M1a | rust-common | `config-layer`; docker-client `exec`, `logs`, `stats`, `raw-spec`; tag v1.2.0 | done, released as rust-common `v1.2.0` |
| M1b | make-common | `rust-release.mk` and `image.mk`; tag | done, released as make-common `v1.14.0` (`v1.14.1` fixes `rust-dist`'s copy source and refuses an empty `DOCKER_TARGETS`) |
| M2 | runhold | Workspace beside Go, and the black-box harness | done (rust-common `v1.3.0`; findings 40, 42, 43 and 44 open for the maintainer; 41 done by the maintainer) |
| M3 | runhold | Protocol and agent, the Rust agent against the Go controller | in progress (phases 0 to 5 done; rust-common `v1.5.0`) |
| M4 | runhold | Controller core | not started |
| M5 | runhold | Controller domains | not started |
| M6 | runhold | Integration completeness, images, CI and release | not started |
| M7 | runhold | Cutover and cleanup | not started |
| Follow-ups | each sibling | [Follow-ups for sibling repositories](#follow-ups-for-sibling-repositories) | not started |

## Follow-ups for sibling repositories

Each becomes a task in that repository after the milestone that introduces it.

- **Shared crates and make files:**
  - BitGauge moves to rust-common `config-layer` and deletes its local raw/load/report code. SDA
    and awtrix are evaluated (their YAML loaders differ: strict two-pass, `serde_yaml_ng`).
  - BitGauge, SDA and SSE move to make-common `rust-release.mk` and `image.mk`.
  - Siblings that hand-roll exec, logs or stats adopt the new docker-client features.
  - Siblings that use bollard's `start_exec` or `logs` for TTY output move to docker-client's
    (finding 24); docker-client's own `attach` still reads through bollard's guess and moves to
    the explicit framing too (swarm-rootless-docker and swarm-device-access use it).
  - Evaluate moving the DinD Swarm helper, now in SSE and Runhold, to rust-common `testenv-core`
    (finding 9).
  - rust-common `testenv-core`'s `TestHandle` gains a per-test temporary directory removed at
    cleanup (Go's `t.TempDir`); Runhold's suite keeps a `tempfile::TempDir` alive in each
    process's cleanup until then.
  - SSE and SDA adopt rust-common `v1.3.0`'s keep-aware sweep (`HostSweep::sweep_keeping`,
    `SweepRules::decide_kept`) for their `*_KEEP_ON_FAILURE` runs, which a later run's sweep
    removes today once stale.
  - rust-common pins serde-saphyr and granit-parser at `=2.0.0`, or adapts config-layer's boolean
    rules to 2.1 (finding 68); Runhold then drops its `--precise` lock.
  - make-common gains a `rust-deny-shipped` target driven by a `RUST_DENY_SHIPPED` list of
    `<manifest>:<config>` pairs, which Runhold adopts with its four entries and BitGauge with its
    one `deny-shipped.toml`.
- **New conventions to spread:**
  - The clippy bans new to Runhold (process spawn, and the wall-clock jiff `Zoned::now` wherever a
    sibling lacks it) go to BitGauge, SDA, SSE and awtrix where they apply.
  - The per-binary `deny-shipped-*.toml` and virtual-workspace layout are recorded in SDA's record
    template (Runhold's own `rust-port-conventions.md` gets them in M7 phase 2).
  - The route-table + OpenAPI 3.1 `jsonschema` parity pattern goes to BitGauge's `api/`.
- **After the port, the maintainer:**
  - copies `.agents/skills/rust-port-go/` back over `~/.claude/skills/rust-port-go/` and removes
    the repo copy;
  - updates the memories `verify-in-clean-worktree`, `commit-directly-to-main` and
    `audit-hook-skip-braces` for the Rust toolchain.
