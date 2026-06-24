# Runhold Design System — Improvement Review · June 2026

A "boy-scout cleanup" review of the design system and console UI kit, focused on
consistency, completeness, maintainability, and production readiness
(Vue 3 + TypeScript + Tailwind + shadcn-vue). Items marked **✅ fixed in this
pass** were applied directly; everything else is a recommendation with
implementation notes.

> **Status update · June 12 2026:** every roadmap item below — including the
> "nice to have" and "later / optional" tiers — has now been implemented. §3–§7
> entries are annotated with what shipped; §8 is fully checked off.

---

## 1. Executive summary

The system is in strong shape: tokens are disciplined (no raw hex anywhere
outside the foundation file), status semantics are unusually well thought out
(amber offline, violet release, policy-outcome update badges), and prior review
passes have left the kit largely drift-free. The remaining problems were of
three kinds:

1. **Duplication as a drift engine.** Preview spec cards hand-copied component
   CSS instead of sharing one definition. This had already produced real drift:
   `Paused` rendered **warn** in the console but **neutral** in the spec card,
   and the type chip was 20px in the product but 22px in its own spec card.
   → Fixed by extracting a canonical `badges.css` (the buttons.css precedent)
   consumed by both the kit and seven preview cards.
2. **Documented-but-unimplemented tokens.** Density tokens and the `--z-*`
   scale were promised by `tokens.md` / `SKILL.md` but did not exist in CSS;
   z-indexes were raw magic numbers; the Settings density control was a dead
   mock. → Fixed: tokens defined, consumed, and the density selector wired.
3. **Broken single entry point.** `styles.css` claimed to be the one-import
   entry but silently omitted `maintenance.css`. → Fixed.

One semantic bug mattered most: the system conflated **docker-pause** (calm,
intentional) with **a Swarm update/rollback stopped by its failure ratio**
(needs attention) under one "Paused" badge. These are now two distinct badges
(`Paused` neutral · `Update paused` warn) across data, kit, spec card, and the
badges contract doc.

---

## 2. Critical fixes

### 2.1 `styles.css` did not actually bundle the system — ✅ fixed

- **Problem:** the documented single entry point omitted
  `ui_kits/console/maintenance.css`; any consumer linking `styles.css` got
  unstyled maintenance rows, dry-run sheets, and the job editor.
- **Why it matters:** the first thing a production integrator does is import
  the entry stylesheet; a silent gap there erodes trust in everything else.
- **Fix applied:** `styles.css` now imports buttons → badges → pickers →
  console → maintenance in cascade order.
- **Files:** `styles.css`.

### 2.2 One status word, two meanings: "Paused" — ✅ fixed

- **Problem:** `STATUS_BADGE.paused` rendered **warn** in the console (because
  the only data using it was a rollback stopped by `max_failure_ratio`), while
  the spec card and `components/badges.md` defined Paused as **neutral**
  ("intentionally stopped — no failure implied").
- **Why it matters:** operators must never read a stalled, partially-failed
  rollback as a calm docker-pause — or vice versa. This is exactly the kind of
  state honesty Runhold's principles demand.
- **Fix applied:** split the vocabulary — `paused` (neutral · ⏸ `Paused`) and
  `update-paused` (warn · ⏸ `Update paused`). The `payments` mock workload,
  the forensics panel, the in-flight action guard, the spec card, and
  `components/badges.md` all use the new key.
- **Files:** `common.jsx`, `data.js`, `WorkloadDetail.jsx`,
  `preview/status-badges.html`, `components/badges.md`.
- **Implementation note (Vue):** keep `update-paused` as a distinct enum value
  in the workload status type; map both to a single `<StatusBadge>` with a
  variant table, exactly as `STATUS_BADGE` does.

### 2.3 Preview cards duplicated component CSS — drift engine — ✅ fixed

