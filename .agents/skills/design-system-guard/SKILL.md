---
name: design-system-guard
description: >
  Project-specific Design System rules for driftlock's Vue frontend and design docs.
  Apply whenever creating, editing, or reviewing any file under `web/**` or
  `docs/design_system/**` — new UI screens, shadcn-vue extensions, custom Vue
  components, design-system docs, tokens, UI kit pages, or feature UI specs in
  `docs/features/ui/**`. The rules enforce token-only styling, shadcn-vue idioms,
  composition over duplication, and reconciliation between `docs/features/ui/` text
  specs and the `docs/design_system/ui_kits/console/` visual contract.
  Pre-commit runs eslint + vue-tsc but does NOT enforce token usage, arbitrary Tailwind
  values, or design-drift — those gaps are what this skill closes. Use this skill
  proactively before generating frontend or design-doc edits, not after a review
  surfaces drift.
---

# Design System Guard — driftlock

Scope: modifying the Vue frontend or Design System docs while keeping them aligned.
For prototyping new mocks or visual artifacts from scratch, use the `driftlock-design`
skill instead.

This file is the **repo authority** for these rules. `docs/design_system/SKILL.md`
(`driftlock-design`) is a Claude Design export and overlaps on precedence/token rules;
when a re-export changes those, update this skill in the same PR so the two never drift.

---

## 1. Sources of truth — read these before changing UI

Read the relevant files from this list before writing any code or docs change.

| Source | Path | What it owns |
| --- | --- | --- |
| Token foundation (runtime) | `docs/design_system/colors_and_type.css` | All CSS custom properties — color, type, spacing, radii, motion |
| Token spec (names + tables) | `docs/design_system/tokens.md` | Semantic token vocabulary, grouped tables |
| Component visual contracts | `docs/design_system/components/` | `badges.md`, `iconography.md`, `layout.md`, `states.md` |
| Token preview cards | `docs/design_system/preview/*.html` | Concrete per-concept spec cards (colors, type, spacing, each component) |
| Visual + interaction contract | `docs/design_system/ui_kits/console/` | High-fidelity React JSX prototype — the canonical visual and flow authority |
| Durable product contract | `docs/features/ui/*.md` | States, edge cases, copy, blast-radius UX, keyboard shortcuts |
| Frontend token bridge | `web/src/styles/tokens.css` | Maps DriftLock tokens to shadcn-vue CSS var names (see §7 of the file) |
| shadcn-vue primitives | `web/src/components/ui/` | Generated; treat as vendored — extend by composition only |
| Custom components | `web/src/components/*.vue` | `StatusBadge`, `DriftBadge`, `AgentPill`, `Pill`, `TypeChip`, `UpdateBadge`, `WorkloadCard`, `NodeCard`, `ContainerCard`, `Copyable`, `StaleMarker`, `EmptyState`, `SkeletonCard`, `ErrorBanner`, `ConfirmDangerDialog`, `CommandPalette`, `InspectDrawer`, `RuntimeDrawer`, `FilterChip`, `SearchInput`, `ActivityRow`, `ActivityListHeader`, `InventoryStrip`, `MaintenanceOpportunity`, `ProblemRow`, `ShortcutOverlay`, `NodeChip` |
| Theme / density toggles | `web/src/composables/useTheme.ts`, `useDensity.ts` | Drive `[data-theme]` / `[data-density]` cascades in `tokens.css` |
| `cn()` helper | `web/src/lib/utils.ts` | `twMerge(clsx(…))` — use everywhere for conditional classes |

The console UI kit (`ui_kits/console/`) is built in React 18 + Babel from CDN; do not
confuse its JSX syntax with the Vue production target. Read it for visual reference
and interaction flow, then translate into Vue + shadcn-vue.

---

## 2. Source-of-truth precedence (mismatch resolution)

When sources conflict, apply this hierarchy — do **not** pick a winner blindly:

1. **`colors_and_type.css` + `tokens.md`** — define the token vocabulary.
2. **`ui_kits/console/`** — defines visual appearance and interaction flows.
3. **`docs/features/ui/`** — defines the durable product contract (states, copy,
   blast radius, edge cases).
4. **`web/`** — is the implementation, never the spec. It loses every conflict.

