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

Use Docker-based integration tests for:

- Single-node Docker.
- Compose metadata detection.
- Swarm service listing.
- Swarm service restart.
- Same-reference image refresh simulation.
- Agent-controller communication.
- Logs streaming.
- Terminal session setup.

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
