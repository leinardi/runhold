# Runhold Feature Specification

Runhold is an IaC-safe Docker Swarm and Docker Compose runtime console for environments where
deployments are managed outside the UI.

This feature specification is split by topic so each area can evolve independently while still
linking back to the same product constraints.

## Start Here

- [Product identity](product.md)
- [Guiding principles](principles.md)
- [Supported environments](environments.md)
- [Architecture](architecture.md)
- [Security model](security.md)
- [Roadmap](https://github.com/leinardi/runhold/blob/main/docs/features/roadmap.md)
- [Visual rules](https://github.com/leinardi/runhold/blob/main/docs/features/ui/visual/foundations.md)

## Feature Areas

- [Core object model](object-model.md)
- [Observability](observability/README.md)
- [Runtime actions](runtime-actions.md)
- [Image digest intelligence](images.md)
- [Scheduled maintenance](maintenance.md)
- [Notifications](notifications.md)
- [UI structure](https://github.com/leinardi/runhold/blob/main/docs/features/ui/README.md)
- [Configuration](configuration.md)
- [Labels](labels.md)
- [Edge cases and heads-up list](edge-cases.md)

## Technical Contract

- [Roadmap / MVP](https://github.com/leinardi/runhold/blob/main/docs/features/roadmap.md)
- [Technical stack](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/README.md)
- [Technical decisions](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md)
- [Data model](data-model.md)
- [Wire protocol — controller ↔ agent](wire-protocol.md)
- [Public API contract](https://github.com/leinardi/runhold/blob/main/api/openapi.yaml)
- [Example Swarm deployment shape](deployment-example.md)

## Open Items

Product questions and known gaps with no committed version. Planned and unscheduled feature work is
in the [roadmap](https://github.com/leinardi/runhold/blob/main/docs/features/roadmap.md) (§16.8,
§16.9).

- **Terminal authorization after OIDC.** The terminal is gated by the admin role behind
  reverse-proxy or local-admin auth; the post-OIDC model is undecided.
- **Multi-cluster controller.** Undecided; it would shape the database's tenancy model.
- **Service rollback as a recovery action.** Current answer: no. Runhold observes rollback state
  and never triggers one.
- **Failed service updates notifying by default.** Undecided.
- **Direct mode.** Agents dial out by default ([decisions §3](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md));
  controller-to-agent direct mode is a future option ([architecture](architecture.md)).
- **mTLS as an alternative agent authentication.** Revisit at v0.8. Agents authenticate with
  tokens today.
- **Log persistence.** Logs are streamed; optional persistence or indexing is undecided.
- **Per-browser log stream routing.** `logs.chunk` and `logs.end` go out on the shared event bus,
  so every connected browser receives every stream's frames and discards the ones it has no
  handler for. Nothing leaks across roles, but the fan-out costs every browser.
- **Job detail policy-exclusion count.** Scope & targets does not count the pinned and
  monitor-only workloads it skips, and Last run cannot collapse up-to-date targets until the run
  report marks them structurally.
- **Update badge colours.**
  [Badges](https://github.com/leinardi/runhold/blob/main/docs/features/ui/visual/badges.md#update-badge)
  make `Current` a quiet neutral and `Update available` info blue; the console draws them green and
  amber.
- **Failure toasts.** [Toast
  results](https://github.com/leinardi/runhold/blob/main/docs/features/ui/notifications-and-toasts.md#toast-results)
  keep a failure toast until it is dismissed, with `Retry` and, in [Action
  failed](https://github.com/leinardi/runhold/blob/main/docs/features/ui/error-empty-loading-states.md#action-failed),
  `Report`; the console dismisses it by itself and offers neither. [Live
  regions](https://github.com/leinardi/runhold/blob/main/docs/features/ui/accessibility.md#live-regions)
  announce a failure toast assertively; the console announces every toast politely.

## Core Invariant

Runhold may change runtime state, but it must not change the declared deployment intent.

That means Runhold can help operators observe, intervene, and maintain runtime state, but it must
not become a deployment platform or a second source of truth for service definitions.