When `docs/features/ui/` and `ui_kits/console/` disagree:

1. Stop. Do not implement either version silently.
2. Identify which source is stale and why.
3. Update the stale source first.
4. Only then implement.

If you updated a design-system source (`colors_and_type.css`, `tokens.md`,
`components/*.md`, `preview/`, `ui_kits/`, or screenshot-affecting copy), regenerate
committed screenshots: `make docs-screenshots`.

---

## 3. Token rules

These are hard constraints, not style preferences:

- **No raw color literals** (`#hex`, `rgb()`, `oklch()`, `hsl()`) anywhere in `web/**`
  outside `web/src/styles/tokens.css`.
- **No raw numeric design values** for spacing, radii, shadows, font sizes,
  line-heights, z-indexes, durations, or breakpoints — always use the matching
  `var(--space-*)`, `var(--radius-*)`, `var(--shadow-*)`, `var(--text-*)`,
  `var(--lh-*)`, `var(--dur-*)`, `var(--ease-*)`, `var(--z-*)`.
- **No arbitrary Tailwind values** (`bg-[#abc]`, `w-[123px]`, `text-[14px]`,
  `duration-[200ms]`) — if an existing token or a Tailwind utility backed by a CSS
  var can't express the value, a token is missing; add one rather than hardcoding.
- **Existing token compositions** (e.g. `color-mix(in oklch, var(--fg) 8%, transparent)`)
  are preferable to a new named token for one-off surfaces.

### Adding a new token

New tokens are durable API — only add one when an existing token cannot semantically
cover the need and the value will recur across surfaces.

1. Add the CSS custom property to `docs/design_system/colors_and_type.css` with dark
   (`:root`) and light (`[data-theme="light"]`) values.
2. Add a row to the matching table in `docs/design_system/tokens.md`.
3. Mirror the token in `web/src/styles/tokens.css` (sections 2a/2b for theme tokens;
   section 7 if it maps to a shadcn-vue slot like `--background`, `--border`, etc.).
4. Use a semantic name (`--surface-glass`, `--agent-degraded-fg`), never a visual
   one (`--gray-overlay-3`).

---

## 4. Component rules

### Reuse before creating

Search `web/src/components/` and `web/src/components/ui/` before adding anything new.
The existing custom set (listed in §1) covers most product surfaces. When in doubt,
compose two existing components rather than writing a new one.

### shadcn-vue primitives (`web/src/components/ui/`)

These files are generated and eslint-ignored. Treat them as a vendored primitive layer:

- Extend by **composing** them inside a new `<script setup>` component or by passing
  `props`/`slots`.
- Add a new **variant** by editing the existing `class-variance-authority` `variants`
  block (e.g. `buttonVariants` in `Button.vue`) — do not duplicate the whole component.
- Only fork a primitive when its existing variant API genuinely cannot express the
  difference (document why in the component file header).

### Custom components (`web/src/components/*.vue`)

Existing pattern: `<script setup lang="ts">` + `<template>` + scoped `<style>` block
that reads CSS vars directly (`background: var(--ok-bg); padding: 0 var(--space-2-5)`).
Tailwind utility classes are used sparingly and always resolve to tokens via the shadcn
bridge (`bg-card`, `text-foreground`, `border-border`), never raw values.

New custom components must follow this same pattern.

### `cn()` helper

Use `web/src/lib/utils.ts` `cn()` for all conditional class merging. Do not re-implement
`twMerge` + `clsx` inline.

---

## 5. Interaction states

Every interactive or data-bearing surface must account for the relevant states. Reference
`docs/design_system/components/states.md` and `docs/features/ui/error-empty-loading-states.md`.

| State | Notes |
| --- | --- |
| `default` |  |
| `hover` |  |
| `active` |  |
| `focus-visible` | Visible ring via `var(--ring)`; do not hide it |
| `disabled` |  |
| `loading` | Skeleton that **matches the final layout** — never spinner-only on initial load |
| `selected` |  |
| `error` | Use defined error families: connection-lost banner, agent-offline block, action-failed toast with Retry/Report, inline permission-denied |
| `empty` | Reassuring message; CTA must never imply IaC authoring |
| `destructive` | Names blast radius; confirms IaC is untouched |
| `stale` | Stale data is **marked, never hidden** — use `StaleMarker` / `var(--stale-*)` tokens |

