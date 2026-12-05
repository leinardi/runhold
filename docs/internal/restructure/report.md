# Documentation Restructure Report

Stage 1 of the documentation rework: `docs/` becomes a published set plus an unpublished
`docs/internal/`. The plan is [`plan.toml`](plan.toml). Status: **done.** Plan 1 and plan 2
approved by the owner and applied; all 105 mappings reviewed by the owner; `plan verify` passes
for each plan but for the other plan's reviewed GitHub URL losses (Verification, below).

## Baselines

- Base commit: `834fc90dac05f22d254cd4986241493bf7f4d92a` (`origin/main`, fetched 2026-12-05), on a
  clean tree, branch `docs/restructure`.
- `blocks.json`: the content baseline of every Markdown file (`docstool inventory --blocks`).
- `urls.json`: source-derived, because the repository has no site yet. URL preservation can only be
  **partially verified**: GitHub paths and heading anchors are covered, built routes are not.
- `docstool check --site-planned` on the old tree: 22 links would leave `docs/` once it is
  published (to `../../api/openapi.yaml`, `../.github/workflows/`, `../scripts/` and the like);
  they are fixed in stage 2, when the site exists.

## Classification

Published means on the stage 2 site. "Excluded" means the file stays where it is, because code,
tests or skills cite its path or headings, but `exclude_docs` keeps it off the site.

| Path | Class | Lifecycle | Cited by | Outcome |
| --- | --- | --- | --- | --- |
| `features/` core: README, product, principles, environments, architecture, security, object-model, observability/, runtime-actions, images, maintenance, notifications, configuration, labels, edge-cases, data-model, wire-protocol, deployment-example | published | living | code, tests and skills, by path, heading and section number | stays, paths and numbering frozen |
| `features/ui/` | excluded (d1) | living | web/src, skills (UI spec) | stays |
| `features/technical-stack/` | excluded (d1) | living | skills, AGENTS.md | stays; gains `rust.md` |
| `features/roadmap.md` | excluded (d4) | finished milestones plus open items | 11 spec pages | stays |
| `README.md` (docs index) | internal | index | pre-commit, markdownlint and prettier configs, `design-import.mjs`, design skills, README | Design export to `internal/design-export.md`, the rest to `internal/README.md` |
| `release.md` | internal | living runbook | workflows (messages too), dependabot, trivyignore, `release-images.sh`, a meta-test, AGENTS.md, CONTRIBUTING, SECURITY, skills | `internal/release.md` |
| `rust-port.md` | mixed (d2) | living and record | ~65 code, config, Dockerfile, workflow and test lines; two meta-tests read its tables; `make rust-pin-bump` rewrites its pin line | living sections to `features/technical-stack/rust.md`; the record to `internal/history/rust-port.md` |
| `engineering/README.md` | internal | index | none outside docs | merged into `internal/README.md` by hand; archived by a follow-up plan |
| `engineering/demo-parity.md`, `health-audit.md`, `health-audits/`, `going-public.md` | internal | living runbooks and checklists | web/parity, `.parity-baseline`, `idle-measure`, `release.yaml`, skills | `internal/` |
| `engineering/design-system-upstream.md`, the three `*-detail-component-map.md` | internal | living notes | design skills; 785 `.parity-baseline` reasons name it by file name | `internal/notes/` |
| `engineering/design-export-audit.md`, `rust-port-conventions.md` | internal | record | none outside docs | `internal/history/`, with a status line |
| `engineering/qa/*` (6 rounds), `idle-cost-audit.md` | internal | record | the qa-round skill (directory) | `internal/qa/` |
| `design_system/` | excluded | pinned snapshot | `SOURCE.json`, the design snapshot hook | frozen, never edited |
| `images/dashboard.png` | published asset | living | README | stays |

## New Layout

```text
docs/
  index.md                    landing page (stage 2)
  getting-started.md          new, from the code and the deployment example (d3, G8)
  features/                   the spec, in place; ui/, technical-stack/ and roadmap.md off the site
    technical-stack/rust.md   the living half of rust-port.md
  design_system/              off the site
  images/
  internal/
    README.md                 the internal index (docs/README.md and engineering/README.md)
    design-export.md          from docs/README.md, Design export
    release.md  demo-parity.md  health-audit.md  going-public.md  health-audits/
    notes/                    design-system-upstream.md and the three component maps
    history/                  rust-port.md, rust-port-conventions.md, design-export-audit.md
    qa/                       6 QA rounds and the idle-cost audit
    restructure/              this record
```

