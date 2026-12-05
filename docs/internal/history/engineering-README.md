# Engineering notes

> **Status:** Historical: the engineering index until 2026-12-05, when docs/engineering/ moved under
> docs/internal/. The current index is docs/internal/README.md.

How the project is run, rather than what it does. Working notes and checklists: nothing here is a
contract, and nothing here constrains the product.

| Document | What it is for |
| --- | --- |
| [`../internal/going-public.md`](../going-public.md) | The checklist for the day this repository stops being private: branch protection, the gates that exist only in pre-commit today, scheduled scanning, licensing, and the two things that fail silently — private base images a fork cannot pull, and a CI workflow that checks nothing on a push |
| [`../internal/health-audit.md`](../health-audit.md) | Rerun every milestone: the dependency scan and its triage, the three audit prompts, and the four metrics that only mean something compared with the previous run |
| `health-audits/<version>.md` | One committed file per milestone, holding that run's triage table, its three reports and its four readings. The first, [`v0.8.0`](../health-audits/v0.8.0.md), is still open and holds only its dependency triage |
| `qa/<date>-<topic>.md` | One committed file per exploratory QA session: what was driven by hand, each finding under a stable ID that its fix commit names, and the product decisions the session raised. The first, [`2026-10-16-pre-release`](../qa/2026-10-16-pre-release.md), covers the first release candidate |
| [`../internal/qa/idle-cost-audit.md`](../qa/idle-cost-audit.md) | What a controller and an agent cost a host that is doing nothing, measured on the lab: the three conditions it compares, what each subsystem was found to cost, and what the numbers deliberately do not attribute; a follow-up splits the daemon's share by endpoint and measures the cost after the fixes |
| [`../internal/notes/workload-detail-component-map.md`](../notes/workload-detail-component-map.md) | Which file renders which part of the Workload Detail page, reconciled against the Claude Design export's console prototype at `90085d42`, and the divergences that are deliberate |
| [`../internal/notes/container-detail-component-map.md`](../notes/container-detail-component-map.md) | The same map for the Container Detail page |
| [`../internal/notes/node-detail-component-map.md`](../notes/node-detail-component-map.md) | The same map for the Node Detail page |
| [`../internal/history/design-export-audit.md`](design-export-audit.md) | Where each rule of the Claude Design export went: the page that states it now, or the decision that retired it |
| [`../internal/demo-parity.md`](../demo-parity.md) | The harness that drives the design prototype and the Vue demo through the same scenarios and compares them, on demand: running it, reading a run, the ratcheted baseline, and classifying a difference with `playwright-cli` |
| [`../internal/notes/design-system-upstream.md`](../notes/design-system-upstream.md) | The changes the repository needs from the design artifacts, worked off by publishing them there and syncing (`design-sync`) |
| [`../internal/history/rust-port-conventions.md`](rust-port-conventions.md) | What the coming Rust port must match so runhold ends up like the other leinardi Rust projects: the workspace and shared crates, make targets, Dockerfiles and image tests, CI, the lean release, Dependabot, repository files and provenance, with the reference repository for each |
