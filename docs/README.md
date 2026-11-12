# Runhold Documentation

Two documentation trees with distinct ownership, plus one for the work of running the project:

| Tree | Owns | Authority |
| --- | --- | --- |
| [`features/`](features/README.md) | Product spec, architecture, technical stack, security model, roadmap | Product + technical contract. Architecture decisions are **locked** in [`features/technical-stack/decisions.md`](features/technical-stack/decisions.md) — that file wins over any summary elsewhere. |
| [`design_system/`](design_system/README.md) | Brand, tokens, component contracts, UI kits, screenshots | Visual contract. `design_system/ui_kits/console/` is the canonical UI prototype. This tree is an export of the Claude Design web UI project — see the provenance note in `design_system/SKILL.md`. |
| [`engineering/`](engineering/) | How the project is run rather than what it does: [`going-public.md`](engineering/going-public.md), the checklist for the day this repository stops being private, and [`health-audit.md`](engineering/health-audit.md), the audit rerun every milestone | Working notes and checklists, not a contract. Nothing here constrains the product. |

## Symlink contract

Because `design_system/` mirrors the Claude Design uploads, the product-spec files it needs
live physically under `design_system/features/` and are **symlinked** into `features/`:

- `features/principles.md` → `design_system/features/principles.md`
- `features/product.md` → `design_system/features/product.md`
- `features/ui/` → `design_system/features/ui/`
- `features/observability/` → `design_system/features/observability/`

Editing via either path edits the same file. Windows checkouts need
`git config core.symlinks true`.

## Reading order

1. [`features/product.md`](features/product.md) — what Runhold is (and is not).
2. [`features/principles.md`](features/principles.md) — guiding principles, incl. the core
   invariant: Runhold may change runtime state but must not change declared deployment intent.
3. [`features/architecture.md`](features/architecture.md) — controller/agent architecture.
4. [`features/technical-stack/decisions.md`](features/technical-stack/decisions.md) — locked
   technical decisions.
5. [`design_system/README.md`](design_system/README.md) — visual language, when touching UI.

The port from Go to Rust keeps its record in [`rust-port.md`](rust-port.md): its decisions, the
intended differences from Go, the reuse ledger and the milestone status.