**Agent-offline** blocks logs, terminal, restart, prune, and remove on the affected node,
and greys out update badges for all workloads owned by that agent.

---

## 6. Accessibility

- **Semantic HTML first.** ARIA only when native semantics don't cover the role.
- **Keyboard nav** — tab order must follow visual order.
- **Focus-visible** — every interactive element must show `var(--ring)` on
  `:focus-visible`. Do not suppress outline globally.
- **Color + label** — never communicate state with color alone. Always pair with text
  or icon (matches existing `StatusBadge` / `AgentPill` / `DriftBadge` patterns).
- **Reduced motion** — `web/src/styles/tokens.css` §5 already overrides motion durations
  under `prefers-reduced-motion`. Do not bypass it with hardcoded `transition` or
  `animation` property values.
- **Contrast** — verify against both themes; toggle `data-theme="light"` on `<html>`.

---

## 7. Responsive and density

- **Breakpoints** — use existing ones from `docs/features/ui/viewports.md`. Do not
  introduce new media queries outside the established breakpoints.
- **Density** — `[data-density="compact"]` / `[data-density="comfortable"]` cascades are
  defined in `web/src/styles/tokens.css` §4. Honor them; do not hardcode compact-only
  spacing in component styles.
- **Layout patterns** — reference `docs/design_system/components/layout.md` and
  `docs/design_system/ui_kits/console/Shell.jsx` before writing new layout CSS.

---

## 8. Workflow when modifying UI or Design System files

1. **Classify the change.** Is the surface specified in `docs/features/ui/`? Does
   `docs/design_system/ui_kits/console/` have a matching JSX component? Is there a
   `docs/design_system/components/*.md` contract?

2. **Read the relevant sources** from the table in §1.

3. **Search for existing implementations** in `web/src/components/`,
   `web/src/components/ui/`, `web/src/pages/`, `web/src/composables/`, and
   `web/src/layouts/`.

4. **Resolve mismatches** (§2) before writing code. Update stale sources.

5. **Implement using existing tokens and components.** When something new is needed,
   include an explicit justification: which existing option was evaluated, why it was
   insufficient, what semantic name was chosen.

6. **Update specs** when the implementation reveals stale `docs/features/ui/` or
   `ui_kits/console/` content. The markdown spec and the JSX prototype must remain live.

7. **Verify locally:**
   - `npm --prefix web run typecheck`
   - `npm --prefix web run lint`
   - `npm --prefix web run dev` (or `dev:demo`) — test both themes (`data-theme="light"`)
     and both densities.

8. **Summarize reconciliation** — note which file was stale, what changed, what (if
   anything) remains as a follow-up.

---

## 9. Hard don'ts

- Don't hardcode raw design values when a token exists.
- Don't create new tokens for one-off styling — compose existing tokens instead.
- Don't create duplicate components or variants when composition solves the problem.
- Don't treat `web/` as the source of truth when it disagrees with the Design System.
- Don't treat `docs/features/ui/` markdown as visually authoritative when it conflicts
  with `ui_kits/console/` — reconcile first, then implement.
- Don't ignore mismatches between feature specs and the console UI kit.
- Don't change UI without reading the matching design-system sources first.
- Don't ship arbitrary Tailwind values (`[…]`) without marking them `/* TODO: token */`
  and opening a follow-up to add the token.
- Don't bypass shadcn-vue primitives when they are the right abstraction.
- Don't silently change behavior defined by `ui_kits/console/` or `docs/features/ui/`.

---

## 10. Quick checklist before submitting

- [ ] No raw colors, sizes, durations, radii, or shadows — tokens used throughout.
- [ ] No arbitrary Tailwind values unless marked `/* TODO: token */` with a reason.
- [ ] Existing component / variant reused where possible; new ones justified in prose.
- [ ] All required interaction states declared (see §5 table).
- [ ] Keyboard navigation, `:focus-visible`, and reduced-motion respected.
- [ ] Both `data-theme` values verified visually.
- [ ] Mismatches between `docs/features/ui/` and `ui_kits/console/` resolved; stale
      source updated.
- [ ] `npm --prefix web run typecheck && npm --prefix web run lint` clean.
