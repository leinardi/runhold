# Runhold Design System — Improvement Review · September 2026

A "boy-scout cleanup" review of the design system, console UI kit, and — with
particular attention this round — the **web/landing kit**, which had received
much less review scrutiny than the console. Same lens as the June 2026 pass:
consistency, completeness, accessibility, density/responsiveness, doc↔CSS
drift, and production readiness (Vue 3 + TypeScript + Tailwind + shadcn-vue).
Items marked **✅ fixed in this pass** were applied directly; everything else
is a recommendation with implementation notes.

---

## 1. Executive summary

The June pass held up well under fresh-eyes verification: all six surfaces it
touched (Activity load-older, sortable Resources headers, the run-history
pager, cron + human schedules, the input-validation contract, the preflight
diff, keyboard-reachable disabled-action reasons) behave as documented in both
themes and at compact density. Two real defects surfaced under verification
(§2.1, §2.2) and were fixed.

The systemic findings of this round were of two kinds:

1. **The web kit was a parallel design system.** `site.css` was the single
   largest token-rule violator in the repo (50+ raw font sizes, weights,
   trackings, line-heights, and spacing values — including an off-scale 52px
   headline), it **redefined `.btn`** (which, because `styles.css` imports
   `site.css` last, silently clobbered the canonical button contract for any
   single-import consumer), and it hand-copied the status/drift badge
   vocabulary as `.sbadgep`/`.driftp` — which had already drifted from
   `.sbadge`/`.badge` (21px/10px/`.04em` vs the canonical 22px/`--text-micro`/
   `--tracking-caps-tight`). All three are exactly the failure modes the June
   pass eliminated from the console. → Fixed wholesale (§3).
2. **The June components shipped without spec cards, and two hand-copies
   survived.** `preview/table.html` still carried a private copy of the `.tbl`
   contract and `preview/digest-card.html` a private copy of the forensics
   vocabulary (both already measurably divergent from the kit). → Extracted
   two new canonical files — `tables.css` and `forensics.css` — on the
   badges.css precedent, and added five new spec cards (§4).

One cascade landmine mattered most: `styles.css` bundled `preview/card.css`,
whose job is to pad and recolor `<body>` for spec-card framing — any consumer
linking the documented single entry point inherited spec-card body padding.
Removed (§2.3).

---

## 2. Critical fixes

### 2.1 Job editor / dry-run sheet collapsed at short viewports — ✅ fixed

