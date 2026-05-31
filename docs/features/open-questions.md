# Open Questions

[Feature index](README.md) / Open Questions

These should be decided during implementation planning:

1. Should scheduled digest refresh require explicit `driftlock.managed` labels, or should it default to inferred eligibility?
2. What authorization model should terminal access use after v0.8 (post-OIDC)? v0.3 gates terminal behind admin role + reverse-proxy/local-admin auth;
   the post-OIDC shape is TBD.
3. Should the controller support multi-cluster environments?
4. Should agents connect outbound by default, or should direct mode be default?
5. Should release detection use registry tag listing only, or allow custom release feeds?
6. Should failed service updates trigger notifications by default?
7. Should service rollback be supported as a recovery action? Current answer: **No** — rollback is observation only (forensic panel shows rollback
   state; no DriftLock-triggered rollback). Re-evaluate after v0.5 forensics lands.
8. Should OIDC be available before or after the local admin bootstrap flow is considered stable? Current answer: **after** — roadmap places OIDC at
   v0.8 once local admin + reverse-proxy auth is stable.

Resolved and removed:

- _What integration test infrastructure should DriftLock use for multi-node Swarm testing?_
  **Two-tier Go harness**: DinD provider (default, CI) for fast smoke tests on stock
  runners; Multipass provider for high-fidelity local runs. Both behind a common
  `Provider` interface in `internal/testenv`. Resolved during harness implementation.

- _Should prune require a dry-run preview before first real run?_ **Yes** — answered by maintenance §10.6 (Prune Plan Preview).
- _Should Compose digest refresh be supported in v1, or only status/visibility?_ **Yes — both, in v0.6**, gated on DriftLock being able to reliably
  identify the Compose project, service, working directory, and configuration files. See [Environments §3.2](environments.md#32-docker-compose) and
  [Roadmap §16.6](roadmap.md#166-version-06-compose-runtime-support).

## Related

- [Roadmap](roadmap.md)
- [Principles](principles.md)
- [Architecture](architecture.md)
