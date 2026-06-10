---
name: driftlock-design
description: Use this skill to generate well-branded interfaces and assets for DriftLock, either for production or throwaway prototypes/mocks/etc. Contains essential design guidelines, colors, type, fonts, assets, and UI kit components for prototyping a calm, control-room runtime console for Docker Swarm & Compose.
user-invocable: true
---

# DriftLock Design System

> **Provenance:** this file is exported from the Claude Design web UI project. Do not
> hand-edit it in this repo — make changes in Claude Design and re-export, or the next
> export will silently overwrite them. The repo-native rulebook for frontend/design-doc
> edits is `.agents/skills/design-system-guard`; when a re-export changes precedence or
> token rules, update that skill in the same PR.

## 1. Purpose & scope

This skill designs DriftLock artifacts (HTML prototypes, mocks) and maintains the Design System
without internal drift.

If the user invokes this skill without other guidance, ask what they want to build or design,
ask clarifying questions, and act as an expert designer producing HTML artifacts or DS maintenance
edits as needed.

---

## 2. Two operating modes

### Throwaway artifacts (mocks, slides, HTML prototypes)

1. Copy assets from `assets/` into the artifact.
2. `@import` (or `<link>`) `colors_and_type.css` first — it defines every design token.
3. Layer your own styles **on the CSS variables only** — no raw values (see §5).
4. Use `ui_kits/console/` components and `preview/` cards as the reference for visual patterns.
5. Drift rules (§6) still apply: don't introduce hardcoded values even in throwaway work.

### DS maintenance (editing `preview/`, `ui_kits/`, `colors_and_type.css`, or uploaded DS files)

Follow §4–§8 (sources of truth, precedence, token rules, drift rules, workflow) for every change.

---

## 3. Sources of truth — read before changing anything

| Source | Path | What it owns |
| --- | --- | --- |
| Token foundation | `colors_and_type.css` | All CSS custom properties — color, type, spacing, radii, motion. Dark `:root`; `[data-theme="light"]` for light. **Import first in every artifact.** |
| Token spec (names + tables) | `uploads/tokens.md` | Semantic token vocabulary, grouped tables. *In the repo: `tokens.md` sibling to `SKILL.md`.* |
| Component visual contracts | `uploads/components/{badges,iconography,layout,states}.md` | Durable per-component visual and structural contracts. *In the repo: `components/` sibling to `SKILL.md`.* |
| Preview cards | `preview/*.html` | Concrete per-concept spec cards (colors, type, spacing, each component). Secondary to `ui_kits/console/` on appearance. |
| Console UI kit — **canonical UI source of truth** | `ui_kits/console/` | High-fidelity React JSX prototype. Canonical visual + interaction authority. Any drift here leaks straight into the production Vue frontend. |
| Web / landing UI kit | `ui_kits/web/` | Open-source landing / marketing site. |
| Brand assets | `assets/` | `logomark.svg`, `logomark-mono.svg`, `favicon.svg`. |
| Brand + visual narrative | `README.md` | Voice, visual foundations, operational vocabulary, iconography, index. **Read first for any new artifact.** |
| Product spec — UI | `uploads/ui/*.md` | States, copy, keyboard shortcuts, blast-radius UX, theming, viewports. *In repo: `../features/ui/*.md`.* |
| Product spec — observability | `uploads/observability/*.md` | Observability surface spec (logs, metrics, terminal, containers, tasks). *In repo: `../features/observability/*.md`.* |
| Product identity | `uploads/principles.md`, `uploads/product.md` | Guiding principles and product identity. *In repo: `../features/principles.md`, `../features/product.md`.* |

> **Repo readers:** In the local repo, `uploads/`-prefixed paths resolve as siblings to `SKILL.md`
> (`tokens.md`, `components/`) or as `../features/...` for product specs. The skill is written
> from the Claude Design point of view where those files are separate uploads.

---

## 4. Source-of-truth precedence (mismatch resolution)

When sources conflict, apply this hierarchy — do **not** pick a winner silently:

1. **`colors_and_type.css` + `uploads/tokens.md`** — define the token vocabulary.
2. **`ui_kits/console/`** — canonical visual + interaction contract for the real frontend.
3. **`uploads/components/*.md`** — durable per-component visual contracts.
4. **`preview/*.html`** — concrete spec cards; secondary to the console kit on appearance.
5. **`uploads/ui/` + `uploads/observability/`** — product behaviour, states, and copy; not
   authoritative for visual decisions (kit wins there).

When two sources disagree:

1. Stop. Do not implement either version silently.
2. Identify which source is stale and why.
3. Update the stale source first.
4. Only then implement.

---

## 5. Token rules (hard constraints)

- **No raw color literals** (`#hex`, `rgb()`, `oklch()`, `hsl()`) anywhere in `preview/`,
  `ui_kits/`, or HTML artifacts — outside `colors_and_type.css` itself.
- **No raw numeric design values** for spacing, radii, shadows, font sizes, line-heights,
  z-indexes, durations, or easing — always use the matching `var(--space-*)`, `var(--radius-*)`,
  `var(--shadow-*)`, `var(--text-*)`, `var(--lh-*)`, `var(--dur-*)`, `var(--ease-*)`, `var(--z-*)`.
