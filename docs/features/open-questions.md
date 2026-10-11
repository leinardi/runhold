# Open Questions

[Feature index](README.md) / Open Questions

These should be decided during implementation planning:

1. What authorization model should terminal access use after v0.8 (post-OIDC)? v0.3 gates terminal
   behind admin role + reverse-proxy/local-admin auth; the post-OIDC shape is TBD.
2. Should the controller support multi-cluster environments?
3. Should agents connect outbound by default, or should direct mode be default?
4. Should failed service updates trigger notifications by default?
5. Should service rollback be supported as a recovery action? Current answer: **No** — rollback is
   observation only (forensic panel shows rollback state; no Runhold-triggered rollback).
   Re-evaluate after v0.5 forensics lands.
6. Should OIDC be available before or after the local admin bootstrap flow is considered stable?
   Current answer: **after** — roadmap places OIDC at v0.8 once local admin + reverse-proxy auth is
   stable.

Resolved and removed:

- _Should release detection use registry tag listing only, or allow custom release feeds?_
  **Registry tag listing only.** v0.7 discovers releases by listing a repository's tags and ranking
  the semver-like ones; nothing else is consulted, and a release candidate never becomes a refresh
  target. Custom release feeds — vendor feeds, changelog sources, non-tag release channels — stay
  unscheduled (roadmap §16.9). Resolved when v0.7 shipped. See [Images §9.2](images.md) and
  [Roadmap §16.7](roadmap.md#167-version-07-release-detection--done).

- _What integration test infrastructure should Runhold use for multi-node Swarm testing?_
  **Two-tier Go harness**: DinD provider (default, CI) for fast smoke tests on stock
  runners; Multipass provider for high-fidelity local runs. Both behind a common
  `Provider` interface in `internal/testenv`. Resolved during harness implementation.

- _Should prune require a dry-run preview before first real run?_ **Yes** — answered by maintenance
  §10.6 (Prune Plan Preview).
- _Should Compose digest refresh be supported in v1, or only status/visibility?_ **Yes — both, in
  v0.6.** The gate is an explicit `compose_projects` entry in the agent's configuration. Compose's
  own `working_dir` and `config_files` labels are not a substitute — they are self-asserted by
  whatever set them, grant no permission to read the paths they name, and record neither env files
  nor profiles — so labels corroborate identity during preflight and never establish it.
  Unconfigured projects keep full observability with image status informational-only. Resolved
  during v0.6 Phase 6. See [Environments §3.2](environments.md#32-docker-compose), [Edge cases
  §15.8](edge-cases.md#158-compose-update-safety) and [Roadmap
  §16.6](roadmap.md#166-version-06-compose-runtime-support--done).
- _Should scheduled digest refresh require explicit `runhold.managed` labels, or should it default
  to inferred eligibility?_ **Inferred eligibility, all services by default** — the scheduled
  `digest_refresh` job runs against every service through the existing v0.2 policy engine
  (pinned/semver /monitor/registry-failure services are still skipped by policy gates); optional
  `include_labels`/`exclude_labels` narrow the target set. No `runhold.managed`-style opt-in label
  was introduced. Resolved during v0.4a implementation (roadmap §16.4a).

## Related

- [Roadmap](roadmap.md)
- [Principles](principles.md)
- [Architecture](architecture.md)
