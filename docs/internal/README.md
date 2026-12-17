# Internal Documentation

Maintainer documentation: how the project is run, rather than what it does. Nothing here is part of
the documentation site (`exclude_docs = "internal/"`), nothing here is a contract, and nothing
here constrains the product. The product spec is [`features/`](../features/README.md);
architecture decisions are **locked** in
[`features/technical-stack/decisions.md`](../features/technical-stack/decisions.md), which wins
over any summary elsewhere.

## Reading order

1. [`features/product.md`](../features/product.md) — what Runhold is (and is not).
2. [`features/principles.md`](../features/principles.md) — guiding principles, incl. the core
   invariant: Runhold may change runtime state but must not change declared deployment intent.
3. [`features/architecture.md`](../features/architecture.md) — controller/agent architecture.
4. [`features/technical-stack/decisions.md`](../features/technical-stack/decisions.md) — locked
   technical decisions.
5. [`features/ui/visual/foundations.md`](../features/ui/visual/foundations.md) — visual rules, when
   touching UI.

The Rust workspace, its lint boundary and the intended differences from Go are in
[`features/technical-stack/rust.md`](../features/technical-stack/rust.md); the port from Go to
Rust keeps its record in [`history/rust-port.md`](history/rust-port.md): its decisions, findings
and milestone status.

## Contents

| Document | What it is for |
| --- | --- |
| [`release.md`](release.md) | How a release is versioned, built and published, what to do when one fails halfway, and the one-time setup it needs |
| [`design-export.md`](design-export.md) | Where the console's design lives, the pinned snapshot in `docs/design_system/`, the tokens, and which source wins a conflict |
| [`going-public.md`](going-public.md) | The checklist for the day this repository stops being private: branch protection, the gates that exist only in pre-commit today, scheduled scanning, licensing, and the two things that fail silently — private base images a fork cannot pull, and a CI workflow that checks nothing on a push |
| [`health-audit.md`](health-audit.md) | Rerun every milestone: the dependency scan and its triage, the three audit prompts, and the four metrics that only mean something compared with the previous run |
| `health-audits/<version>.md` | One committed file per milestone, holding that run's triage table, its three reports and its four readings. The first, [`v0.8.0`](health-audits/v0.8.0.md), is still open and holds only its dependency triage |
| [`demo-parity.md`](demo-parity.md) | The harness that drives the design prototype and the Vue demo through the same scenarios and compares them, on demand: running it, reading a run, the ratcheted baseline, and classifying a difference with `playwright-cli` |
| [`notes/design-system-upstream.md`](notes/design-system-upstream.md) | The changes the repository needs from the design artifacts, worked off by publishing them there and syncing (`design-sync`) |
| [`notes/workload-detail-component-map.md`](notes/workload-detail-component-map.md) | Which file renders which part of the Workload Detail page, reconciled against the Claude Design export's console prototype at `90085d42`, and the divergences that are deliberate |
| [`notes/container-detail-component-map.md`](notes/container-detail-component-map.md) | The same map for the Container Detail page |
| [`notes/node-detail-component-map.md`](notes/node-detail-component-map.md) | The same map for the Node Detail page |
| `qa/<date>-<topic>.md` | One committed file per exploratory QA session: what was driven by hand, each finding under a stable ID that its fix commit names, and the product decisions the session raised. The first, [`2026-10-16-pre-release`](qa/2026-10-16-pre-release.md), covers the first release candidate |
| [`qa/idle-cost-audit.md`](qa/idle-cost-audit.md) | What a controller and an agent cost a host that is doing nothing, measured on the lab: the three conditions it compares, what each subsystem was found to cost, and what the numbers deliberately do not attribute; a follow-up splits the daemon's share by endpoint and measures the cost after the fixes |
| [`history/rust-port.md`](history/rust-port.md) | The record of the Go-to-Rust port: decisions, findings, API and test maps, milestones |
| [`history/rust-port-conventions.md`](history/rust-port-conventions.md) | What the Rust port had to match so runhold ends up like the other leinardi Rust projects: the workspace and shared crates, make targets, Dockerfiles and image tests, CI, the lean release, Dependabot, repository files and provenance, with the reference repository for each |
| [`history/design-export-audit.md`](history/design-export-audit.md) | Where each rule of the Claude Design export went: the page that states it now, or the decision that retired it |
| [`restructure/report.md`](restructure/report.md) | The 2026-12-05 documentation restructure: classification, plan, decisions and verification |

## Design export

Moved to [Design export](design-export.md).

<!-- Probe of the CI path filters; never merged. -->
