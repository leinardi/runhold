# Open Questions

[Feature index](README.md) / Open Questions

## 19. Open Questions

These should be decided during implementation planning:

1. Should scheduled digest refresh require explicit labels, or should it default to inferred eligibility?
2. Should Compose digest refresh be supported in v1, or only status/visibility?
3. Should terminal access be admin-only forever, or should another authorization model be added later?
4. Should the controller support multi-cluster environments?
5. Should agents connect outbound by default, or should direct mode be default?
6. Should release detection use registry tag listing only, or allow custom release feeds?
7. Should failed service updates trigger notifications by default?
8. Should prune require a dry-run preview before first real run?
9. Should service rollback be supported as a recovery action?
10. Should OIDC be available before or after the local admin bootstrap flow is considered stable?

## Related

- [Roadmap](roadmap.md)
- [Principles](principles.md)
- [Architecture](architecture.md)
