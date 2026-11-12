# Testing Strategy

[Feature index](../README.md) / [Technical Stack](README.md) / Testing Strategy

## Backend Tests

Use Go tests for:

- Image reference parsing.
- Digest comparison logic.
- Update eligibility policy.
- Registry error classification.
- Scheduler locking.
- Prune policy generation.
- Agent protocol.
- Authorization checks.
- Audit event creation.

## Integration Tests

Integration tests use a two-tier harness that provisions real multi-node Docker
Swarm clusters from Go test code (`test/integration/`, `//go:build integration`).

> **Rust implementation (from the cutover):** the integration suite is a Rust black-box suite in the
> `testenv` crate. It runs the controller and agent binaries as processes against a DinD Swarm (one
> manager, two workers) and talks to them only through the API, the wire protocol and Docker. Until
> the cutover it runs on the `{controller, agent} × {go, rust}` matrix, the implementation chosen by
> `RUNHOLD_TEST_IMPL_CONTROLLER` and `RUNHOLD_TEST_IMPL_AGENT` (`go` or `rust`, no default). Before
> any test it proves each binary is the implementation asked for, by an answer the two builds must
> differ on (`-help`: Go exits 0, Rust refuses it with exit 2); a mismatch fails the run, never
> skips it. Each binary starts with a clean environment.

### Layout

One flat `integration_test` package sharing a single cluster brought up by
`TestMain`. Files are named by the domain they cover, not by the milestone that
introduced them, and tests are named `Test<Domain>_<Case>` so `RUN='^TestPrune_'`
selects a domain wherever its cases live.

| File | Covers |
| --- | --- |
| `main_test.go` | Cluster bring-up / teardown for the whole package |
| `cluster_smoke_test.go` | The harness itself: nodes ready, Swarm formed |
| `enrollment_test.go` | Health endpoints, agent enrollment |
| `auth_test.go` | Viewer/admin RBAC, API tokens |
| `agent_health_test.go` | Docker unavailable at startup, liveness ping/pong |
| `inventory_test.go` | Node/container inventory, container state, audit rows |
| `container_actions_test.go` | Restart / remove, protect-label guards |
| `stream_test.go` | Browser event stream, Docker event stream |
| `logs_test.go` | Log streaming: tail, since/until, driver |
| `stats_test.go` | On-demand CPU/Mem |
| `terminal_test.go` | Browser terminal exec |
| `terminal_sessions_test.go` | Detached sessions: resume, takeover, idle timeout |
| `digest_refresh_test.go` | Same-reference digest refresh on Swarm services |
| `compose_refresh_test.go` | Compose digest refresh through a real agent |
| `compose_cli_test.go` | What the pinned Compose plugin actually does |
| `compose_credentials_test.go` | Private-registry credentials for Compose |
| `maintenance_test.go` | Scheduled maintenance jobs |
| `prune_test.go` | Scheduled and node-scoped prune |
| `notifications_test.go` | Webhook routes, batching, dedup |
| `audit_sink_test.go` | Audit webhook sink |
| `release_test.go` | Release detection, private registries |
| `workloads_test.go` | Compose workload projection |
| `resource_consumers_test.go` | Network/volume consumers |
| `resource_removal_test.go` | Resource removal endpoints |
| `helpers_*_test.go` | Shared fixtures: cluster, controller, agent, docker, registry, compose, webhook, maintenance payloads |

### Tier 1 — DinD (default, CI)

Privileged `docker:dind` containers on the host Docker daemon, connected via a
shared user-defined bridge network. Fast (~30 s bring-up), no nested
virtualisation required, runs on standard GitHub `ubuntu-latest` runners.

```bash
make go-test-integration                          # 1 manager + 2 workers, DinD
make go-test-integration RUN='^TestPrune_'        # one domain (RUN goes to go test -run)
make go-test-integration RUN='^TestPrune_NodeOnRequest$'  # one test, anchored
RUNHOLD_TEST_KEEP_ON_FAILURE=true make go-test-integration  # keep cluster on failure
docker ps --filter label=runhold.it.envid   # inspect kept cluster
make sweep-test-leaks                 # GC leaked containers from prior panics
```

