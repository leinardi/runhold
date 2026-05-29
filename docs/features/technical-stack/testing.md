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

### Tier 1 — DinD (default, CI)

Privileged `docker:dind` containers on the host Docker daemon, connected via a
shared user-defined bridge network. Fast (~30 s bring-up), no nested
virtualisation required, runs on standard GitHub `ubuntu-latest` runners.

```bash
make go-test-integration              # 1 manager + 2 workers, DinD
make go-test-integration RUN=TestFoo  # single test
DRIFTLOCK_TEST_KEEP_ON_FAILURE=true make go-test-integration  # keep cluster on failure
docker ps --filter label=driftlock.it.envid   # inspect kept cluster
make sweep-test-leaks                 # GC leaked containers from prior panics
```

### Tier 2 — Multipass (high-fidelity, local)

Real Ubuntu VMs via the `multipass` CLI. Requires Multipass installed locally
(`brew install multipass` on macOS, `sudo snap install multipass` on Linux).
Recommended before merging architectural changes.

```bash
make go-test-integration-vm           # 1 manager + 2 workers, real VMs
```

### Environment variables

| Variable                         | Default              | Description                        |
|----------------------------------|----------------------|------------------------------------|
| `DRIFTLOCK_TEST_PROVIDER`        | `dind`               | `dind` or `multipass`              |
| `DRIFTLOCK_TEST_MANAGERS`        | `1`                  | Number of Swarm managers           |
| `DRIFTLOCK_TEST_WORKERS`         | `2`                  | Number of Swarm workers            |
| `DRIFTLOCK_TEST_KEEP_ON_FAILURE` | `false`              | Keep cluster alive on test failure |
| `DRIFTLOCK_TEST_BINARY`          | `dist/controller`    | Absolute path to controller binary |
| `DRIFTLOCK_TEST_DIND_IMAGE`      | `docker:27.5-dind`   | Override DinD node image           |
| `DRIFTLOCK_TEST_VM_CPUS`         | `2`                  | CPUs per Multipass VM              |
| `DRIFTLOCK_TEST_VM_MEMORY`       | `2G`                 | Memory per Multipass VM            |
| `DRIFTLOCK_TEST_VM_DISK`         | `10G`                | Disk per Multipass VM              |

### MVP fixture coverage

Each fixture creates and cleans up Swarm resources via `t.Cleanup`:

| Fixture                  | Covers                                            |
|--------------------------|---------------------------------------------------|
| `DeployNginxReplicated`  | Replicated service, task scheduling, ingress port |
| `DeployNginxGlobal`      | Global service, one task per node                 |
| `DeployWhoamiWithSecret` | Swarm Secrets, per-test token generation          |
| `DeployOverlayPair`      | Overlay network, multi-service connectivity       |

### Which tier covers what

| Test scenario                                       | DinD | Multipass |
|-----------------------------------------------------|------|-----------|
| Swarm service listing / restart                     | ✓    | ✓         |
| Agent-controller communication                      | ✓    | ✓         |
| Logs streaming                                      | ✓    | ✓         |
| Terminal session setup                              | ✓    | ✓         |
| Agent-controller mTLS under real network conditions | —    | ✓         |
| Real systemd / Docker daemon socket behavior        | —    | ✓         |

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