## Owner Decisions

Recorded as `[[decision]]` entries d1 to d5 in the plan.

- **d1 (G2):** publish the `features/` core. `features/ui/` and `features/technical-stack/`
  cannot move (frozen by code citations), so stage 2 excludes them with `exclude_docs`. Published
  pages that link to them get GitHub URLs.
- **d2 (G3, G10):** split `rust-port.md` as in bitgauge. Workspace layout, Crates (with the
  `rust-pin-current` line), Lint boundary, Intended differences from Go, Reuse policy and Reuse
  ledger go to `features/technical-stack/rust.md`. Design decisions, Go fixtures, Action coverage,
  Integration completeness, Cleanup ledger, Findings, API map, Test map, Milestone status, Idle
  baseline and Follow-ups stay in the record, archived to `internal/history/rust-port.md`. Each code
  citation goes to the file that now holds what it cites:
  - to `rust.md`: lint boundary, workspace layout, crates and "difference N" citations,
    `RUST_PIN_DOCS` and `meta/tests/deny_shipped.rs`, which reads the layout table;
  - to the history file: "M<n> decision/phase", "finding N", "decision N" and the integration
    completeness table that `meta/tests/integration_completeness.rs` reads.
- **d3 (G8):** add a Getting started page and nothing else. `release.md` moves to internal.
- **d4 (G2):** `features/roadmap.md` keeps its path, off the site.
- **d5 (G7, G10):** every path citation in code, tests, CI, configs and skills is rewritten by a
  `[[reference]]` edit (98 citations plus 12 directory and prose mentions). Records keep their
  text. The 785 `.parity-baseline` reasons keep `design-system-upstream.md`: the harness wrote
  them, and the bare file name survives the move. `.parity-baseline` line 6 and
  `web/parity/baseline.ts:38`, which writes it, change identically.

## What Apply Does, and What Follows by Hand

`plan apply` (dry run: 132 operations) moves or archives 22 files, splits two
(`rust-port.md` six times, `docs/README.md` once), and edits 49 files outside `docs/`: 10
skills, AGENTS.md, README, CONTRIBUTING, SECURITY, `testenv/fixtures/README.md`,
`web/src/demo/README.md` (links), and the `[[reference]]` line edits in workflows, tomls, the
Makefile, `.mk/`, the Dockerfiles, scripts, Rust and TypeScript.

After apply, by hand, each change recorded in `mappings.toml` for the owner's review:

1. Give `rust.md` a title and introduction ("Rust implementation"). Rewrite the
   `rust-port.md` introduction so it points at `rust.md` for the living sections.
2. Merge `engineering/README.md` into `internal/README.md` and rewrite it as the internal index,
   with a line on why the tree is not published.
3. Write `getting-started.md` with every command and claim from the code.
4. Rewrap the 26 Markdown lines and the 49 comment lines that apply pushes past 100 columns. The
   `echo` in `scripts/release-images.sh:116` stays on one line.
5. Fix the one link label that spells an old path (`design-system-guard/SKILL.md:59`), and the
   AGENTS.md "port's record" bullet, which now names two files.
6. Correct the claims below that the code contradicts. Each rewording goes in `mappings.toml`
   (the owner chooses which, at the mappings review).

## Pre-existing Broken Citations (inventory)

| # | Citation | Problem |
| --- | --- | --- |
| 1 | `crates/runhold-controller/src/maintenance/runner/bookkeeping.rs:240` | cites `data-model.md` section 10.11, which does not exist |
| 2 | `web/src/components/FilterSheet.vue:22` | cites `ui/viewports.md` "Filters move into a bottom sheet", no such heading |
| 3 | `docs/features/configuration.md:421` | cites `labels.md` "ignore for update and image checks", no such heading |
| 4 | `docs/rust-port.md:831` | cites `observability/nodes.md` "the `disk_interval` paragraph", no such heading |
| 5 | `docs/design_system/docs/components/layout.md:175` | links `#dangerous-action-preflight`, absent (the snapshot is never edited here) |

