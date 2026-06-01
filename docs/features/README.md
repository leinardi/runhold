# DriftLock Feature Specification

DriftLock is an IaC-safe Docker Swarm and Docker Compose runtime console for environments where deployments are managed outside the UI.

This feature specification is split by topic so each area can evolve independently while still linking back to the same product constraints.

## Start Here

- [Product identity](product.md)
- [Summary — TL;DR](summary.md)
- [Guiding principles](principles.md)
- [Supported environments](environments.md)
- [Architecture](architecture.md)
- [Security model](security.md)
- [Roadmap](roadmap.md)
- [Design system](../design_system/README.md)

## Feature Areas

- [Core object model](object-model.md)
- [Observability](observability/README.md)
- [Runtime actions](runtime-actions.md)
- [Image digest intelligence](images.md)
- [Scheduled maintenance](maintenance.md)
- [Notifications](notifications.md)
- [UI structure](ui/README.md)
- [Configuration](configuration.md)
- [Labels](labels.md)
- [Edge cases and heads-up list](edge-cases.md)

## Implementation Planning

- [MVP recommendation](roadmap.md)
- [Suggested technical stack](technical-stack/README.md)
- [Technical decisions (locked + open)](technical-stack/decisions.md)
- [Data model](data-model.md)
- [Wire protocol — controller ↔ agent](wire-protocol.md)
- [Public API contract](../../api/openapi.yaml)
- [Example Swarm deployment shape](deployment-example.md)
- [Open questions](open-questions.md)

## Core Invariant

DriftLock may change runtime state, but it must not change the declared deployment intent.

That means DriftLock can help operators observe, intervene, and maintain runtime state, but it must not become a deployment platform or a second
source of truth for service definitions.
