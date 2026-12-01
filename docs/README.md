# Runhold Documentation

One documentation tree for the product, plus one for the work of running the project:

| Tree | Owns | Authority |
| --- | --- | --- |
| [`features/`](features/README.md) | Product spec, architecture, technical stack, security model, roadmap | Product + technical contract. Architecture decisions are **locked** in [`features/technical-stack/decisions.md`](features/technical-stack/decisions.md) — that file wins over any summary elsewhere. |
| [`engineering/`](engineering/) | How the project is run rather than what it does: [`going-public.md`](engineering/going-public.md), the checklist for the day this repository stops being private, and [`health-audit.md`](engineering/health-audit.md), the audit rerun every milestone | Working notes and checklists, not a contract. Nothing here constrains the product. |

## Reading order

1. [`features/product.md`](features/product.md) — what Runhold is (and is not).
2. [`features/principles.md`](features/principles.md) — guiding principles, incl. the core
   invariant: Runhold may change runtime state but must not change declared deployment intent.
3. [`features/architecture.md`](features/architecture.md) — controller/agent architecture.
4. [`features/technical-stack/decisions.md`](features/technical-stack/decisions.md) — locked
   technical decisions.
5. [`features/ui/visual/foundations.md`](features/ui/visual/foundations.md) — visual rules, when
   touching UI.

The port from Go to Rust keeps its record in [`rust-port.md`](rust-port.md): its decisions, the
intended differences from Go, the reuse ledger and the milestone status.

## Design export

The console's look was first drawn in a Claude Design project, and `docs/design_system/` was a
mirror of its export. The project is no longer in use, so the export is set aside. Nothing in the
console changed with it.

**What was kept, and where.** The rules and contracts are in [`features/ui/`](features/ui/README.md)
and [`features/ui/visual/`](features/ui/visual/foundations.md), the tokens in
`web/src/styles/tokens.css`, and the fixture in `web/src/demo/data.js`.
[`engineering/design-export-audit.md`](engineering/design-export-audit.md) says where each rule
went. The repository-side changes a re-export would have to carry stay listed in
[`engineering/design-system-upstream.md`](engineering/design-system-upstream.md).

**What is disabled.** Nothing has a prototype to compare with until an export is back:

- the demo-parity harness: its make targets and Playwright run. `web/parity/`, `.parity-baseline`
  and `.parity-triage.json` are kept, and `npm --prefix web run test:parity` still passes;
- the `design-system-guard`, `demo-parity` and `parity-triage` skills, unchanged in
  `.agents/skills-disabled/`.

**Precedence.** [`decisions.md`](features/technical-stack/decisions.md), then the other pages under
`features/`; where those are silent, the shipped console. An export that comes back is a proposal
until its differences are settled, and never overrides them by itself.

**Bringing an export back.** The last commit with the complete export is `90085d42`. Commit
`bf8fcf16` moved the fixture's ownership to the demo, so the two `data.js` copies must be identical
again before a comparison means anything.

1. Restore the old export with `git checkout 90085d42 -- docs/design_system`, or put a new one in
   its place. Delete its `features/`, `tokens.md` and the Markdown in `components/`:
   `docs/features/` holds those. Leave out `_ds_bundle.js`, which no page loads and
   `check-added-large-files` refuses.
2. Reapply [`design-system-upstream.md`](engineering/design-system-upstream.md) to a new export, and
   exempt `docs/design_system/` in `scripts/check-license-headers.sh` again.
3. Copy `web/src/demo/data.js` over `docs/design_system/ui_kits/console/data.js`.
4. Move the three skills back with `git mv`, and list them again where `AGENTS.md` and the
   `adversarial-review` and `qa-round` skills dropped them. Any path they name under
   `docs/design_system/` is one at `90085d42`.
5. Add `parity.mk` to `MK_COMMON_FILES` in the `Makefile`, with
   `PARITY_PROTOTYPE_PAGE := ui_kits/console/index.html`; the next `make` fetches the file.
6. Restore the `parity` and `parity:serve:prototype` scripts of `web/package.json` from
   `90085d42`, and set `PROTOTYPE_ARCHIVED` in `web/parity/archive.ts` to false.