They are reported, not fixed: fixing 1 and 2 edits code (G10), and 5 lives in the frozen snapshot.

## Claims the Code Contradicts

Found by six read-only audits of the pages to publish against the code (each claim opened on
both sides) and by `docstool drift --scope docs --paths --leads`. Rows marked "Checked" were
reopened by hand. Nothing here is fixed yet: the owner chooses at the mappings review.

| # | Claim | Code | Status |
| --- | --- | --- | --- |
| 1 | `architecture.md:97`, `:15`: the agent channel is "REST/ConnectRPC over HTTPS with mTLS or token auth" | token only, over a WebSocket (`hub/connect.rs:116`, `runhold-agent/src/link/socket.rs`); `decisions.md:26` says no ConnectRPC, `:57` no mTLS | Checked |
| 2 | `architecture.md:151-162`: the controller can run swarm reads and service mutations "constrained to manager nodes" | the controller links no Docker SDK (`deny-shipped-controller.toml:41-43`); only agents reach Docker | Confirmed |
| 3 | `security.md:141-163`, `:42`: an OIDC config sample (`auth.mode: oidc`, `auth.oidc.*`, `auth.local_admin.enabled`) and OIDC requirements | `AuthMode` is `none`, `reverse_proxy`, `local_admin`, `api_tokens` (`config/sections.rs:74-83`); no `auth.oidc.*` key (`config/decode/keys.rs`), so the sample does not load | Confirmed |
| 4 | `deployment-example.md:35`, `:65`: secret `runhold_oidc_client_secret`, "required if auth.oidc.enabled" | no `auth.oidc` key; setting it stops the controller as an unknown key | Confirmed |
| 5 | `object-model.md:54-61`: operation types `container_restart`, `node_prune`, `terminal_session`, ... | actions are dotted (`container.restart`, `node.prune`, `service.image_digest_refresh`; `wire/mod.rs:155-180`); terminals audit as `terminal.start`, `terminal.attach`, ... (`audit.rs:202-206`). The page says "Example" | Checked |
| 6 | `configuration.md:272`: ports set by `server.port`, `agent.port` | the key is `server.addr` (default `:8080`); the agent has no listen key (`config/decode/keys.rs`, `runhold-agent/src/config/decode.rs`) | Checked |
| 7 | `configuration.md:270`, `deployment-example.md:10`, `:277`: the agent listens on 8090 | the agent listens on nothing; it dials `GET /api/agents/connect` (`http/router/table.rs:152`) | Checked |
| 8 | `labels.md:134`: scheduled digest refresh never overrides `runhold.prune.protect=true` | only remove and prune read the label (`api/services/actions.rs:116`, `api/containers/actions.rs:94`, `runhold-docker/src/prune.rs:269`) | Likely |
| 9 | `maintenance.md:391-396`: CLI `runhold job run ...`, `runhold prune plan node-1` | no `runhold` binary; `controller` takes `--config` and `--version` (`cli.rs`); prune plan is `POST /api/nodes/{id}/prune/plan` | Checked |
| 10 | `maintenance.md:305`, `:319`, `:386`: user-named jobs (`nightly-image-refresh`, `weekly-prune`) | job names are fixed: `digest-refresh`, `image-scan`, `prune` (`maintenance/model.rs:106-110`) | Confirmed |
| 11 | `maintenance.md:438`: never two prune jobs on the same node at once | the lock is per job type, cluster-wide (`maintenance/lock.rs:49,70-77`); §10.6.1 itself says so | Confirmed |
| 12 | `maintenance.md:163`: a pinned image reads `skipped: pinned` | a digest-only pin reads `skipped: pinned digest` (`runner/evaluate.rs:280`) | Likely |
| 13 | `images.md:311`: migration `013_image_checks.sql` | migrations are `0001_baseline.sql` to `0003`; the column is in `0001_baseline.sql:164,172` | Checked |
| 14 | `edge-cases.md:89`: the backoff rule holds "once the store is database-backed" | it is: `DbBackoffStore` (`controller/images.rs:71`) | Confirmed |
| 15 | `observability/dashboard.md:12-15`: strip of nodes by state, services, running containers, environments | Nodes, Workloads, Containers running/total, Agents online/total (`InventoryStrip.vue:47-74`); `ui/dashboard.md` agrees with the code | Checked |
| 16 | `observability/dashboard.md:38`: "Recent Docker events" | Recent Activity is audit events only (`DashboardPage.vue:80`) | Likely |
| 17 | `observability/services.md:111`: a `manual-runtime-action` badge | no such badge anywhere (`api/openapi.yaml:456`, `ConditionBadge.vue`) | Confirmed |
| 18 | `observability/services.md:102-114`: containers expose `image-digest-drift`, `rollback-detected` | containers get `orphaned-compose-container` and `agent-offline` only (`api/containers/flags.rs:104-119`) | Likely |
| 19 | `observability/terminal.md:105`: the 4 s teardown sits inside a 5 s controller wait | the controller waits 10 s (`terminal.rs:88-91`); the agent end can take 5 s | Confirmed |
| 20 | `observability/terminal.md:100`: the hangup exec runs only if the shell still runs | it always runs after the EOT grace (`terminal/teardown.rs:160-215`) | Confirmed |
| 21 | `wire-protocol.md:1156-1164`: reconnect waits 1, 2, 4, 8, then 60 s, with ±10% jitter | doubling 1 to 60 s (16 s and 32 s included), no jitter (`runhold-agent/src/link.rs:205-221`) | Checked |
| 22 | `wire-protocol.md:377`: heartbeat example `"report": {"version": 2}` | `AGENT_REPORT_VERSION = 1` (`wire/messages.rs:32`); the page says 1 at `:400` | Confirmed |
| 23 | `wire-protocol.md:260-264`: the `action` list | also `inspect.network`, `inspect.volume`, `inspect.config`, `inspect.secret`, `compose.image_digest_refresh` (`wire/mod.rs:115-165`) | Confirmed |
| 24 | `wire-protocol.md:344`: `hello` has no node ID | `selfNodeId` and `version` exist (`wire/messages.rs:57-68`) | Likely |
| 25 | `data-model.md:5`: every table has an `INTEGER PRIMARY KEY` | `agents`, `agent_telemetry`, `image_tag_lists` and others use TEXT or composite keys (`0001_baseline.sql`) | Checked |
| 26 | `data-model.md:37-47`: `agents.id`, `agents.node_id`, nullable `swarm_role`, `status` default `online` | PK `agent_id`; no `id` or `node_id`; `swarm_role` NOT NULL default `none`; `status` default `offline` (`0001_baseline.sql:43-55`) | Checked |
| 27 | `data-model.md:223-412`: column names and nullability (`services.stack_name`, `tasks.image`, `containers.task_id`/`service_id`, `volumes.mount_point`, NOT NULL `agent_id`s, an index on `services(name)`) | `stack`, `image_ref`, `swarm_task_id`/`swarm_service_id`, `mountpoint`, nullable with `ON DELETE SET NULL`, no `services(name)` index (`0001_baseline.sql`) | Confirmed |
| 28 | `data-model.md:86`: Prometheus config in "Configuration section 13.7" | §13.7 is Secrets (`configuration.md:555`) | Confirmed |
| 29 | `data-model.md:839-843`, `:1045`: revocation releases the binding or removes the agent (`ON DELETE CASCADE`) | `revoke_agent` only sets `revoked_at` and a dead token hash (`db/repo/agents.rs:331-357`); the binding goes only by the 30-minute offline handoff | Confirmed |
| 30 | `data-model.md:732`, `:771`: the manager-only kinds ("four") and the prune verdict premise | five kinds on a manager (`collector/updates.rs`); a network list also sets `decide` (`hub/authority.rs`) | Likely |

