# Design export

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
[`design-sync`](../../.agents/skills/design-sync/SKILL.md) skill downloads both artifacts with the
claude-artifacts tools, imports them, and commits the diff; it also holds the publish procedure for
a batch of fixes, which the maintainer approves batch by batch. Until a fix is published, it is a
note in [`notes/design-system-upstream.md`](notes/design-system-upstream.md).

**Tokens.** `web/src/styles/tokens.css` stays the app's stylesheet. It defines every design token
with the design's value, and the tokens only the app has, which `scripts/design-import.mjs` names
(the agent and badge palettes, the shadcn-vue bridge, the modal sizes, the layout constants). A new
design token is added upstream first (`design-system-guard`).

**Precedence.** [`decisions.md`](../features/technical-stack/decisions.md) wins over both the design
and the spec. On how the console looks, the design wins; on behavior and copy, and on the
accessibility requirements, [`features/`](../features/README.md) wins. The console is the
implementation and loses every conflict.

**Demo parity.** The harness ([`demo-parity.md`](demo-parity.md)) serves the
snapshot's boards on the cached canvas runtime and compares them with the Vue demo, on demand.

**History.** Until 2026-12-01 `docs/design_system/` mirrored a Claude Design export, set aside
then; the last commit with the complete export is `90085d42`.
[`history/design-export-audit.md`](history/design-export-audit.md) says where each of its
rules went.
