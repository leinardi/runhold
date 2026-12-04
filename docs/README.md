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

The console's design lives in two private claude.ai artifacts that only the maintainer can open:

- **Runhold prototype**: one `.dc.html` board per screen, rendering the design system's components
  over a demo fixture, and a copy of the design system they load (`ds/`).
- **Runhold Design System**: the tokens (`tokens.json`, from which its page generates
  `tokens.css`), the type and colour foundations, each component's contract, sources and styles,
  the component docs, the fonts and the brand assets.

**The snapshot.** `docs/design_system/` is a pinned, unedited copy of both, written by
`scripts/design-import.mjs`: the design system at the top, the boards and the assets they load
under `prototype/`. The files the app ships as the design system has them (the fonts, the favicon
and the logomark) stay at their app paths. `docs/design_system/SOURCE.json` records both artifact
URLs, the retrieval date, the hash of the canvas runtime the boards run on, the `ds/` folder, and
each file's artifact, path, destination and sha256. The `design snapshot` hook
(`node scripts/design-import.mjs --check`, offline) fails on a changed, missing or unexpected
snapshot file, on a shipped file that differs, and on a design token that
`web/src/styles/tokens.css` does not define with the same value in each theme and density.

**Never hand-edited.** A fault in the design is fixed in its artifact, then synced: the
[`design-sync`](../.agents/skills/design-sync/SKILL.md) skill downloads both artifacts with the
claude-artifacts tools, imports them, and commits the diff; it also holds the publish procedure for
a batch of fixes, which the maintainer approves batch by batch. Until a fix is published, it is a
note in [`engineering/design-system-upstream.md`](engineering/design-system-upstream.md).

**Tokens.** `web/src/styles/tokens.css` stays the app's stylesheet. It defines every design token
with the design's value, and the tokens only the app has, which `scripts/design-import.mjs` names
(the agent and badge palettes, the shadcn-vue bridge, the modal sizes, the layout constants). A new
design token is added upstream first (`design-system-guard`).

**Precedence.** [`decisions.md`](features/technical-stack/decisions.md) wins over both the design
and the spec. On how the console looks, the design wins; on behavior and copy, and on the
accessibility requirements, [`features/`](features/README.md) wins. The console is the
implementation and loses every conflict.

**What is still disabled.** The demo-parity harness, with its make targets and Playwright run, and
the `demo-parity` and `parity-triage` skills in `.agents/skills-disabled/`: the harness does not
drive the new prototype yet.

**History.** Until 2026-12-01 `docs/design_system/` mirrored a Claude Design export, set aside
then; the last commit with the complete export is `90085d42`.
[`engineering/design-export-audit.md`](engineering/design-export-audit.md) says where each of its
rules went.