### Tier 2 — Multipass (high-fidelity, local)

Real Ubuntu VMs via the `multipass` CLI. Requires Multipass installed locally
(`brew install multipass` on macOS, `sudo snap install multipass` on Linux).
Recommended before merging architectural changes.

```bash
make go-test-integration-vm           # 1 manager + 2 workers, real VMs
```

### Opt-in fixture — an engine that reports `CgroupDriver: none`

`TestStats_NoCgroupAccounting` drives a real agent against a throwaway rootless engine started
with the host's `dockerd-rootless.sh` and the `cgroupfs` driver, which reports `none`. It needs
`dockerd-rootless.sh`, `rootlesskit` and `newuidmap`, and no privilege. The ordinary run skips it,
with the reason, on a host that lacks them. This target fails instead:

```bash
make go-test-integration-nocgroup     # the cgroup-driver-none stats test, mandatory
```

### Environment variables

| Variable | Default | Description |
| --- | --- | --- |
| `RUNHOLD_TEST_PROVIDER` | `dind` | `dind` or `multipass` |
| `RUNHOLD_TEST_MANAGERS` | `1` | Number of Swarm managers |
| `RUNHOLD_TEST_WORKERS` | `2` | Number of Swarm workers |
| `RUNHOLD_TEST_KEEP_ON_FAILURE` | `false` | Keep cluster alive on test failure |
| `RUNHOLD_TEST_BINARY` | `dist/controller` | Absolute path to controller binary |
| `RUNHOLD_TEST_DIND_IMAGE` | `docker:27.5-dind` | Override DinD node image |
| `RUNHOLD_TEST_REQUIRE_NOCGROUP` | unset | `1` fails `TestStats_NoCgroupAccounting` when its fixture cannot run, instead of skipping it |
| `RUNHOLD_TEST_VM_CPUS` | `2` | CPUs per Multipass VM |
| `RUNHOLD_TEST_VM_MEMORY` | `2G` | Memory per Multipass VM |
| `RUNHOLD_TEST_VM_DISK` | `10G` | Disk per Multipass VM |

### MVP fixture coverage

Each fixture creates and cleans up Swarm resources via `t.Cleanup`:

| Fixture | Covers |
| --- | --- |
| `DeployNginxReplicated` | Replicated service, task scheduling, ingress port |
| `DeployNginxGlobal` | Global service, one task per node |
| `DeployWhoamiWithSecret` | Swarm Secrets, per-test token generation |
| `DeployOverlayPair` | Overlay network, multi-service connectivity |

### Which tier covers what

| Test scenario | DinD | Multipass |
| --- | --- | --- |
| Swarm service listing / restart | ✓ | ✓ |
| Agent-controller communication | ✓ | ✓ |
| Logs streaming | ✓ | ✓ |
| Terminal session setup | ✓ | ✓ |
| Real systemd / Docker daemon socket behavior | — | ✓ |

### CI strategy

- **Pull requests**: DinD tier runs on `ubuntu-latest` (15-min cap, ~5 min typical).
- **Local development**: DinD for quick iteration; Multipass before major PRs.
- **Multipass on public CI runners**: not supported (macOS runners lack nested
  virtualisation; Linux runners are too constrained for 3 VMs). Use a self-hosted
  runner with the label `multipass` when available.

## Frontend Tests

Use a pragmatic frontend testing setup:

- Unit tests for composables and utility functions.
- Component tests for critical UI states.
- E2E tests for key workflows.

### Localisation smoke coverage

**Additional languages get smoke coverage only.** The full flow, accessibility, theme and viewport
matrices run in English, not once per locale. Add one quick smoke test per additional language in
each configured browser: open a localised page, check a translated heading and `<html lang>`, then
switch back to English.

Important UI workflows:

- Service details page.
- Restart confirmation.
- Remove confirmation.
- Image refresh eligibility display.
- Job run report.
- Log viewer.
- Terminal open/close.

## Related

- [Backend design](backend.md)
- [Frontend design](frontend.md)