- **Problem:** `.pill`, `.sbadge`, `.ubadge`, `.badge`, `.typechip`, `.stale`,
  `.chip`, `.qa/.iconact` were each defined twice (console.css + a hand copy
  per preview card). Two real divergences had already accumulated (Paused
  color; typechip 22px/12px vs 20px/11px).
- **Fix applied:** new **`ui_kits/console/badges.css`** — the canonical status
  & indicator vocabulary, imported by `console.css` and linked by
  `status-pills`, `status-badges`, `update-badges`, `drift-badges`,
  `agent-status`, `type-chips`, and `table` preview cards. Local copies
  deleted; pill markup normalised to the kit's `.d` dot element. Follows the
  existing `buttons.css` precedent.
- **Implementation note:** in production each of these becomes one small Vue
  component (Badge/Chip primitives composed from shadcn-vue `Badge`); the
  single-source CSS file is the contract to translate.

### 2.4 Documented tokens that didn't exist (density, z-scale) — ✅ fixed

- **Problem:** `tokens.md` and `theming-and-i18n.md` specified
  `density.row-height / cell-padding-y / section-gap` ("hard-coded pixel
  values… are not allowed") and `SKILL.md` §5 mandated `var(--z-*)` — but
  neither existed in `colors_and_type.css`. The Settings → Appearance density
  radiogroup was a non-functional mock (`aria-checked` hard-coded). Z-indexes
  were raw scattered numbers (20/30/40/41/50/51/60/79/80/200).
- **Fix applied:**
    - `colors_and_type.css` §2f: `--density-row-height` (48→36px),
      `--density-cell-padding-y` (12→8px), `--density-section-gap` (24→16px),
      scoped under `[data-density="compact"]`.
    - Consumed by `.tbl td`, `.tbl .rowhead`, `.dash-section`, and the table
      spec card. App state + the Settings radiogroup are now wired
      (`data-density` on the root).
    - §3 z-scale: `--z-sticky/tooltip/popover/overlay/toast/nav/skip-link`;
      every app-layer z-index in `console.css`, `pickers.css`, and `site.css`
      now references it (paired elements via `calc(±1)`).
- **Implementation note (Tailwind):** map 1:1 into `theme.extend.zIndex` and
  CSS variables; density becomes a `data-density` variant
  (`compact:[&_td]:py-2` or var-driven padding, as here).

---

## 3. High-impact improvements

### 3.1 Remaining raw values tokenized — ✅ fixed

- Dark-card inset top light → `--card-highlight` / `--card-highlight-hover`
  (transparent in the light theme), replacing the last raw `oklch()` literals
  in `console.css`.
- Marketing wash in `site.css` → `color-mix(in oklch, var(--primary) 10%, …)`
  / `var(--release) 6%` so the only permitted gradient now tracks the brand
  tokens.
- Skeleton placeholder radii in `common.jsx` (`borderRadius: 6` — an
  off-scale value; the radius scale is 5/7) → `var(--radius-sm)` /
  `var(--radius-full)`. Toast offsets `20px` → `--space-5`; popover offsets
  `6px` → `--space-1-5`.

### 3.2 Stale documentation aligned with the canonical kit — ✅ fixed

`components/badges.md` had drifted badly from the implementation it claims to
govern: wrong update-badge hues (said warn/release; the kit deliberately uses
info/neutral), wrong drift-badge icons (`triangle-alert` vs the actual
`undo-2`/`wifi-off`), wrong anatomy (16px icons, `--text-sm 500` vs the real
condensed-caps 11px/600), wrong typechip radius. Rewritten from the kit,
including the *rationale* rows ("Update available is info, not warn — an
applicable refresh is an opportunity, not a problem"). The root README's
**fonts caveat was factually wrong** (claimed Google-Fonts-only; the woff2
files are self-hosted in `assets/fonts/`) — corrected, and `tokens.md` +
`components/` were added to the repo index.

### 3.3 Consolidate the remaining per-card CSS copies — ✅ fixed

`inputs.html`, `loading-skeleton.html`, `empty-states.html`,
`error-states.html`, `digest-card.html`, `workload-card.html` carried local
copies of `.input`, `.card`, `.skel`, `.empty`, etc. Extracted two canonical
files following the buttons.css/badges.css precedent:

- **`ui_kits/console/inputs.css`** — field/label/input shell, sizes, focus
  ring, and the new invalid/help contract (4.3).
- **`ui_kits/console/surfaces.css`** — card/panel, skeleton (+ shimmer/indet
  keyframes), empty state, banner family, agent-unreachable block, toast.
  Both are `@import`ed by `console.css` and linked directly by the six cards;
  all local copies deleted. The empty/error cards' bespoke buttons now use the
  kit `.btn` (buttons.css); workload-card's badge vocabulary now comes from
  badges.css (incl. `.cardact`, which moved there with the quick-action family).

### 3.4 Keyboard-accessible disabled-action reasons — ✅ fixed

`.has-tip` tooltips were hover-only and the disabled buttons inside used
`pointer-events: none`/`disabled`, so keyboard and screen-reader users never
got the *reason* an action is blocked. Implemented as recommended via a new
`<BlockedBtn>` primitive (common.jsx): the control stays focusable
(`aria-disabled="true"`, never `disabled`), the tip shows on `:focus-within`
as well as hover, and the reason is mirrored via `aria-describedby` +
`role="tooltip"`. All disabled-with-reason call sites route through it
(`ActionBtn`, `ProgressBtn`, workload/node/container card quick actions,
Resources remove, Maintenance dry-run); `buttons.css`/`badges.css` neutralise
hover states for `[aria-disabled="true"]` instead of removing pointer events.
shadcn-vue's Tooltip (Reka UI) supports focus-triggered tooltips out of the
box — this maps cleanly.

### 3.5 `Copyable` is not a control — ✅ fixed

The copy affordance rendered as a `<span title="Copy">` — not focusable, not
announced. Now a real `<button aria-label="Copy …">` in the tab order: it
copies the **full** value via an optional `value` prop (display string stays
truncated — §7.2), confirms with a copy→check glyph swap and a visually
hidden `aria-live="polite"` status, and the toast stack itself is now a
polite live region so `CopyableId`'s toast confirmations are announced too.

### 3.6 Non-clickable rows shouldn't claim `cursor: pointer` — ✅ fixed

`.tbl tbody tr:hover { cursor: pointer }` applied to every table, including
ones whose rows don't navigate. The pointer **and** the hover wash now live on
the existing `.rowlink` opt-in class only; the `cursor: default` workarounds
scattered through Resources/NodeDetail were deleted as obsolete.

---

## 4. Missing components

The workflow coverage is unusually complete (preflight, drawer, palette,
pickers, skeleton/empty/error, forensics, timeline). What's genuinely missing:

### 4.1 Pagination / load-more (Activity, run history) — ✅ added

- **Shipped:** `.pager` footer contract in console.css + two components:
  `<Pager>` (common.jsx) — range label (`1–50 of 1,204`, mono tabular) +
  prev/next `.iconact` controls, used by the Maintenance job detail run
  history — and the `.pager.stream` variant on Activity: a centered
  "Load older" ghost button that grows the list, keeps existing rows while
  loading behind the slim `.progress-top` bar (never a spinner), and ends
  with a `.pg-end` "Beginning of log · first entry …" marker.
- **shadcn-vue:** `Pagination` primitive + TanStack Query
  `useInfiniteQuery`; prefer cursor-based "Load older" for logs.

### 4.2 Sortable column header — ✅ added

- **Shipped:** `<SortTh>` + `sortRows` (common.jsx) and the `.th-sort` contract
  in console.css — the whole `th` content is one button, `aria-sort` lives on
  the `th`, unsorted columns reveal a faint `arrow-up-down` glyph on
  hover/focus, and the active sort glyph is the only `--primary` element in
  the header. Cycle: unsorted → asc → desc → unsorted. Wired across all five
  Resources tabs (name/driver/used-by/size columns).

### 4.3 Form validation message row — ✅ added

- **Shipped:** in the new canonical `inputs.css` — `.input.invalid` (border
  `--danger-border`, danger focus ring) + caption rows `.fmsg` (12px
  `circle-alert` + `--text-caption` in `--danger-fg`) and `.fhelp` (neutral
  guidance), linked via `aria-describedby` + `aria-invalid`. Live in the job
  editor: a prune age filter under 24h gets the invalid border, an explanatory
  `.fmsg` with `role="alert"`, and a disabled Create button. The inputs spec
  card shows both states.
- **shadcn-vue:** matches `FormField`/`FormMessage` (vee-validate) directly.

### 4.4 Diff / before-after view (IaC safety) — ✅ added (inline variant)

- **Shipped:** the refresh / force-refresh preflights now render a compact
  running → resolved diff (`.pf-diff`) reusing the forensics
  `.digline`/`.hash declared|diff` vocabulary, with a "reference … —
  unchanged" caption making "refresh, not upgrade" scannable. The full-panel
  forensics variant already existed on Workload Detail (declared / running /
  remote); the two now share one visual vocabulary.

### 4.5 Time-relative timestamp component — ✅ added

- **Shipped:** `<RelTime>` (common.jsx) — renders the relative form in mono
  with the absolute form in `title` and a machine-readable
  `<time datetime>`; `.reltime` adds `cursor: help`. Activity rows use it
  (mock data now carries `rel` alongside `t`), so the rel↔abs convention has
  one implementation.

---

## 5. Token cleanup

| Change | Status | Reasoning |
| --- | --- | --- |
| `--density-row-height` / `--density-cell-padding-y` / `--density-section-gap` + `[data-density="compact"]` scope | ✅ added | Documented contract existed with no implementation; density selector was dead UI. |
| `--z-sticky/tooltip/popover/overlay/toast/nav/skip-link` | ✅ added | `SKILL.md` mandated `var(--z-*)`; 14 raw z-indexes replaced across 3 files. |
| `--card-highlight`, `--card-highlight-hover` | ✅ added | Last raw `oklch()` literals in kit CSS; theme-aware (transparent in light). |
| Site wash → `color-mix` on `--primary`/`--release` | ✅ changed | Brand-tracking instead of frozen literals. |
| `borderRadius: 6` in Skeleton | ✅ removed | Off-scale value (scale is 3/5/7/10/14); now `--radius-sm`. |
| `tokens.md`: documented §2e overlay utilities (`--scrim`, `--surface-glass`, `--edge-shadow`, `--fg-on-solid`, `--danger-solid-hover`) | ✅ added | They existed in CSS but not in the canonical reference — invisible to a Vue implementer. |
| **No renames, no removals.** | — | Existing names map cleanly to the shadcn-vue variable conventions via the §2d aliases; churn would cost more than it buys. |

Token count: 218 → 235, all validated by the DS compiler (no unclassified
tokens, no unresolved font sources).

---

## 6. Component consistency cleanup

- **Badges / pills / chips** — ✅ consolidated into `badges.css` (see 2.3).
  One height system survives review: pill/sbadge 22px · ubadge/badge 21px ·
  typechip 20px · stale 18px — intentional hierarchy (headline > condition >
  metadata), now stated in one file instead of eight.
- **Status badge "Paused"** — ✅ split into Paused/Update paused (see 2.2).
- **Type chip sizing** — ✅ spec card now shows the canonical 20px base +
  `.lg` 24px instead of an invented 22px middle size.
- **Toolbars** — consistent: top bar 54px; all three drawer toolbars share the
  49px min-height contract; dense controls are uniformly 28px; filter bars
  30px. No action needed.
- **Tables** — `.tbl` is the single contract (sticky caps header, hairline
  rows, no zebra, right-aligned `.num`, pinned `.col-actions`, mobile
  `.flip`); cell padding now density-aware. `.act-row` and `.maint-row` are
  sanctioned density variants and now track `--density-cell-padding-y` at
  ±one step (`calc()`), so Compact applies everywhere. ✅
- **Cards** — `.card`/`.wcard`/`.ncard`/`.ccard` share one
  surface/border/radius/highlight vocabulary; verified consistent.
- **Dialogs** — one `.modal` shell for confirm/dry-run/job-editor with
  bottom-sheet behaviour on mobile; destructive flows all route through the
  preflight. Consistent.
- **Empty/error/loading** — one `Empty`, one `Skeleton`, banner family
  (release/warn/danger), `.block` agent-offline unit. Consistent.

---

## 7. Product-specific recommendations

1. **Prune preflight: show age cutoffs.** ✅ The dry-run sheet now states the
   policy that produced the numbers under the blast radius (`.dr-policy`):
   "only objects unused ≥ 168h · named volumes excluded · dangling images
   only" — operators audit the *policy*, not just the outcome.
2. **Digest copy must always copy the full digest.** ✅ `Copyable` takes a
   `value` prop (full value) separate from the display `text`; `CopyableId`
   already copied the untruncated `value`. Both confirm via live region/toast.
3. **Terminal: surface session recording policy.** ✅ The terminal drawer
   status bar now states "session recorded to the audit log" at open, with the
   start/attach/close detail in its tooltip.
4. **Logs: timezone affordance.** ✅ A `.tz-badge` ("UTC") sits in the logs
   toolbar next to the range picker and in the Activity filter bar, so pasted
   excerpts are unambiguous.
5. **Schedules: show both cron and human form.** ✅ Jobs carry a `cron` field;
   Maintenance list rows show `0 2 * * * · Daily · 02:00 UTC`, the job detail
   pairs both in Cadence, and the job editor previews the cron form live as
   the cadence/day/time controls change.
6. **Connection-lost banner: countdown.** ✅ `<RetryCountdown>` renders
   "retry in 4s · attempt 3" (mono, tabular) in the offline banner, with
   doubling backoff capped at 16s — honest about retry behaviour.

---

## 8. Prioritized roadmap

### Must fix now — ✅ all done in this pass

- [x] `styles.css` imports the full system (maintenance.css).
- [x] Paused vs Update-paused vocabulary split (data + kit + card + doc).
- [x] Canonical `badges.css`; preview cards consume it (7 cards de-duplicated).
- [x] Density tokens defined, consumed, selector wired.
- [x] Z-scale tokens; all app-layer z-indexes tokenized.
- [x] `components/badges.md`, `tokens.md`, READMEs re-synced with reality
  (incl. the incorrect fonts caveat).

### Should fix soon — ✅ all done (June 12 pass)

- [x] Focus-visible + `aria-describedby` reasons on disabled actions (3.4).
- [x] `Copyable` as a real button with announced confirmation (3.5).
- [x] `cursor: pointer` only on `.rowlink` rows (3.6).
- [x] Pagination/load-older for Activity + run history (4.1).
- [x] Input invalid/help message contract (4.3).

### Nice to have — ✅ all done (June 12 pass)

- [x] Extract `inputs.css` / `surfaces.css` for the remaining preview-card
  copies (3.3).
- [x] Sortable column header affordance (4.2).
- [x] Wire `.act-row` / `.maint-row` to the density tokens.
- [x] `<RelTime>` timestamp component (4.5).

#### Later / optional — ✅ all done (June 12 pass)

- [x] Declared→resolved diff view in preflights (4.4).
- [x] Terminal recording notice, prune-policy disclosure, cron+human schedule
  pairing, reconnect countdown (§7).
