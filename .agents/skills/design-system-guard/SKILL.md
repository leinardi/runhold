---
name: design-system-guard
description: >
  Enforces runhold's Design System when changing the Vue frontend or design docs.
  Covers token-only styling (no raw colors, sizes, or arbitrary Tailwind values),
  composing shadcn-vue primitives and variants, interaction states, accessibility,
  and reconciling docs/features/ui specs with the ui_kits/console prototype. Lint
  does not catch token or design drift; this skill does. Use when creating,
  editing, or reviewing anything under web/**, docs/design_system/**, or
  docs/features/ui/**, before writing the change. For prototyping new mocks
  from scratch, read docs/design_system/SKILL.md instead.
---

# Design System Guard — runhold

Scope: modifying the Vue frontend or Design System docs while keeping them aligned.
For prototyping new mocks or visual artifacts from scratch, read
`docs/design_system/SKILL.md` (the `runhold-design` Claude Design export; it is not
installed as a skill, so read the file directly).

This file is the **repo authority** for these rules. `docs/design_system/SKILL.md`
overlaps on precedence/token rules; when a re-export changes those, update this skill
in the same PR so the two never drift.

Two names used throughout:

- **console UI kit** — `docs/design_system/ui_kits/console/`, a high-fidelity React JSX
  prototype and the canonical visual and flow authority.
- **`docs/features/ui/`** — a symlink into `docs/design_system/features/ui/`; either
  path edits the same file.

---

## 1. Sources of truth — read these before changing UI

Read the relevant files from this list before writing any code or docs change.

| Source | Path | What it owns |
| --- | --- | --- |
| Token foundation (runtime) | `docs/design_system/colors_and_type.css` | All CSS custom properties — color, type, spacing, radii, motion |
| Token spec (names + tables) | `docs/design_system/tokens.md` | Semantic token vocabulary, grouped tables |
| Component visual contracts | `docs/design_system/components/` | `badges.md`, `iconography.md`, `layout.md`, `states.md` |
| Token preview cards | `docs/design_system/preview/*.html` | Concrete per-concept spec cards (colors, type, spacing, each component) |
| Visual + interaction contract | console UI kit | Visual appearance and interaction flow |
| Durable product contract | `docs/features/ui/*.md` | States, edge cases, copy, blast-radius UX, keyboard shortcuts |
| Frontend token bridge | `web/src/styles/tokens.css` | Maps runhold tokens to shadcn-vue CSS var names (section 7 of the file) |
| shadcn-vue primitives | `web/src/components/ui/` | Generated; treat as vendored — extend by composition only |
| Custom components | `web/src/components/*.vue` | `ls web/src/components/*.vue` for the full set; key ones: `StatusBadge`, `StaleMarker`, `EmptyState`, `ErrorBanner`, `confirm/ConfirmDialog` |
| Theme / density toggles | `web/src/composables/useTheme.ts`, `useDensity.ts` | Drive `[data-theme]` / `[data-density]` cascades in `tokens.css` |
| `cn()` helper | `web/src/lib/utils.ts` | `twMerge(clsx(…))` — use everywhere for conditional classes |

The console UI kit is built in React 18 + Babel from CDN; do not confuse its JSX syntax
with the Vue production target. Read it for visual reference and interaction flow, then
translate into Vue + shadcn-vue.

---

## 2. Source-of-truth precedence (mismatch resolution)

When sources conflict, apply this hierarchy — do **not** pick a winner blindly:

1. **`colors_and_type.css` + `tokens.md`** — define the token vocabulary.
2. **console UI kit** — defines visual appearance and interaction flows.
3. **`docs/features/ui/`** — defines the durable product contract (states, copy,
   blast radius, edge cases).
4. **`web/`** — is the implementation, never the spec. It loses every conflict.

When `docs/features/ui/` and the console UI kit disagree:

1. Stop. Do not implement either version silently.
2. Identify which source is stale and why.
3. Update the stale source first.
4. Only then implement.

Do not run `make docs-screenshots` or commit regenerated screenshots unless the user asks.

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

Only when no token fits: read [references/adding-a-token.md](references/adding-a-token.md)
before adding one.

---

## 4. Component rules

### Reuse before creating

Search `web/src/components/` and `web/src/components/ui/` before adding anything new.
The existing custom set (§1) covers most product surfaces. When in doubt, compose two
existing components rather than writing a new one.

### shadcn-vue primitives (`web/src/components/ui/`)

These files are generated and eslint-ignored. Treat them as a vendored primitive layer:

- Extend by **composing** them inside a new `<script setup>` component or by passing
  `props`/`slots`.
- Add a new **variant** by editing the existing `class-variance-authority` `variants`
  block (e.g. `buttonVariants` in `ui/button/index.ts`) — do not duplicate the whole component.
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

## 5. States, accessibility, responsive and density

Every interactive or data-bearing surface declares its states (loading as a layout-matching
skeleton, stale marked never hidden, empty and destructive copy that never implies IaC
authoring), shows `var(--ring)` on `:focus-visible`, honors reduced motion and both densities,
and never signals state by color alone. Building or changing an interactive surface? Read
[references/states-a11y-responsive.md](references/states-a11y-responsive.md) first.

---

## 6. Workflow when modifying UI or Design System files

Copy this checklist and tick items as you go:

```text
Design-system change:
- [ ] 1. Classified: spec in docs/features/ui/? matching console UI kit component? components/*.md contract?
- [ ] 2. Relevant sources from §1 read
- [ ] 3. Existing implementations searched
- [ ] 4. Mismatches resolved per §2; stale source updated first
- [ ] 5. Implemented with existing tokens and components; anything new justified
- [ ] 6. Specs updated where the implementation showed them stale
- [ ] 7. Validation clean; both themes and both densities checked
- [ ] 8. Reconciliation summarized
```

1. **Classify the change.** Is the surface specified in `docs/features/ui/`? Does the
   console UI kit have a matching JSX component? Is there a
   `docs/design_system/components/*.md` contract?
2. **Read the relevant sources** from the table in §1.
3. **Search for existing implementations** in `web/src/components/`,
   `web/src/components/ui/`, `web/src/pages/`, `web/src/composables/`, and
   `web/src/layouts/`.
4. **Resolve mismatches** (§2) before writing code. Update stale sources.
5. **Implement using existing tokens and components** (§3, §4, §5). When something new is
   needed, include an explicit justification: which existing option was evaluated, why it was
   insufficient, what semantic name was chosen.
6. **Update specs** when the implementation reveals stale `docs/features/ui/` or console UI kit
   content. The markdown spec and the JSX prototype must remain live.
7. **Validate.** Run every row of the validation matrix in `AGENTS.md` that matches the changed
   paths — for `web/src/**` that is `make verify-web`, then `scripts/check-file-budgets.sh`. Fix
   and re-run until clean. Then run `make frontend-dev` (or `make frontend-demo`) and check both
   themes (`data-theme="light"`) and both densities.
8. **Summarize reconciliation** — note which file was stale, what changed, what (if
   anything) remains as a follow-up.

Before submitting, also confirm: no raw colors, sizes, durations, radii, shadows or arbitrary
Tailwind values; shadcn-vue primitives used where they are the right abstraction; no behavior
defined by the console UI kit or `docs/features/ui/` changed silently.
