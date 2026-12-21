# Testing Strategy

[Feature index](../README.md) / [Technical Stack](README.md) / Testing Strategy

## Backend Tests

Use Rust unit tests (`#[cfg(test)]` modules beside the code, `make rust-test`) for:

- Image reference parsing.
- Digest comparison logic.
- Update eligibility policy.
- Registry error classification.
- Scheduler locking.
- Prune policy generation.
- Agent protocol.
- Authorization checks.
- Audit event creation.

The controller's handler and router tests run the real router over an in-memory database
(`db::testing`) with agent stand-ins, and the `contract` crate validates every answer they read
against `api/openapi.yaml`. The `meta` crate (`make rust-meta-tests`) checks what the compiler
cannot: the lint boundary, the Docker SDK boundary, the toolchain and Dockerfile pins, and the
workflows.

## Integration Tests

The integration suite is a black-box suite in the `testenv` crate. It runs the controller and agent
binaries as processes against a DinD Swarm (one manager, two workers) and talks to them only through
the API, the wire protocol and Docker. Before any test it proves that each binary is the Rust build
it was given, by an answer that build alone gives; a mismatch fails the run, never skips it. Each
binary starts with a clean environment.

### Layout

One suite, `testenv/tests/integration` (`harness = false`, its own runner in `main.rs`), shares a
single cluster brought up before the first test and torn down after the last. Modules are named by
the domain they cover, and tests keep their `Test<Domain>_<Case>` names, so `RUN='^TestPrune_'`
selects a domain wherever its cases live.
[`docs/internal/history/rust-port.md`](../../internal/history/rust-port.md#integration-completeness)
maps every test to the Go test it replaced, or says it is Rust-only.

| Module | Covers |
| --- | --- |
| `main.rs` | Setup in order: the environment, each binary's identity, the sweep, the cluster; one test after another; teardown |
| `cluster_smoke.rs`, `harness.rs` | The harness itself: nodes ready, Swarm formed, the fake agent |
| `enrollment.rs` | Health endpoints, agent enrollment |
| `auth.rs` | Viewer/admin RBAC, API tokens |
| `agent_health.rs` | Docker unavailable at startup, liveness ping/pong |
| `inventory.rs`, `swarm.rs`, `legacy_networks.rs` | Node, container and Swarm inventory, container state, audit rows |
| `actions.rs` | Restart / remove, protect-label guards |
| `events.rs` | Browser event stream, Docker event stream |
| `logs.rs` | Log streaming: tail, since/until, driver |
| `stats.rs`, `nocgroup.rs`, `swap_bytes.rs` | On-demand CPU/Mem, an engine without cgroup accounting |
| `terminal.rs`, `terminal_sessions.rs`, `terminal_teardown.rs` | Browser terminal exec; detached sessions: resume, takeover, idle timeout |
| `digest_refresh.rs` | Same-reference digest refresh on Swarm services |
| `compose_refresh.rs`, `compose_fixture.rs` | Compose digest refresh through a real agent, private-registry credentials |
| `compose_cli.rs` | What the pinned Compose plugin actually does |
| `maintenance.rs` | Scheduled maintenance jobs |
| `prune.rs` | Scheduled and node-scoped prune |
| `notifications.rs` | Webhook routes, batching, dedup |
| `audit_sink.rs` | Audit webhook sink |
| `release.rs`, `registry_client.rs` | Release detection, private registries |
| `workloads.rs` | Compose workload projection |
| `resource_consumers.rs`, `resource_removal.rs` | Network/volume consumers, resource removal endpoints |
| `docker.rs`, `docker_names.rs`, `inspect.rs` | `runhold-docker` against a real engine, inspect documents |
| `processes.rs`, `harness_helpers.rs`, `testing.rs` | Shared fixtures: the controller and agent processes, the waits, the test handle |

### DinD (the only tier)

Privileged `docker:dind` containers on the host Docker daemon, connected via a shared
user-defined bridge network. Fast (~30 s bring-up), no nested virtualisation required, runs on
standard GitHub `ubuntu-latest` runners. Go's Multipass tier was not ported.

```bash
make rust-test-integration                                    # 1 manager + 2 workers, DinD
make rust-test-integration RUN='^TestPrune_'                  # one domain (Go's -run semantics)
make rust-test-integration RUN='^TestPrune_NodeOnRequest$'    # one test, anchored
make rust-test-integration RUNHOLD_TEST_KEEP_ON_FAILURE=true  # keep the cluster on failure
docker ps --filter label=runhold.it.envid                     # inspect a kept cluster
make sweep-test-leaks                                         # remove every leaked container
```

`make rust-test-integration` first builds both binaries in the `dist-local` profile (the release
profile without fat LTO, so the build is much shorter) and runs the harness library's own tests
(`make rust-test-testenv`, no Docker). `RUST_INTEGRATION_PROFILE=release` runs the suite on the
release profile instead. A pattern that selects no test fails the run.

### Opt-in fixture — an engine that reports `CgroupDriver: none`

`TestStats_NoCgroupAccounting` drives a real agent against a throwaway rootless engine started
with the host's `dockerd-rootless.sh` and the `cgroupfs` driver, which reports `none`. It needs
`dockerd-rootless.sh`, `rootlesskit` and `newuidmap`, and no privilege. The ordinary run skips it,
with the reason, on a host that lacks them. Set `RUNHOLD_TEST_REQUIRE_NOCGROUP=1` to fail instead:

```bash
RUNHOLD_TEST_REQUIRE_NOCGROUP=1 make rust-test-integration RUN='^TestStats_NoCgroupAccounting$'
```

### Environment variables

| Variable | Default | Description |
| --- | --- | --- |
| `RUNHOLD_TEST_CONTROLLER_BINARY` | `target/dist-local/controller` (make) | The controller under test; required by the suite |
| `RUNHOLD_TEST_AGENT_BINARY` | `target/dist-local/agent` (make) | The agent under test; required by the suite |
| `RUNHOLD_TEST_MANAGERS` | `1` | Number of Swarm managers; only `1` is accepted |
| `RUNHOLD_TEST_WORKERS` | `2` | Number of Swarm workers |
| `RUNHOLD_TEST_KEEP_ON_FAILURE` | `false` | Keep the cluster alive on test failure, and print its cleanup command |
| `RUNHOLD_TEST_DIND_IMAGE` | `docker:27.5-dind` | Override the DinD node image |
| `RUNHOLD_TEST_SUITE_TIMEOUT` | `10m` | The whole run's deadline; teardown still runs after it |
| `RUNHOLD_TEST_STALE_AFTER` | `1h` | How old an abandoned cluster must be before the sweep removes it |
| `RUNHOLD_TEST_REQUIRE_NOCGROUP` | unset | `1` fails `TestStats_NoCgroupAccounting` when its fixture cannot run, instead of skipping it |
| `RUNHOLD_TEST_IDENTITY_ONLY` | unset | `true` ends the run after the identity check |
| `RUNHOLD_TEST_EXPECT_MANIFEST` | unset | A file of test names: the run fails unless exactly those tests ran and passed |
| `RUNHOLD_TEST_SHARD` | unset | `<k>/<n>`: run the kth of n parts of the selected tests, which together are all of them |

### CI strategy

- **Pull requests**: the DinD suite runs on `ubuntu-latest`, in two shards side by side
  (`integration.yaml`'s `suite` jobs). The `integration` job passes when both do, or when the pull
  request changes only documentation or the web UI and so skips them
  ([path filters](../../internal/release.md#path-filters)).
- **Local development**: `make rust-test-integration`, filtered with `RUN` while iterating.

## Frontend Tests

Use a pragmatic frontend testing setup:

- Unit tests for composables and utility functions.
- Component tests for critical UI states.
- E2E tests for key workflows.

### Localisation smoke coverage

**Additional languages get smoke coverage only.** The full flow, accessibility, theme and viewport
matrices run in English, not once per locale. Each additional language is a row in
`web/e2e/localization.spec.ts`, which in each configured browser opens a page in it, checks a
translated heading and `<html lang>`, and switches to another language. The same file covers a first
visit by the browser's languages, and a catalog that fails or stalls.

The catalogs themselves are unit-tested (`web/src/i18n/locales.test.ts`): the same keys and
placeholders as English, as many plural forms as the language has, and a count passed wherever a
plural message is used.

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