`docstool drift` leads dismissed (51 on the publish set): the `RUNHOLD_*` variables map to config
keys that exist, through the `__` prefix mapping (`config/decode/keys.rs`);
`RUNHOLD_REGISTRIES__0__HOST` and `RUNHOLD_CONTROLLER_URL` are the pages' own examples of
refused names; `CRON_TZ` is documented as refused (`config/validate/cron.rs:152`);
`COMPOSE_FILE`, `COMPOSE_PROFILES` and `DOCKER_CONFIG` are documented correctly
(`compose/cli/exec.rs:391-415`, `agent.rs:305`); `RUNHOLD_TERM_SESSION` is the agent's exec
marker (`terminal.rs:49`); `RUNHOLD_DEBUG_ENDPOINTS` is a known non-config variable
(`config.rs:74`); `--log-opt` is Docker's flag; the missing paths are partial paths of files
that exist (`api/agents.rs`, `hub/*.rs`, `image/check/*.rs`), label names or IANA zones.

## Plan 2

[`plan-2.toml`](plan-2.toml) archives `docs/engineering/README.md`, merged into
`docs/internal/README.md` by plan 1, to `docs/internal/history/engineering-README.md` (d6). It is
archived, not deleted: the merge reworded the rows and left out the intro, so the file is not an
exact duplicate. Its one mapping, the lost GitHub URL, is in `mappings-2.toml`.