- **Existing token compositions** (`color-mix(in oklch, var(--fg) 8%, transparent)`) are
  preferable to a new named token for one-off surfaces.

### Adding a new token

Only add one when an existing token cannot semantically cover the need and the value will recur
across surfaces.

1. Add the CSS custom property to `colors_and_type.css` — dark (`:root`) and light
   (`[data-theme="light"]`) values.
2. Add a row to the matching table in `uploads/tokens.md`.
3. Use a semantic name (`--surface-glass`, `--agent-degraded-fg`), never a visual one
   (`--gray-overlay-3`).

---

## 6. Internal-drift rules — `preview/` ↔ `ui_kits/console/` ↔ DS docs

### Single direction of authority for values

Tokens flow **from `colors_and_type.css` / `uploads/tokens.md`** into both `preview/` and
`ui_kits/console/`. Neither `preview/` nor `ui_kits/` may hard-code a value when a token
already names it.

### Propagation on token or component change

When a token's value or a component's contract changes, audit and update every reference in
`preview/`, `ui_kits/console/`, `ui_kits/web/`, and `uploads/components/*.md`. The console kit
update is mandatory — never deferred.

### Bidirectional DS ↔ kit sync

- **Kit introduces a new component** (e.g. a date/time picker in `ui_kits/console/`): the DS
  must be updated in the same change — add/update the `uploads/components/*.md` contract, add a
  `preview/*.html` card, and register via `register_assets` (§7).
- **DS-led change** (token, component contract, preview card): reflect the change in
  `ui_kits/console/` in the same edit if the kit uses the affected piece.
- **Workload-card grid** stays a workload-card grid everywhere (per `README.md` "Tables → Cards"
  rule). Do not silently switch workloads to a table.

---

## 7. `register_assets` — surfacing DS pieces in the Claude Design DS tab

Any new file added to `preview/` or `assets/`, or any new `uploads/components/*.md` contract,
must be registered via `register_assets` so it appears in the Claude Design DS tab. When
renaming or removing a DS asset, update the registration in the same change.

This is a Claude Design-specific step with no repo equivalent — it is what makes the asset
discoverable inside Claude Design.

---

## 8. Boy-scout rule — fix drift on sight

**Auto-fix silently** when the drift is small and local: a hard-coded `#hex` / `12px` / `200ms`
value sitting next to the token that already names it, a stale token alias, a component snippet
that has drifted from its `uploads/components/*.md` contract within the file being edited. Fix it
even if it is outside the current task scope.

**Stop and report** when the fix would touch multiple files (drift spanning `preview/` +
`ui_kits/console/` + `uploads/components/`), require a token rename, or risk regenerating
screenshots beyond the current change. List the drift found; ask before fanning out.

Always mention boy-scout fixes in the response summary so the user can audit what changed.

---

## 9. Voice, brand, and component non-negotiables

Full rules live in `README.md` (voice, visual foundations, operational vocabulary, iconography),
`uploads/components/*.md` (badges, states, layout, iconography contracts), and `uploads/tokens.md`
(semantic token reference). Reminders:

- **Dark-first control room.** Light theme is first-class but dark is the default.
- **Status color + text label always.** Never communicate state with color alone.
- **IaC is the source of truth.** DriftLock never implies it can author or own desired state.
- **Image updates are same-reference digest refreshes only** — never call them upgrades.
- When in doubt, open the matching `preview/` card or `ui_kits/console/` component and match it.

---

## 10. Product spec lookup

Consult `uploads/ui/*.md`, `uploads/observability/*.md`, `uploads/principles.md`, and
`uploads/product.md` when a DS task is driven by product behaviour: states, copy, keyboard
shortcuts, blast-radius UX, accessibility, theming, viewports.

These files are **not** authoritative for visual decisions — `ui_kits/console/` wins on
appearance and interaction flow. When a product spec and the kit disagree, reconcile per §4.

---

## 11. Workflow when modifying DS files

1. **Classify the change.** Token, preview card, ui_kit component, component contract, asset.
2. **Read the relevant sources** from the table in §3.
3. **Search for duplicates / references** across `preview/`, `ui_kits/`, and
   `uploads/components/` before adding anything new.
4. **Resolve mismatches** (§4) before writing. Update the stale source first.
5. **Apply using tokens only** (§5). Propagate per §6. Register per §7 if adding a new DS piece.
6. **Run the boy-scout pass** (§8) on every file touched.
7. **Summarise** reconciliations and boy-scout fixes in the response.

---

## 12. Hard don'ts

- Don't hard-code values when a token exists.
- Don't add a one-off token for one surface — compose existing tokens or use `color-mix(...)`.
- Don't change a token or component without propagating to **all** of `preview/`,
  `ui_kits/console/`, `ui_kits/web/` (where used), and `uploads/components/*.md`.
- Don't introduce a component in `ui_kits/console/` without a matching `uploads/components/*.md`
  contract and `preview/*.html` card.
- Don't forget `register_assets` for new DS pieces — they won't appear in the DS tab otherwise.
- Don't silently leave drift between `preview/` and `ui_kits/console/` — fix in-file or report.
- Don't reference production `web/` code; it is not visible in Claude Design.
- Don't treat `preview/` as the visual authority when it disagrees with `ui_kits/console/` —
  reconcile first (§4), then implement.
