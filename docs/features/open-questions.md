# Open Questions

[Feature index](README.md) / Open Questions

These should be decided during implementation planning:

1. Should scheduled digest refresh require explicit `driftlock.managed` labels, or should it default to inferred eligibility?
2. Should Compose digest refresh be supported in v1, or only status/visibility?
3. What authorization model should terminal access use after v0.8 (post-OIDC)? v0.3 gates terminal behind admin role + reverse-proxy/local-admin auth;
   the post-OIDC shape is TBD.
4. Should the controller support multi-cluster environments?
5. Should agents connect outbound by default, or should direct mode be default?
6. Should release detection use registry tag listing only, or allow custom release feeds?
7. Should failed service updates trigger notifications by default?
8. Should service rollback be supported as a recovery action? Current answer: **No** — rollback is observation only (forensic panel shows rollback
   state; no DriftLock-triggered rollback). Re-evaluate after v0.5 forensics lands.
9. Should OIDC be available before or after the local admin bootstrap flow is considered stable? Current answer: **after** — roadmap places OIDC at
   v0.8 once local admin + reverse-proxy auth is stable.

Resolved and removed:

- _Should prune require a dry-run preview before first real run?_ **Yes** — answered by maintenance §10.6 (Prune Plan Preview).

## Related

- [Roadmap](roadmap.md)
- [Principles](principles.md)
- [Architecture](architecture.md)