## Edits Beyond the Plan

Made by hand after apply and covered by the reviewed mappings, or whitespace only:

- 24 of the 30 contradicted claims corrected (rows 1-7, 9-11, 13-15, 17, 19-23, 25-29); the six
  rows marked Likely (8, 12, 16, 18, 24, 30) are reported, not changed.
- `rust.md` titled "Rust Implementation" with an introduction and listed in the technical-stack
  index; `internal/README.md` rewritten as the internal index; `getting-started.md` written from
  the code (one `TODO(verify)`: the repository ships no tool that makes the bcrypt hash for
  `auth.local_admin.password_file`).
- `crates/runhold-controller/src/inventory.rs:21` re-pointed to `rust.md`: its section name
  ("Workspace layout") sits on the next line, so the plan's line-based routing sent it to the
  record.
- 67 paragraphs and comment blocks rewrapped where the longer paths overflowed 100 columns.

## Further Findings

Found while correcting, not changed:

- `data-model.md:95` says a revoked agent's telemetry goes with the agent; revocation keeps the
  row (`db/repo/agents.rs:331-357`), so the telemetry stays. `tasks.agent_id`,
  `services.agent_id` and the nullable `agent_id` of `networks`, `configs` and `secrets` are
  not documented.
- `config/sections.rs:71` says `auth.mode` has no default, while the `Default` impl
  (`config.rs:255`) sets `LocalAdmin`. Loading refuses an omitted mode
  (`config/decode/schema.rs:94-96`, test `config/tests.rs:91`), so the docs are right; the
  `Default` impl is never what a loaded config holds.
- `deployment-example.md` still says the controller must run on a manager for cluster operations;
  the SDK boundary means only a manager-side agent is needed.

## Verification

- `docstool plan verify --urls docs/internal/restructure/urls.json`: plan 1, 13,975 baseline
  blocks, none unaccounted; plan 2, 14,112 blocks, none unaccounted. Each plan's run reports only
  the other's reviewed GitHub URL loss: verify reads one plan's receipts at a time.
- `docstool check`: one finding, the pre-existing broken anchor in the frozen design snapshot.
- URL preservation partially verified: the repository had no site, so the baseline is
  source-derived; there were no site URLs to preserve.
- Every commit hook on the changed files: markdownlint, lychee, yamllint, actionlint, meta-tests,
  cargo fmt, clippy, doc, test and deny, sqlx prepare.

## Not Verifiable From the Code

- Docker, Swarm, Compose and registry behaviour the spec states (raft, leader status, log
  framing, exec termination, Docker 27 to 29 support, `docker system df`).
- Measurements: the cgroup figures, daemon CPU per volume, the idle-cost numbers, timing claims.
- The audits sampled several areas (each listed its coverage): `inventory.snapshot` and leader
  authority in `wire-protocol.md`, the object schemas field by field, `containers.md`,
  `nodes.md`, `tasks.md` and `services.md` displayed fields, the step 2 evidence and failure
  tables in `data-model.md`, §10.3 and §10.6 of `maintenance.md`.
- The excluded pages (`features/ui/`, `features/technical-stack/`, `roadmap.md`) and the
  internal pages (runbooks, QA rounds, the port record) were not audited; they move unchanged.
- Nothing was built or run; the site does not exist until stage 2.