- **Problem:** `.je-body` and `.dr-body` are column-flex containers with
  `max-height` + `overflow: auto`. Flex children shrink **before** a flex
  container overflows, so at short viewports (≤ ~768px tall) the editor's
  inputs squished to hairlines: the Scope segmented control rendered as a 2px
  line and the entire Prune policy block (the invalid-input contract's home!)
  collapsed out of view instead of scrolling.
- **Why it matters:** the validation contract (June 4.3) was unreachable on
  exactly the laptops the 56vh cap exists for; the editor looked broken.
- **Fix applied:** `.dr-body > *, .je-body > * { flex: none; }` — children of
  a column-flex scroller must never flex-shrink.
- **Files:** `ui_kits/console/maintenance.css`.
- **Implementation note (Vue/Tailwind):** in any `flex flex-col max-h-*
  overflow-auto` sheet body, give children `shrink-0` — or use `display:
  block` for scroll bodies. This applies to the shadcn-vue `DialogContent`
  scroll area too.

### 2.2 `BlockedBtn`'s `tip-end` modifier was styled nowhere — ✅ fixed

- **Problem:** `<BlockedBtn tipEnd>` emits `.has-tip.tip-end`, but no rule for
  `.tip-end` existed in any stylesheet — call sites asking for end-anchored
  tips silently got centered ones (which is what the table-column anchoring
  override exists to prevent: centered tips overshoot scroll containers and
  manufacture phantom scrollbars).
- **Fix applied:** `.has-tip.tip-end .tip { left: auto; right: 0; transform:
  none; }`, defined with the (relocated, §4.1) `.has-tip` pattern in
  buttons.css.
- **Implementation note:** in shadcn-vue this is `<TooltipContent
  align="end">` — the prop exists; wire it to the same call sites.

### 2.3 `styles.css` bundled the spec-card framing shell — ✅ fixed

- **Problem:** the single entry point imported `preview/card.css`, which sets
  `body { padding: var(--space-6); background: …; }`. A consumer app linking
  `styles.css` (the documented integration path) inherited 24px of body
  padding around its app shell. The spec cards don't even use `styles.css` —
  they link `card.css` directly.
- **Fix applied:** removed from the bundle, with a comment explaining why it
  must never return; import order now mirrors the console kit's own load
  order (console → maintenance → pickers, with the canonical component files
  riding along via console.css's imports).
- **Files:** `styles.css`.

### 2.4 `site.css` redefined `.btn` — cascade clobber via the entry point — ✅ fixed

- **Problem:** the landing defined its own `.btn` (38px, 13.5px, a `ghost`
  variant restyled as a bordered secondary) at the same specificity as
  buttons.css. `styles.css` imports `site.css` **last**, so a single-import
  consumer got marketing buttons in the console: `.btn.sm` 32px instead of
  28px, `.btn.ghost` opaque instead of transparent.
- **Why it matters:** June 2.1 established the entry point as a trust
  surface. A cascade clobber is worse than a missing import — it corrupts
  silently and only in bundled contexts, so kit-level QA never sees it.
- **Fix applied:** the local `.btn` block is gone. `ui_kits/web/index.html`
  links the canonical `buttons.css`; the hero CTAs use a new sanctioned
  `.btn.lg` (38px) marketing size defined **in buttons.css**; the nav CTA
  uses the canonical `.sm`; the old bordered "ghost" is the canonical
  `.btn.secondary`, which is what it visually was.
- **Files:** `ui_kits/web/site.css`, `ui_kits/web/index.html`,
  `ui_kits/web/Landing.jsx`, `ui_kits/console/buttons.css`.
- **Implementation note (Vue):** one `<Button>` component with a
  `size="lg"` variant (CVA), consumed by both site and console packages —
  never a second button implementation in the marketing app.

---

## 3. The web kit, brought into the system

### 3.1 `site.css` tokenized end-to-end — ✅ fixed

50+ raw values replaced with tokens: every `font-size` now sits on the strict
type scale (`13.5px`/`12.5px`/`11.5px` half-steps → `--text-sm`/
`--text-caption`/`--text-micro`; the off-scale **52px** hero → `--text-6xl`
48px, mobile 38px → `--text-5xl`), every `font-weight: 600/500` →
`--weight-semibold/medium`, every `letter-spacing` → `--tracking-*`, every
`line-height` → `--lh-*`, and every margin/padding/gap onto the `--space-*`
grid. Raw values that remain are layout anatomy only (container max-widths,
component heights like the 60px nav — same sanction as the console's 54px
topbar).

- **Implementation note (Tailwind):** with the tokens mapped into
  `theme.extend`, the landing needs zero arbitrary values (`text-[13.5px]`
  must not survive translation).

### 3.2 Hand-copied badge vocabulary deleted — ✅ fixed

`.sbadgep`/`.driftp` (drifted: 21px tall, 10px, `.04em`, ad-hoc padding) →
the product-preview mock now renders the real `.sbadge ok` and `.badge drift`
from badges.css. The marketing screenshot of the product can no longer
contradict the product.

### 3.3 Visual polish while in there — ✅ fixed

- The hero eyebrow could wrap to two lines (`white-space: nowrap` added).
- The mini-console mock inherited the hero's `text-align: center`, centering
  its image refs and heading; `.cprev` now resets to left — data reads like
  data.
- `Landing.jsx` rendered static feature copy through
  `dangerouslySetInnerHTML` to carry one `&amp;`; replaced with plain text.

### 3.4 Web kit — remaining recommendations

- The landing hard-codes `data-theme="dark"`. Acceptable for marketing (dark
  is the brand default), but if a light variant is ever wanted, the kit is
  already token-clean — flipping the attribute works today. Decide
  deliberately; don't let it happen by accident.
- The local `Icon` helper wraps each SVG in a `<span>`, so child-combinator
  rules like `.sbadge > svg` don't apply; sizes come from explicit `size=`
  props instead. Harmless here, but in production use `lucide-vue-next`
  (bare `<svg>`) so the canonical CSS applies unmodified.

---

## 4. Killing the last hand-copies (spec cards + extractions)

### 4.1 Two new canonical CSS files — ✅ added

On the buttons.css/badges.css/inputs.css/surfaces.css precedent:

- **`ui_kits/console/forensics.css`** — the digest & diff vocabulary:
  `.digest`/`.digline`/`.tag`/`.hash declared|same|diff`/`.arrow` plus the
  compact preflight `.pf-diff`/`.pf-diff-ref`. `preview/digest-card.html` had
  a private copy that had **already drifted** (tag column 64px vs 62px, row
  gap `--space-3` vs `--space-2-5`, a bespoke 30px button); the kit's values
  win per SKILL §4. The card now also shows the preflight's running→resolved
  variant, so the "one vocabulary, two sizes" rule (June 4.4) is visible.
- **`ui_kits/console/tables.css`** — the `.tbl` data-table contract
  (density-aware cells, opt-in `.rowlink`, `.rowhead`), the sortable header
  (`.th-sort`), the pager family (`.pager`, `.stream`, `.pg-end`), `.reltime`,
  and `.tz-badge`. `preview/table.html` had carried a private `.tbl` copy
  since before June — the same drift engine June 2.3 retired for badges — and
  the table card now links the canonical file like every other card.
  Console-only behaviours (pinned `.col-actions`, `.tbl-wrap` scroll shadows,
  mobile `.flip`) stay in console.css as *extensions*, never restatements.

The `.has-tip` disabled-reason tooltip pattern moved from console.css into
**buttons.css** (every consumer wraps a `.btn`/`.iconact`/`.cardact`; preview
cards can now load it without the app shell), and the `.conn-lost` strip moved
into **surfaces.css** with the rest of the banner family. console.css now
imports six canonical component files and only extends them.

### 4.2 Spec cards for the June components — ✅ added

Five new cards, all linking canonical CSS (zero local component rules, per
the badges.css convention):

| Card | Shows | Canonical CSS |
| --- | --- | --- |
| `preview/pagination.html` | table pager · stream "Load older" · loading w/ `.progress-top` · `.pg-end` marker | tables, badges, buttons, surfaces |
| `preview/sortable-header.html` | unsorted (hover-reveal) → asc → desc, `aria-sort`, numeric right-align | tables |
| `preview/reltime.html` | `<RelTime>` rel↔abs contract + `.tz-badge` | tables |
| `preview/blocked-action.html` | `.has-tip` reason tip (forced visible), `.tip-end`, resting state, ARIA contract | buttons, badges |
| `preview/reconnect-countdown.html` | `.conn-lost` strip with a **live** doubling-backoff countdown | surfaces |

One correction to the known-gaps list: the **input invalid/help states already
had spec coverage** — `preview/inputs.html` has shown `.invalid` + `.fmsg` +
`.fhelp` since June (4.3). No second card was added; one concept, one card.

### 4.3 Docs re-synced with the kit — ✅ fixed

- `components/states.md` said the connection-lost banner is **amber**; the
  kit renders it in the **danger** family. The kit wins (the controller link
  is Runhold's own lifeline — a harder failure than one stale agent, which
  stays amber). Doc corrected, and the reconnect-countdown + `<BlockedBtn>`
  contracts are now written down where states live.
- `components/layout.md` § Tables now documents `.rowlink` opt-in hover,
  density-aware cells, the sortable header, the pager family, and the
  timestamp affordances — each pointing at its spec card.
- `ui_kits/console/README.md`'s file table predated even the June
  extractions (it claimed console.css "imports buttons.css and badges.css
  first" and listed neither inputs.css nor surfaces.css). Rewritten to list
  all six canonical files.
- `styles.css`'s header claimed "six CSS files"; rewritten (§2.3).

---

## 5. Verification of the June pass (fresh eyes)

Checked in both themes and at compact density at 1280×720:

- **Activity** — Load older grows 1–8 → 12 of 12 while existing rows stay
  put; the `.pg-end` "Beginning of log" marker appears at the end; `UTC`
  tz-badge present. ✅
- **Resources** — header cycle unsorted → asc → desc works on all tabs;
  `aria-sort` follows; the active glyph is the only primary element in the
  header. ✅
- **Maintenance job detail** — run-history `<Pager>` pages correctly
  (`1–3 of 4` ↔ `4–4 of 4`, prev/next disable at bounds); cron + human
  cadence pair in the header, Schedule card, and the editor's live preview
  (`0 2 * * * — Daily · 02:00 UTC`). ✅
- **Job editor** — prune age `< 24h` sets the invalid border, renders the
  `.fmsg` with `role="alert"` via `aria-describedby`/`aria-invalid`, and
  disables Create. ✅ (after the §2.1 fix made the policy block reachable at
  short viewports)
- **Refresh preflight** — running → resolved `.pf-diff` with the
  "reference … — unchanged" caption renders in both refresh and
  force-refresh flows. ✅
- **Disabled-action reasons** — `aria-disabled` + `aria-describedby` +
  `role="tooltip"` wiring confirmed in the DOM; `:focus-within` rule present
  (hover/focus pseudo-states verified by inspection — the capture harness
  can't hold focus). ✅, with the `tip-end` defect found and fixed (§2.2).

---

## 6. Token & a11y spot-checks

| Check | Result |
| --- | --- |
| Raw color literals outside `colors_and_type.css` | none (the web wash composes `color-mix` on brand tokens) |
| Raw type/spacing values, console kit | clean — one borderline case: `.speckip .cv.redacted { letter-spacing: 0.12em }`, a deliberate redaction texture; see §8 |
| Raw type/spacing values, web kit | **was ~50 violations → 0** (§3.1) |
| `aria-sort`, `aria-disabled`, `aria-describedby`, `role="alert"`/`"tooltip"`/`"status"` | present at every June call site |
| Focus ring | global `:focus-visible` + self-sufficient ring in buttons.css; `.je-input.invalid` swaps to the danger ring |
| Reduced motion | global kill switch + `[data-reduce-motion]`; the new cards' only animations (shimmer, countdown) are canonical or content |
| Density | `.tbl`, `.act-row` (−1 step), `.maint-row` (+1 step) all track `--density-cell-padding-y`; verified visually in compact |
| Token count | 235, unchanged — **no new tokens were needed for any fix in this pass** (a good sign for scale coverage) |

---

## 7. Component consistency

- **Buttons** — one contract again (§2.4); size set is now sm 28 · default
  34 · lg 38 with one home. ✅
- **Badges** — one vocabulary again, marketing included (§3.2). ✅
- **Tables** — one contract, kit + card (§4.1); app-level pinning/flip layer
  on top. ✅
- **Forensics** — one vocabulary at two sizes (panel / preflight), kit +
  card. ✅
- **Banner family** — conn-lost now lives with banner/agent-banner/toast in
  surfaces.css; states.md agrees with the CSS about its hue. ✅
- **Maintenance list rows** — at 1280px the free-text run detail ellipsizes
  aggressively (`FAILED las…`). Working as designed — the *outcome* never
  truncates and the full text is in `title=` — but the detail is the most
  truncated content in the app. Recommendation, not a defect: see §8.

---

## 8. Prioritized roadmap

### Must fix now — ✅ all done in this pass

- [x] Column-flex scroller squish in the job editor / dry-run sheet (2.1).
- [x] `tip-end` modifier defined; end-anchored reason tips work (2.2).
- [x] `preview/card.css` removed from the `styles.css` bundle (2.3).
- [x] Web `.btn` clobber removed; landing on canonical buttons + `.lg` (2.4).
- [x] `site.css` tokenized end-to-end; off-scale type onto the scale (3.1).
- [x] `.sbadgep`/`.driftp` hand-copies → canonical badges (3.2).
- [x] Canonical `forensics.css` + `tables.css`; digest-card and table cards
  de-duplicated (4.1).
- [x] Spec cards: pagination, sortable header, RelTime, blocked-action,
  reconnect countdown (4.2).
- [x] Doc drift: states.md banner hue, layout.md table furniture, console
  README file table, styles.css header (4.3).

### Should fix soon

- [ ] Maintenance row detail truncation: give `.res-dt` a second line at
  ≤1366px (`-webkit-line-clamp: 2`) or move the detail under the name on
  mid-width viewports, so the most informative text isn't the most
  truncated. *(Vue: same CSS; it's a pure stylesheet change.)*
- [ ] Decide the landing's light-theme stance explicitly (§3.4) — one
  `data-theme` attribute either way; the CSS is ready.

### Nice to have

- [ ] `--tracking-redacted` token (or a comment-sanctioned anatomy note) for
  the one remaining raw `letter-spacing: 0.12em` redaction texture.
- [ ] console.css is back under 1000 lines after the extractions but still
  mixes app shell with screen styles; if a third kit ever consumes the
  card-grid (`.cardgrid`/`.wcard`), extract it next, not before.
- [ ] The spec cards each load Lucide from CDN; a shared `preview/icons.js`
  shim would cut N network fetches in the DS tab. Cosmetic.

### Later / optional

- [ ] A `preview/` card for the dangerous-action preflight as a whole (the
  modal exists only inside the kit; the pf-diff card covers the diff but
  not the blast-radius rows).
- [ ] Wire the DS-tab cards' `viewport=` hints for the five new cards if the
  tab ever crops them (they currently render at natural height).

---

## 9. Production translation notes (Vue 3 + Tailwind + shadcn-vue)

- **tables.css → `<DataTable>`:** the contract maps to TanStack Table v8 +
  shadcn-vue `Table`. `aria-sort` and the whole-header-button pattern are what
  `@tanstack/vue-table`'s `getToggleSortingHandler` produces; render the
  hover-reveal glyph with `group-hover:opacity-60` and the active glyph in
  `text-primary`. Density = the `[data-density]` CSS variable scope, not a
  Tailwind variant per cell.
- **forensics.css → `<DigestDiff>`:** one component, two sizes via a `size:
  'panel' | 'preflight'` prop (CVA variant on the hash chip font size). Both
  the workload detail and the confirm dialog import it — never two markups.
- **Pager:** shadcn-vue `Pagination` for the bounded variant;
  `useInfiniteQuery` + a plain ghost `<Button>` for the stream variant. Keep
  the explicit beginning-of-log marker — TanStack's `hasNextPage === false`
  is the render condition.
- **BlockedBtn:** Reka UI tooltips already open on focus; keep
  `aria-disabled` (never `disabled`) on the trigger and pass
  `align="end"` where the kit used `tip-end`.
- **conn-lost + RetryCountdown:** a fixed banner slot in the app shell; the
  countdown is a `useIntervalFn` composable with the same doubling-cap logic —
  surface the real reconnect schedule from the WebSocket client, don't fake
  it.
- **Landing:** same Tailwind config as the console (one `tokens.css`); the
  marketing site must not declare its own `theme.extend` values.
