# Design export audit

> **Status:** Historical: where each rule of the Claude Design export went when the export was set
> aside on 2026-12-01. The current design source is docs/internal/design-export.md.

The Claude Design export under `docs/design_system/` is set aside. This page records where each of
its rules went: one row per rule, with the source it came from and the page that states it now, or
the reason it was retired. A rule with a home was read against that home and says the same there,
or the row names the decision that settled the difference.

A path under `web/` is a home where a rule describes an implementation and no page needs to repeat
it: the shipped console is the visual reference where the pages are silent.

## Retirements

Approved with the plan:

1. **Landing page.** The `ui_kits/web/` rules and the marketing radial wash: no landing page ships.
   The ban on decorative gradients stays.
2. **Claude Design authoring.** `register_assets`, preview and kit propagation, design-system sync,
   the boy-scout pass, and the two operating modes.
3. **Kit mechanics.** React, Babel, the CDN, the Lucide pin, the Google Fonts fallback, file
   indexes, fixture notes and demo switches.
4. **Superseded content.** Preview and kit text that a newer spec page contradicts; the row cites
   that page.

## Decisions

Where the export contradicted itself, a newer page or the shipped console, the owner decided on
2026-12-01. No UI or behaviour changed with them. The numbers are those of the questions; 16 became
28.

| No. | Said | Decided |
| --- | --- | --- |
| 1 | lucide-vue-next | @lucide/vue |
| 2 | Connection lost both danger and warn | Danger when unreachable; warn only for paused live updates |
| 3 | Top bar has four elements | Five, with refresh |
| 4 | .nd-grid has 4 columns | 5 columns, 2 at ≤ 1024px |
| 5 | Type chips and all badges are full radius | Type chip and release badge --radius-xs |
| 6 | .detail-grid on every detail page | .wd-grid; only Node Detail keeps .detail-grid |
| 7 | Modals and menus use --shadow-lg | --shadow-pop for both |
| 8 | Nodes grid 300px; others 340px with no min() | minmax(min(340px, 100%), 1fr) on all three |
| 9 | Card hover is surface-3 | surface-1, --border-default, --shadow-sm |
| 10 | Press: one surface down (README), scale or nudge (kit) | Primary darkens to --primary-active; nothing else has a press style |
| 11 | Toast left accent, shadow-pop, radius-lg | Full 1px severity border, shadow-md, radius-md |
| 12 | Badge icons 16px, stroke always 1.75 | 11–13px in badges; 2 and 1.5 exist beside 1.75 |
| 13 | Absolute time in UTC; stale tooltip absolute | Viewer-local with the zone, UTC only where the source is UTC; stale tooltip relative |
| 14 | Digest example sha256:9f2a1c…e4 | First 9 and last 4 characters |
| 15 | Empty heading --text-lg 500 | --text-base 600 |
| 17 | Top bar blur 12px; detail band opaque | Both blur 8px |
| 18 | Pulse: opacity fade, --dur-slow | 1.9s ring; agent pill fades to 0.4 over 2s |
| 19 | New job overlay and UI-created jobs | Retired: jobs are file-defined and New job is disabled with its reason |
| 20 | wrench, activity, box in the nav | calendar-clock, history, container |
| 21 | Every banner assertive; every warning polite | Connection lost and agent offline assertive, paused live updates polite |
| 22 | 0.45 everywhere; "agent-offline drift badge" | 0.4 on .iconact and .cardact; condition badge |
| 23 | Update badge colours: app draws green and amber | Spec kept; Open Item |
| 24 | Failure toasts: app dismisses them and has no Retry or Report | Spec kept; Open Item |
| 25 | Toast error icon circle-x, detail --text-sm | octagon-x, --text-caption |
| 26 | Banner text --fg, link --primary, one 16px icon | Severity foreground, bordered link, cloud-off and wifi-off 15px on the strips |
| 27 | Stale update badge by opacity and grayscale | No fill, --border-default, --fg-faint |
| 28 | Skeleton surface-3 and 4, radius md and lg | Rows surface-2 and 3, radius-sm; cards surface-3 and 4, radius-md |
| 29 | Terminal tab shell selector | A read-out, with a custom command as override |
| 30 | Heartbeat threshold configured in Settings → Agents | No such control |
| 31 | End session does not terminate the process | It ends the shell |
| 32 | Further kit polish that the console never took | Retired: decoration, and not in the shipped console |
| 33 | Maintenance row: the outcome never truncates, its detail ellipsizes | The line wraps; neither is cut |
| 34 | Every toast announced politely (kit and console); failure assertive (spec) | Spec kept; Open Item |
| 35 | Range picker stacks below 560px | Stacks at ≤ 768px |
| 36 | The running digest is always known | Absent, shown as a dash, when the engine keeps no RepoDigests |
| 37 | A read-only input for a value declared in IaC | Retired: the console shows declared values as text |

## README.md

| Where | Rule | Home or decision |
| --- | --- | --- |
| Product principles 1 | IaC is the source of truth; the UI never implies it owns desired state | [principles.md § 2.1 IaC Is the Source of Truth](../../features/principles.md#21-iac-is-the-source-of-truth); [content.md § Tone](../../features/ui/content.md#tone) |
| Product principles 2 | Status and safe actions in one context | [README.md § UI](../../features/ui/README.md#ui) |
| Product principles 3 | Dangerous actions explicit, explained, auditable | [actions-and-edge-cases.md § Dangerous-Action Preflight](../../features/ui/actions-and-edge-cases.md#dangerous-action-preflight) |
| Product principles 4 | Image updates are same-reference digest refreshes | [principles.md § 2.3 Same-Reference Image Refresh Only](../../features/principles.md#23-same-reference-image-refresh-only) |
| Product principles 5 | Release awareness is informational | [principles.md § 2.4 New Release Detection Is Informational Only](../../features/principles.md#24-new-release-detection-is-informational-only) |
| Product principles 6 | Node identity and placement always legible | [workloads.md § Required Information](../../features/ui/workloads.md#required-information) |
| Product principles 7 | Calm over noise | [foundations.md](../../features/ui/visual/foundations.md) |
| Sources & provenance | Vue 3, shadcn-vue, Tailwind stack; tokens bridged to shadcn names | [frontend.md § Visual Source of Truth](../../features/technical-stack/frontend.md#visual-source-of-truth) |
| Sources & provenance | `lucide-vue-next` for icons | [decisions.md § 9. Frontend component system — shadcn-vue + Reka UI](../../features/technical-stack/decisions.md#9-frontend-component-system--shadcn-vue--reka-ui); [iconography.md § Icon system](../../features/ui/visual/iconography.md#icon-system) — decision 1 |
| Sources & provenance | `vue-sonner` for toasts | [frontend.md § Visual Source of Truth](../../features/technical-stack/frontend.md#visual-source-of-truth) |
| Sources & provenance | Built from scratch; kits are React recreations | Retired 3 |
| Content: tone | Calm, declarative; no hype, no exclamation marks | [content.md § Tone](../../features/ui/content.md#tone) |
| Content: tone | Precise about scope and consequence | [content.md § Tone](../../features/ui/content.md#tone) |
| Content: tone | Never overclaim (observes, refreshes, restarts, reports) | [content.md § Tone](../../features/ui/content.md#tone) |
| Content: person | "You"; Runhold or implicit, rarely "we" | [content.md § Person and address](../../features/ui/content.md#person-and-address) |
| Content: person | System state third person, present tense | [content.md § Person and address](../../features/ui/content.md#person-and-address) |
| Content: casing | Sentence case for everything people read | [content.md § Casing](../../features/ui/content.md#casing) |
| Content: casing | Uppercase only for eyebrows and pills | [content.md § Casing](../../features/ui/content.md#casing) |
| Content: casing | Identifiers keep their casing, in mono | [content.md § Casing](../../features/ui/content.md#casing) |
| Content: numbers | Tabular mono counts, digests, times | [content.md § Numbers, times and identifiers](../../features/ui/content.md#numbers-times-and-identifiers) |
| Content: numbers | Relative in the UI, absolute UTC on hover | [activity-settings.md § Timestamp precision rules](../../features/ui/activity-settings.md#timestamp-precision-rules); [iconography.md § Typography as data iconography](../../features/ui/visual/iconography.md#typography-as-data-iconography) — decision 13 |
| Content: numbers | Digests truncated with a copy affordance, never hidden | [iconography.md § Typography as data iconography](../../features/ui/visual/iconography.md#typography-as-data-iconography) — decision 14 |
| Content: microcopy | Verb-first action labels | [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| Content: microcopy | Destructive confirmation: count, irreversibility, IaC | [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| Content: microcopy | Empty states reassuring, not blank | [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| Content: microcopy | Scope reminders near risky actions | [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| Content: emoji | No emoji | [content.md § Emoji](../../features/ui/content.md#emoji); [iconography.md § Icon system](../../features/ui/visual/iconography.md#icon-system) |
| Content: examples | Example headings, status and toast lines | [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| Visual: theme | Dark-first; light paper theme is first-class | [foundations.md § Themes](../../features/ui/visual/foundations.md#themes) |
| Visual: theme | `data-theme="light"` on the root | [theming-and-i18n.md § Dark Mode](../../features/ui/theming-and-i18n.md#dark-mode) |
| Visual: color | Cool slate neutrals, never warm | [foundations.md § Colour](../../features/ui/visual/foundations.md#colour) |
| Visual: color | Dark elevation by surface lightness and a hairline | [layout.md § Shadows / elevation](../../features/ui/visual/layout.md#shadows--elevation); [foundations.md § Backgrounds](../../features/ui/visual/foundations.md#backgrounds) |
| Visual: color | One teal accent, never decorative | [foundations.md § Colour](../../features/ui/visual/foundations.md#colour) |
| Visual: color | Status palette with triads and meanings | [tokens.md § Status tokens](../../features/ui/visual/tokens.md#status-tokens) |
| Visual: color | Violet `--release` is informational only | [tokens.md § Status tokens](../../features/ui/visual/tokens.md#status-tokens) |
| Visual: color | Low chroma; large fills neutral | [foundations.md § Colour](../../features/ui/visual/foundations.md#colour) |
| Visual: type | Plex Sans / Condensed / Mono roles | [foundations.md § Type](../../features/ui/visual/foundations.md#type); [tokens.md § Typography tokens](../../features/ui/visual/tokens.md#typography-tokens) |
| Visual: type | Scale and dense 13–14px | [foundations.md § Type](../../features/ui/visual/foundations.md#type) |
| Visual: type | Heading 600 negative tracking, body 400, labels 600 condensed | [foundations.md § Type](../../features/ui/visual/foundations.md#type) |
| Visual: type | Tabular numerals where numbers align | [iconography.md § Typography as data iconography](../../features/ui/visual/iconography.md#typography-as-data-iconography) |
| Visual: type | Fonts self-hosted | [foundations.md § Type](../../features/ui/visual/foundations.md#type) |
| Visual: type | Google Fonts fallback link | Retired 3 |
| Visual: spacing | 4px grid; dense 8/12/16, comfortable 16/24/32 | [foundations.md § Spacing](../../features/ui/visual/foundations.md#spacing); [tokens.md § Spacing and radii](../../features/ui/visual/tokens.md#spacing-and-radii) |
| Visual: spacing | App shell: fixed nav, top bar, content | [layout.md § App shell](../../features/ui/visual/layout.md#app-shell) |
| Visual: spacing | Tables: hairlines, sticky head, no zebra, right-aligned numbers | [layout.md § Tables (.tbl)](../../features/ui/visual/layout.md#tables-tbl) |
| Visual: spacing | Tables become cards on narrow viewports; workloads are cards everywhere | [layout.md § Tables → Cards (.tbl.flip)](../../features/ui/visual/layout.md#tables--cards-tblflip); [workloads.md § Workload List](../../features/ui/workloads.md#workload-list) |
| Visual: backgrounds | No imagery, decorative gradients or patterns | [foundations.md § Backgrounds](../../features/ui/visual/foundations.md#backgrounds) |
| Visual: backgrounds | Radial wash on marketing heroes | Retired 1 |
| Visual: borders | Hairlines do the structural work | [foundations.md § Backgrounds](../../features/ui/visual/foundations.md#backgrounds) |
| Visual: corners | Moderate radii per element | [layout.md § Corner radii](../../features/ui/visual/layout.md#corner-radii) — decision 5 |
| Visual: cards | `--surface-2`, 1px border, `--radius-lg`; no coloured accent, no glow | [layout.md § Workload card (.wcard) anatomy](../../features/ui/visual/layout.md#workload-card-wcard-anatomy) |
| Visual: shadows | Subtle in dark, soft and cool in light; popovers and modals | [layout.md § Shadows / elevation](../../features/ui/visual/layout.md#shadows--elevation) — decision 7 |
| Visual: blur | Scrim, top bar, status tints; never decorative glass | [layout.md § Transparency and blur](../../features/ui/visual/layout.md#transparency-and-blur) — decision 17 |
| Visual: motion | No bounce, no spring; 120–280ms | [foundations.md § Motion](../../features/ui/visual/foundations.md#motion); [tokens.md § Motion tokens](../../features/ui/visual/tokens.md#motion-tokens) |
| Visual: motion | Small translate or scale fades | [foundations.md § Motion](../../features/ui/visual/foundations.md#motion) |
| Visual: motion | Live updates flash, never slide | [foundations.md § Motion](../../features/ui/visual/foundations.md#motion) |
| Visual: motion | Progress bars and skeletons over spinners | [foundations.md § Motion](../../features/ui/visual/foundations.md#motion) |
| Visual: states | Hover steps surfaces up one level; row border emphasis | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) — decision 9 |
| Visual: states | Press steps down to `--surface-4`; no scale-shrink | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) — decision 10 |
| Visual: states | 2px `--ring` focus on every interactive element | [tokens.md § Focus token](../../features/ui/visual/tokens.md#focus-token); [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) |
| Visual: states | Selected: `--primary-bg` and `--primary` | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) |
| Visual: states | Disabled: about 0.45 opacity | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) — decision 22 |
| Visual: states | Destructive uses the danger triad and confirms | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) |
| Operational: agent status | Online / Degraded / Offline: colours, dots, what each blocks | [badges.md § Agent status pill](../../features/ui/visual/badges.md#agent-status-pill) |
| Operational: agent status | Offline is amber, not red | [tokens.md § Operational tokens](../../features/ui/visual/tokens.md#operational-tokens) |
| Operational: condition badges | Five keys, labels, hues; lower-key than the pill | [badges.md § Condition badges](../../features/ui/visual/badges.md#condition-badges) |
| Operational: condition badges | `manual-runtime-action` retired | [badges.md § Condition badges](../../features/ui/visual/badges.md#condition-badges) |
| Operational: status badge | Icon and text always; Running pulses | [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) — decision 18 |
| Operational: update badge | Policy outcome with a tooltip; greyed when the agent is offline | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) — decision 23, decision 27 |
| Operational: type chip | One label per type, everywhere | [badges.md § Type chip](../../features/ui/visual/badges.md#type-chip) |
| Operational: stale | Amber marker, tooltip with last contact, never hidden | [badges.md § Stale marker](../../features/ui/visual/badges.md#stale-marker); [states.md § Stale data](../../features/ui/visual/states.md#stale-data) — decision 13 |
| Operational: loading | Layout-matching skeleton on first load only; slim bar after | [states.md § Loading — skeleton](../../features/ui/visual/states.md#loading--skeleton) — decision 28 |
| Operational: loading | Inline progress for routine actions | [states.md § Loading — skeleton](../../features/ui/visual/states.md#loading--skeleton) |
| Operational: empty | Reassuring; CTA never implies IaC authoring | [states.md § Empty states](../../features/ui/visual/states.md#empty-states) |
| Operational: error | Connection-lost banner | [states.md § Connection lost (controller unreachable)](../../features/ui/visual/states.md#connection-lost-controller-unreachable) — decision 2 |
| Operational: error | Agent-offline block | [states.md § Agent offline](../../features/ui/visual/states.md#agent-offline) — decision 22 |
| Operational: error | Action-failed toast with Retry and Report | [states.md § Action failed](../../features/ui/visual/states.md#action-failed) — decision 24 |
| Operational: error | Permission denied inline, control visible and disabled | [states.md § Permission denied](../../features/ui/visual/states.md#permission-denied) |
| Operational: error | Blocked by preflight in the preflight body | [states.md § Blocked by preflight](../../features/ui/visual/states.md#blocked-by-preflight) |
| Operational: forensics | Update and rollback forensics: observability, no update controls | [workloads.md § Image and Update Information](../../features/ui/workloads.md#image-and-update-information); [principles.md § 2.6 No Deployment Authoring](../../features/principles.md#26-no-deployment-authoring) |
| Operational: timeline | One lane-tagged stream of what happened | [workloads.md § Workload Detail](../../features/ui/workloads.md#workload-detail) |
| Operational: token naming | `surface.*` names and hyphenated aliases; tokens only, no hex | [theming-and-i18n.md § Token convention](../../features/ui/theming-and-i18n.md#token-convention); [tokens.md](../../features/ui/visual/tokens.md) |
| Iconography | Lucide, 1.75px stroke, outline, `currentColor` | [iconography.md § Icon system](../../features/ui/visual/iconography.md#icon-system) — decision 12 |
| Iconography | Lucide from the CDN, pinned | Retired 3 |
| Iconography | Common glyphs | [iconography.md § Common glyph table](../../features/ui/visual/iconography.md#common-glyph-table) — decision 20 |
| Iconography | Status dots always paired with a label | [iconography.md § Status dots](../../features/ui/visual/iconography.md#status-dots) |
| Iconography | Unicode only as typographic punctuation in mono | [iconography.md § Icon system](../../features/ui/visual/iconography.md#icon-system) |
| Iconography | Rails mark: open brackets, object, line; no padlock, shield, hexagon or nautical imagery | [iconography.md § Logo and brand mark](../../features/ui/visual/iconography.md#logo-and-brand-mark) |
| Iconography | Wordmark: *Run* `--fg`, *hold* `--primary`, Plex Sans 600 | [iconography.md § Logo and brand mark](../../features/ui/visual/iconography.md#logo-and-brand-mark) |
| Iconography | Monochrome mark file | [iconography.md § Logo and brand mark](../../features/ui/visual/iconography.md#logo-and-brand-mark) |
| Index; Start here | File index | Retired 3 |
| Caveats | Plex is OFL and self-hosted | [foundations.md § Type](../../features/ui/visual/foundations.md#type) |
| Caveats | The brand is a first proposal | A note about the export, not a rule |
| Caveats | Another icon set is tolerated if its stroke style is consistent | [decisions.md § 9. Frontend component system — shadcn-vue + Reka UI](../../features/technical-stack/decisions.md#9-frontend-component-system--shadcn-vue--reka-ui) — Retired 4 |

## SKILL.md

| Where | Rule | Home or decision |
| --- | --- | --- |
| §1 | Purpose: an artifact-design skill | Retired 2 |
| §2 | Throwaway and maintenance modes | Retired 2 |
| §3 | Sources of truth | Retired 2 |
| §4 | Precedence, and stop when two sources disagree | Retired 2 |
| §4 | A disagreement is settled before implementing, not silently | [foundations.md § Changing a visual rule](../../features/ui/visual/foundations.md#changing-a-visual-rule) |
| §5 | No raw colour literals | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §5 | No raw numeric design values | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §5 | Compose existing tokens before adding one | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §5 | Adding a token: both themes, a table row, a semantic name | [foundations.md § Adding a token](../../features/ui/visual/foundations.md#adding-a-token) |
| §6 | Preview, kit and contract propagation | Retired 2 |
| §6 | Workloads stay a card grid | [workloads.md § Workload List](../../features/ui/workloads.md#workload-list) |
| §7 | `register_assets` | Retired 2 |
| §8 | Boy-scout pass | Retired 2 |
| §9 | Dark-first; status colour with a label | [foundations.md § Themes](../../features/ui/visual/foundations.md#themes); [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) |
| §9 | IaC is the source of truth; refreshes are never upgrades | [content.md § Tone](../../features/ui/content.md#tone); [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| §10 | Where each product rule is looked up | Retired 2 |
| §11, §12 | Design-system maintenance workflow and don'ts | Retired 2 |

## styles.css and colors_and_type.css

| Where | Rule | Home or decision |
| --- | --- | --- |
| `styles.css` | Import order of kit stylesheets; card shell excluded | Retired 3 |
| `colors_and_type.css` header | Dark `:root`, `[data-theme="light"]` overrides | [tokens.md](../../features/ui/visual/tokens.md) |
| `colors_and_type.css` fonts | Self-hosted `@font-face` | `web/src/styles/tokens.css` |
| `colors_and_type.css` primitives | Primitive ramps are not used directly; semantic tokens are | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| `colors_and_type.css` operational | Agent, badge and stale aliases; offline is amber | [tokens.md § Operational tokens](../../features/ui/visual/tokens.md#operational-tokens) |
| `colors_and_type.css` terminal | Terminal surface and ANSI colours are theme-independent | [tokens.md § Log colour tokens](../../features/ui/visual/tokens.md#log-colour-tokens) |
| `colors_and_type.css` overlay | One value per overlay concept | [tokens.md § Overlay & utility tokens](../../features/ui/visual/tokens.md#overlay--utility-tokens) |
| `colors_and_type.css` type | Type scale and semantic type classes | [tokens.md § Typography tokens](../../features/ui/visual/tokens.md#typography-tokens); `web/src/styles/tokens.css` |
| `colors_and_type.css` density | Comfortable and compact values | [tokens.md § Density tokens](../../features/ui/visual/tokens.md#density-tokens) |
| `colors_and_type.css` z-scale | Layer order; single digits stay raw | [tokens.md § Z-scale tokens](../../features/ui/visual/tokens.md#z-scale-tokens) |
| `colors_and_type.css` panel, modal, shell | Off-grid sizes and why | [tokens.md § Runtime panel tokens](../../features/ui/visual/tokens.md#runtime-panel-tokens); [tokens.md § Modal tokens](../../features/ui/visual/tokens.md#modal-tokens); [tokens.md § Shell tokens](../../features/ui/visual/tokens.md#shell-tokens) |
| `colors_and_type.css` motion | Reduced motion kills animation | [theming-and-i18n.md § Reduced motion](../../features/ui/theming-and-i18n.md#reduced-motion); `web/src/styles/tokens.css` |
| `colors_and_type.css` values | Every token value | `web/src/styles/tokens.css` |
| `_ds_bundle.js`, `_ds_manifest.json`, `_adherence.oxlintrc.json`, `.thumbnail`, `thumbnail.html` | Generated export files | Retired 3 |

## preview/

| Where | Rule | Home or decision |
| --- | --- | --- |
| agent-status | Three states, dots, what each blocks; stale row | [badges.md § Agent status pill](../../features/ui/visual/badges.md#agent-status-pill); [states.md § Stale data](../../features/ui/visual/states.md#stale-data) |
| blocked-action | `aria-disabled`, reason on hover and focus, `aria-describedby`, `.tip-end` | [states.md § Disabled with a reason (BlockedBtn)](../../features/ui/visual/states.md#disabled-with-a-reason-blockedbtn) |
| buttons | Verb-first labels; hover lightens, press steps down, focus ring | [content.md § Microcopy](../../features/ui/content.md#microcopy); [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) — decision 10 |
| colors-neutrals | Cool low-chroma ramp carries elevation and text hierarchy | [foundations.md § Colour](../../features/ui/visual/foundations.md#colour) |
| colors-overlays | Scrim, glass, edge shadow, ring, on-solid, terminal, stale | [tokens.md § Overlay & utility tokens](../../features/ui/visual/tokens.md#overlay--utility-tokens); [tokens.md § Log colour tokens](../../features/ui/visual/tokens.md#log-colour-tokens); [tokens.md § Operational tokens](../../features/ui/visual/tokens.md#operational-tokens); [tokens.md § Focus token](../../features/ui/visual/tokens.md#focus-token) |
| colors-primary | Primary for actions, focus, selection, live; never decoration | [foundations.md § Colour](../../features/ui/visual/foundations.md#colour) |
| colors-status | Status triads; only danger has a solid fill, with on-solid text | [foundations.md § Colour](../../features/ui/visual/foundations.md#colour) |
| colors-surfaces | Surface ladder and borders | [tokens.md § Surface tokens](../../features/ui/visual/tokens.md#surface-tokens); [tokens.md § Border tokens](../../features/ui/visual/tokens.md#border-tokens) |
| confirm-dialog | Variant 1, Confirm | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dangerous-action | Variant 4: fixed rows in order, `Blocked?` last | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs); [actions-and-edge-cases.md § Dangerous-Action Preflight](../../features/ui/actions-and-edge-cases.md#dangerous-action-preflight) |
| detail-states | Each runtime state: signal, badge, action consequence | [workloads.md § Signal Stack](../../features/ui/workloads.md#signal-stack); [workloads.md § State Handling](../../features/ui/workloads.md#state-handling); [containers.md § State Handling](../../features/ui/containers.md#state-handling) |
| detail-states | Updating pauses Restart and Refresh digest | [workloads.md § Sticky Band](../../features/ui/workloads.md#sticky-band) |
| detail-states | Swarm job: run-to-completion | [workloads.md § State Handling](../../features/ui/workloads.md#state-handling) |
| detail-states | Agent degraded and offline treatments | [nodes.md § Agent Status](../../features/ui/nodes.md#agent-status); [states.md § Agent offline](../../features/ui/visual/states.md#agent-offline) |
| detail-states | Registry failure classified, never "Current" | [images.md § 9.9 Registry Failure Diagnostics](../../features/images.md#99-registry-failure-diagnostics); [workloads.md § Signal Stack](../../features/ui/workloads.md#signal-stack) |
| detail-states | Digest-pinned: nothing to refresh to | [images.md § 9.3 Digest-Pinned Images](../../features/images.md#93-digest-pinned-images) |
| detail-states | Unsupported logging driver stated | [error-empty-loading-states.md § Unsupported logging driver](../../features/ui/error-empty-loading-states.md#unsupported-logging-driver) |
| detail-states | Distroless: Terminal disabled | [error-empty-loading-states.md § No shell in the image](../../features/ui/error-empty-loading-states.md#no-shell-in-the-image) — Retired 4 |
| detail-states | Desired and current state both shown | [containers.md § State Handling](../../features/ui/containers.md#state-handling) |
| detail-states | Task that failed before a container opens task inspect | [workloads.md § Instances](../../features/ui/workloads.md#instances) |
| detail-states | Ownership-aware copy and toast | [actions-and-edge-cases.md § Ownership-Aware Actions](../../features/ui/actions-and-edge-cases.md#ownership-aware-actions) |
| dialog-blocked | Verdict row, remedy, focusable confirm, override flips the verdict | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-consequences | Variant 5: ordered facts, scope note, 540px | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-destroy | Variant 3: what is lost and kept; focus on Cancel | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) — decision 19 |
| dialog-discouraged | Warn note names the better action; never a block | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-guide | Pick by consequence: three questions in order | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-guide | Slot order never changes | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-guide | Question title, verb glyph, verb repeated, no OK or Yes | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-guide | Scope strip is one of two lines | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) — Retired 4 |
| dialog-guide | Esc and scrim cancel | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog-mobile | Bottom sheet on phones | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs); [viewports.md § Dangerous-Action Preflight](../../features/ui/viewports.md#dangerous-action-preflight) |
| dialog-review | Variant 2: preflight with the diff | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| digest-card | Declared, running and remote digest; "a refresh, not an upgrade" | [workloads.md § Image and Update Information](../../features/ui/workloads.md#image-and-update-information); [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| drift-badges | Condition badges | [badges.md § Condition badges](../../features/ui/visual/badges.md#condition-badges) |
| elevation | Shadow ladder: menu `lg`, modal `pop` | [layout.md § Shadows / elevation](../../features/ui/visual/layout.md#shadows--elevation) — decision 7 |
| empty-states | Reassuring copy and allowed CTAs | [error-empty-loading-states.md § Empty](../../features/ui/error-empty-loading-states.md#empty) |
| empty-states | "No activity in this time range" copy | [error-empty-loading-states.md § Empty](../../features/ui/error-empty-loading-states.md#empty) — Retired 4 |
| error-states | Connection lost, agent offline, action failed | [states.md § Connection lost (controller unreachable)](../../features/ui/visual/states.md#connection-lost-controller-unreachable); [states.md § Agent offline](../../features/ui/visual/states.md#agent-offline); [states.md § Action failed](../../features/ui/visual/states.md#action-failed) |
| filter-bar | Four roles in fixed order, never a fifth | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) |
| filter-bar | Facet counts against other filters; empty values omitted | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) |
| filter-bar | Sort chip in the tail; not a filter; Clear keeps it | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls); [workloads.md § Sort (v0.8)](../../features/ui/workloads.md#sort-v08) |
| filter-bar | Attention tiers; position agrees with badges | [workloads.md § Attention tiers](../../features/ui/workloads.md#attention-tiers) |
| filter-bar | New-release badge: violet, beside the update badge | [badges.md § Release badge](../../features/ui/visual/badges.md#release-badge) |
| iconography | Lucide, 1.75px, `currentColor` | [iconography.md § Icon system](../../features/ui/visual/iconography.md#icon-system) — decision 12 |
| inputs | Input shell, invalid and help rows, read-only from IaC | [accessibility.md § Forms and Validation](../../features/ui/accessibility.md#forms-and-validation); `web/src/styles/inputs.css` — decision 37 |
| loading-skeleton | Matches the layout; first load only | [states.md § Loading — skeleton](../../features/ui/visual/states.md#loading--skeleton) — decision 28 |
| logo-dark, logo-light | Lockup on both themes; mono mark | [iconography.md § Logo and brand mark](../../features/ui/visual/iconography.md#logo-and-brand-mark) |
| maintenance-job | Row anatomy; outcome and schedule state distinct | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| maintenance-job | Outcome word "Warning"; scan row offline marker; zone in the row | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) — Retired 4 |
| maintenance-job | Dry run names the blast radius first | [maintenance.md § Dry run (preflight)](../../features/ui/maintenance.md#dry-run-preflight) |
| pagination | Table and stream variants; explicit end marker | [layout.md § Pagination (.pager)](../../features/ui/visual/layout.md#pagination-pager) |
| pickers | Date, time and range pickers | `web/src/components/RangePicker.vue`; `web/src/components/DatePicker.vue`; `web/src/components/TimePicker.vue` |
| radii | xs 3, sm 5, md 7, lg 10, xl 14, 2xl 20, full | `web/src/styles/tokens.css`; [layout.md § Corner radii](../../features/ui/visual/layout.md#corner-radii) |
| reconnect-countdown | Doubling backoff, 16s cap, stated | [states.md § Connection lost (controller unreachable)](../../features/ui/visual/states.md#connection-lost-controller-unreachable) |
| reltime | Relative with absolute in `title` and `datetime`; one implementation | [layout.md § Timestamps (.reltime / .tz-badge)](../../features/ui/visual/layout.md#timestamps-reltime--tz-badge) — decision 13 |
| reltime | Zone badge on the Activity filter bar | [activity-settings.md § Timestamp precision rules](../../features/ui/activity-settings.md#timestamp-precision-rules) — decision 13 |
| sortable-header | Whole header a button; tri-state cycle | [layout.md § Sortable header (.th-sort)](../../features/ui/visual/layout.md#sortable-header-th-sort) |
| spacing-scale | 4px grid with a 2px dense sub-grid | [foundations.md § Spacing](../../features/ui/visual/foundations.md#spacing) |
| status-badges | State vocabulary; two kinds of paused | [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) — decision 18 |
| status-pills | Dot and label | [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) |
| table | Hairlines, caps header, density, opt-in hover, stale rows | [layout.md § Tables (.tbl)](../../features/ui/visual/layout.md#tables-tbl); [states.md § Stale data](../../features/ui/visual/states.md#stale-data) |
| toast | Success and release toasts | [states.md § Toasts](../../features/ui/visual/states.md#toasts) — decision 11, decision 25 |
| type-body, type-headings, type-scale | Scale, weights and classes | [foundations.md § Type](../../features/ui/visual/foundations.md#type); [tokens.md § Typography tokens](../../features/ui/visual/tokens.md#typography-tokens) |
| type-mono | Mono carries machine truth | [iconography.md § Typography as data iconography](../../features/ui/visual/iconography.md#typography-as-data-iconography) — decision 14 |
| type-chips | Type chip 20px, 24px in detail headers; toolbar reasons | [badges.md § Type chip](../../features/ui/visual/badges.md#type-chip); [states.md § Disabled with a reason (BlockedBtn)](../../features/ui/visual/states.md#disabled-with-a-reason-blockedbtn) |
| update-badges | Each outcome and its tooltip; greyed when offline | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) — decision 23, decision 27 |
| workload-card | Card anatomy; project recessive and cut first | [layout.md § Workload card (.wcard) anatomy](../../features/ui/visual/layout.md#workload-card-wcard-anatomy) |
| card.css; screenshots | Card framing and rendered copies | Retired 2 |

## ui_kits/console/README.md

| Where | Rule | Home or decision |
| --- | --- | --- |
| Run it; Files; Bundle note | React, Babel, CDN, file index | Retired 3 |
| Navigation | Eight items, order fixed, no Docs item | [navigation.md § Main Navigation](../../features/ui/navigation.md#main-navigation) |
| Dashboard | Exception-first: inventory, problems, maintenance, activity | [dashboard.md](../../features/ui/dashboard.md) |
| Dashboard | Tiles are entry points to the owning list | [dashboard.md § Inventory strip](../../features/ui/dashboard.md#inventory-strip) |
| Workloads | Update column discloses the policy outcome | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) |
| Workload detail | Image & update, forensics | [workloads.md § Image and Update Information](../../features/ui/workloads.md#image-and-update-information) |
| Refresh a digest | Preflight names digest and rolling cost; recorded in Activity | [actions-and-edge-cases.md § Dangerous-Action Preflight](../../features/ui/actions-and-edge-cases.md#dangerous-action-preflight); `AGENTS.md` |
| Containers | Instance table with an Actions column | [containers.md § Container List](../../features/ui/containers.md#container-list) — Retired 4 |
| Resources | Column contract, three verdict states, same actions on each tab | [resources.md § Images](../../features/ui/resources.md#images); [resources.md § Shared actions](../../features/ui/resources.md#shared-actions) |
| Resources | Secrets are metadata only | [resources.md § Configs and Secrets](../../features/ui/resources.md#configs-and-secrets) |
| Nodes | Agent status; offline disables actions with reasons | [nodes.md § Agent Status](../../features/ui/nodes.md#agent-status) |
| Banner | Always under the top bar; assertive | [states.md § Agent offline](../../features/ui/visual/states.md#agent-offline); [states.md § Banners](../../features/ui/visual/states.md#banners) — decision 21, decision 26 |
| Diagnostics | Health pill opens a read-only popover | [navigation.md § Top Bar](../../features/ui/navigation.md#top-bar) |
| Command palette | Destructive commands open the same preflight | [command-search.md § Palette Safety](../../features/ui/command-search.md#palette-safety) |
| Keyboard | g-chords, `?`, `/`, Ctrl/⌘K | [keyboard-shortcuts.md § Global Navigation](../../features/ui/keyboard-shortcuts.md#global-navigation); [keyboard-shortcuts.md § Search and Command Palette](../../features/ui/keyboard-shortcuts.md#search-and-command-palette) |
| Logs | Live tail, search, download, driver-unavailable | [panels-and-overlays.md § Logs Tab](../../features/ui/panels-and-overlays.md#logs-tab) |
| Terminal | Auto-detected shell, override, no-shell recovery | [panels-and-overlays.md § Terminal Tab](../../features/ui/panels-and-overlays.md#terminal-tab); [error-empty-loading-states.md § No shell in the image](../../features/ui/error-empty-loading-states.md#no-shell-in-the-image) — decision 29 |
| Activity | `HH:MM:SS` rows | [activity-settings.md § Timestamp precision rules](../../features/ui/activity-settings.md#timestamp-precision-rules) — Retired 4 |
| Activity | Filters | [activity-settings.md § Activity](../../features/ui/activity-settings.md#activity) |
| Settings | Theme selector, reduce motion; quick cycle in the top bar | [theming-and-i18n.md § Dark Mode](../../features/ui/theming-and-i18n.md#dark-mode); [theming-and-i18n.md § Reduced motion](../../features/ui/theming-and-i18n.md#reduced-motion) |
| Demo state | Debug switch | Retired 3 |
| Detail pages | Single scroll: band, signals, sections, timeline last | [philosophy.md § Reference grid](../../features/ui/philosophy.md#reference-grid) — decision 6 |
| Detail pages | Unknown values muted `—` | [content.md § Numbers, times and identifiers](../../features/ui/content.md#numbers-times-and-identifiers) |
| Detail pages | Env and secret values never shown | [containers.md § Required Information](../../features/ui/containers.md#required-information) |
| Detail pages | Cross-links between workload, container, node | [containers.md § Relationship To Workload Detail](../../features/ui/containers.md#relationship-to-workload-detail); [workloads.md § Relationship To Container Detail](../../features/ui/workloads.md#relationship-to-container-detail) |
| Detail pages | Ownership-aware container actions | [actions-and-edge-cases.md § Container Action Matrix](../../features/ui/actions-and-edge-cases.md#container-action-matrix) |
| Maintenance | One word, Dry run; scans have none | [content.md § Microcopy](../../features/ui/content.md#microcopy); [maintenance.md § Dry run (preflight)](../../features/ui/maintenance.md#dry-run-preflight) |
| Maintenance | `ui` jobs are editable | [maintenance.md § Job source](../../features/ui/maintenance.md#job-source) — decision 19 |
| Maintenance | Inline run progress | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| Production notes | Every destructive action goes through the one dialog | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| Production notes | Range picker is portalled and composes the others | `web/src/components/RangePicker.vue` |
| Production notes | Wire state to TanStack Query; ES modules | Retired 3 |

## ui_kits/console/ JSX comments

| Where | Rule | Home or decision |
| --- | --- | --- |
| App | Canonical nav and chord taxonomy | [navigation.md § Main Navigation](../../features/ui/navigation.md#main-navigation); [keyboard-shortcuts.md § Global Navigation](../../features/ui/keyboard-shortcuts.md#global-navigation) |
| App | Reduced motion follows the OS until the switch overrides it | [theming-and-i18n.md § Reduced motion](../../features/ui/theming-and-i18n.md#reduced-motion) |
| App | UI-managed jobs: create, edit, delete | [maintenance.md § Job source](../../features/ui/maintenance.md#job-source) — decision 19 |
| App | Inline run progress, never a modal | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| App | Refresh is read-only, disabled when unreachable or in flight, absent on Settings and with the panel open | [navigation.md § Operator-initiated refresh](../../features/ui/navigation.md#operator-initiated-refresh) |
| App | Panel clamps to the workspace it shares with the page | [panels-and-overlays.md § Placement and push semantics](../../features/ui/panels-and-overlays.md#placement-and-push-semantics) |
| App | Attention badges: exception counts on three items | [navigation.md § Attention-count badges](../../features/ui/navigation.md#attention-count-badges) |
| App | System theme follows the OS live | [theming-and-i18n.md § Dark Mode](../../features/ui/theming-and-i18n.md#dark-mode) |
| App | Edge gradient only while a pinned table can scroll | `web/src/components/TableScrollWrap.vue`; [tokens.md § Overlay & utility tokens](../../features/ui/visual/tokens.md#overlay--utility-tokens) |
| App | Pinned band tightens its top padding | `web/src/styles/main.css` |
| App | Esc belongs to the panel, then the page | [keyboard-shortcuts.md § Pane Control](../../features/ui/keyboard-shortcuts.md#pane-control); `web/src/composables/useKeyboardNav.ts` |
| App | Refresh digest gets a preflight | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| App | Force refresh overrides a policy for one run | [workloads.md § Restart vs Refresh digest vs Force refresh against policy](../../features/ui/workloads.md#restart-vs-refresh-digest-vs-force-refresh-against-policy) |
| App | Stop is standalone-only for a workload | [actions-and-edge-cases.md § Ownership-Aware Actions](../../features/ui/actions-and-edge-cases.md#ownership-aware-actions) |
| App | "Restart" keeps its label and says it recreates tasks | [actions-and-edge-cases.md § Restart-Is-Technically-an-Update](../../features/ui/actions-and-edge-cases.md#restart-is-technically-an-update) |
| App | Run now: scan at once, refresh confirms, prune preflights | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| App | Revoke withdraws trust; nothing on the host changes | [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) |
| App | End session: what the agent does, and the no-`sh` case | [panels-and-overlays.md § Terminal Tab](../../features/ui/panels-and-overlays.md#terminal-tab); [terminal.md § Ending a session](../../features/observability/terminal.md#ending-a-session) |
| App | Unknown consumers refuse with no override | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs); [resources.md § Shared actions](../../features/ui/resources.md#shared-actions) |
| App | Release toast is never an action | [states.md § Toasts](../../features/ui/visual/states.md#toasts) |
| App | Inspect and Show consumers are one read-only panel | [resources.md § Shared actions](../../features/ui/resources.md#shared-actions) |
| App | Ownership-aware container actions | [actions-and-edge-cases.md § Container Action Matrix](../../features/ui/actions-and-edge-cases.md#container-action-matrix) |
| App | A task with no container opens task inspect | [workloads.md § Instances](../../features/ui/workloads.md#instances) |
| App | Node panels: Agent logs and Inspect, one shape | [nodes.md § Operational Actions](../../features/ui/nodes.md#operational-actions) |
| App | Agent roll-up counts enrolled agents | [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) |
| App | Banners: connection lost and agent offline assertive | [states.md § Banners](../../features/ui/visual/states.md#banners) — decision 21 |
| ContainerDetail | Single page, one level under workload; parent link, siblings | [containers.md § Layout](../../features/ui/containers.md#layout); [containers.md § Sibling instances](../../features/ui/containers.md#sibling-instances) |
| ContainerDetail | Health probes are read only when opened | [containers.md § Section Grid](../../features/ui/containers.md#section-grid) |
| ContainerDetail | Live CPU and memory; stopped reads `—` | [containers.md § Available in v0.5](../../features/ui/containers.md#available-in-v05) |
| ContainerDetail | Desired and current state compared in task vocabulary | [containers.md § State Handling](../../features/ui/containers.md#state-handling) |
| ContainerDetail | Fixture stand-ins | Retired 3 |
| Dashboard | Problem kinds, order, category labels | [dashboard.md § Problems](../../features/ui/dashboard.md#problems) |
| Dashboard | A degraded agent is its own row; unbound ones route to Settings | [dashboard.md § Problems](../../features/ui/dashboard.md#problems); [dashboard.md § Signal availability](../../features/ui/dashboard.md#signal-availability) |
| Dashboard | Tiles count enrolled agents; only online counts | [dashboard.md § Inventory strip](../../features/ui/dashboard.md#inventory-strip) |
| Dashboard | Healthy of total, not a bare count | [dashboard.md § Inventory strip](../../features/ui/dashboard.md#inventory-strip) |
| Dashboard | Refresh rows by name; prune sum over online nodes | [dashboard.md § Available Maintenance](../../features/ui/dashboard.md#available-maintenance) |
| Dashboard | Recent activity compact; full log under Activity | [dashboard.md § Recent Activity](../../features/ui/dashboard.md#recent-activity) |
| DatePicker, RangePicker, TimePicker, pickers-utils | Picker behaviour and constraints | `web/src/components/DatePicker.vue`; `web/src/components/RangePicker.vue`; `web/src/components/TimePicker.vue` |
| DetailParts | Action bar: safe actions visible, rare ones in ⋯ | [actions-and-edge-cases.md § Action Bar Pattern](../../features/ui/actions-and-edge-cases.md#action-bar-pattern) |
| DetailParts | Disabled with a reason on hover and focus | [states.md § Disabled with a reason (BlockedBtn)](../../features/ui/visual/states.md#disabled-with-a-reason-blockedbtn) |
| DetailParts | Button carries run state, resets after about 3 s | [states.md § Loading — skeleton](../../features/ui/visual/states.md#loading--skeleton) |
| DetailParts | Unknown fields muted, never guessed | [content.md § Numbers, times and identifiers](../../features/ui/content.md#numbers-times-and-identifiers) |
| DetailParts | Signals: four variants, icon, title, body | [workloads.md § Signal Stack](../../features/ui/workloads.md#signal-stack) |
| DetailParts | IP column always there; `—` for a service | `web/src/components/detail/NetworksTable.vue` |
| DetailParts | Redacted values get no placeholder | `web/src/components/detail/ChipList.vue` |
| DetailParts | Unsupported log driver is stated | [error-empty-loading-states.md § Unsupported logging driver](../../features/ui/error-empty-loading-states.md#unsupported-logging-driver) |
| DetailParts | Event times in the reader's locale | [activity-settings.md § Timestamp precision rules](../../features/ui/activity-settings.md#timestamp-precision-rules) |
| Maintenance | Outcome vocabulary: icon and label | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| Maintenance | Offline and unreachable targets marked, skipped, reported; scans target no node | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| Maintenance | A cadence names no zone | [maintenance.md § Job detail](../../features/ui/maintenance.md#job-detail) — Retired 4 |
| Maintenance | Run line from its counts | [maintenance.md § Job detail](../../features/ui/maintenance.md#job-detail) |
| Maintenance | No UI job authoring; empty group never edits IaC | [maintenance.md § Job source](../../features/ui/maintenance.md#job-source); [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| Maintenance | Recent runs: row opens the job, arrow the audit entries | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| MaintenanceDetail | Signals most-urgent first; prune keys glossed | [maintenance.md § Job detail](../../features/ui/maintenance.md#job-detail) |
| MaintenanceDetail | Trigger in sentence case; history pages | [content.md § Casing](../../features/ui/content.md#casing); [layout.md § Pagination (.pager)](../../features/ui/visual/layout.md#pagination-pager) |
| MaintenanceDetail | Cron and human form together | `web/src/components/maintenance/JobScheduleSection.vue` |
| MaintenanceOverlays | Dry run names the blast radius, skips and IaC line | [maintenance.md § Dry run (preflight)](../../features/ui/maintenance.md#dry-run-preflight) |
| MaintenanceOverlays | Job editor | [maintenance.md § Job source](../../features/ui/maintenance.md#job-source) — decision 19 |
| MaintenanceOverlays | Invalid field: border, message, `aria-describedby` | [accessibility.md § Forms and Validation](../../features/ui/accessibility.md#forms-and-validation) |
| MiscViews | Node card: capacity, not utilisation; Inspect opens the panel | [nodes.md § Node List](../../features/ui/nodes.md#node-list) |
| MiscViews | Pressure is the used share, never reclaimable space | [nodes.md § Node List](../../features/ui/nodes.md#node-list) |
| MiscViews | Offline nodes sort first; position agrees with the badge | [nodes.md § Filter Bar](../../features/ui/nodes.md#filter-bar) |
| MiscViews | Action glyphs | [activity-settings.md § Action Icons](../../features/ui/activity-settings.md#action-icons) |
| MiscViews | Activity orders by time only | [activity-settings.md § Ordering — time only, no column sorting](../../features/ui/activity-settings.md#ordering--time-only-no-column-sorting) |
| MiscViews | Load-older paging; arrow omitted with no route | [layout.md § Pagination (.pager)](../../features/ui/visual/layout.md#pagination-pager); [activity-settings.md § Activity](../../features/ui/activity-settings.md#activity) |
| NodeDetail | Volumes opt-in; image and cache floors | [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) |
| NodeDetail | Prune preview: run or not run, dated, admin-only | [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) |
| NodeDetail | Pressure as a header badge | [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) |
| NodeDetail | Workloads by name; one capacity tile | [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) |
| NodeDetail | Containers as cards; shared reading and tiers | [containers.md § Container List](../../features/ui/containers.md#container-list); [containers.md § Filter Bar](../../features/ui/containers.md#filter-bar) |
| Overlays | Canonical scope lines | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| Overlays | Danger focuses Cancel; Esc stays in the dialog | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| Overlays | Diff in the preflight | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| Overlays | Palette: groups, word matching, nine results, combobox | [command-search.md § Command Palette](../../features/ui/command-search.md#command-palette); [accessibility.md § ARIA Roles](../../features/ui/accessibility.md#aria-roles) |
| Overlays | ANSI subset; search and download see plain text | [tokens.md § Log colour tokens](../../features/ui/visual/tokens.md#log-colour-tokens); [panels-and-overlays.md § Logs Tab](../../features/ui/panels-and-overlays.md#logs-tab) |
| Overlays | One Live tail control; zone badge; per-task or all | [panels-and-overlays.md § Logs Tab](../../features/ui/panels-and-overlays.md#logs-tab) |
| Overlays | Shell probed, not picked; override is a new session; probe trace | [panels-and-overlays.md § Terminal Tab](../../features/ui/panels-and-overlays.md#terminal-tab); [error-empty-loading-states.md § No shell in the image](../../features/ui/error-empty-loading-states.md#no-shell-in-the-image) — decision 29 |
| Overlays | Audit disclosure at open; "End session", never "kill" | [panels-and-overlays.md § Terminal Tab](../../features/ui/panels-and-overlays.md#terminal-tab); [content.md § Microcopy](../../features/ui/content.md#microcopy) |
| Overlays | Node inspect is `docker info`, with Runhold's block apart | [nodes.md § Operational Actions](../../features/ui/nodes.md#operational-actions) |
| Overlays | Panel geometry: resize, clamp, full screen, phone | [panels-and-overlays.md § Resize](../../features/ui/panels-and-overlays.md#resize); [panels-and-overlays.md § Automatic full screen](../../features/ui/panels-and-overlays.md#automatic-full-screen) |
| Overlays | Focus moves to the panel; Esc order; `F` | [accessibility.md § Focus Management](../../features/ui/accessibility.md#focus-management); [keyboard-shortcuts.md § Pane Control](../../features/ui/keyboard-shortcuts.md#pane-control) |
| Overlays | Toasts announced politely | [accessibility.md § Live Regions](../../features/ui/accessibility.md#live-regions) — decision 34 |
| Overlays | Pseudo-IDs, demo knobs | Retired 3 |
| Resources | Tables on desktop, stacked cards on phones | [layout.md § Tables → Cards (.tbl.flip)](../../features/ui/visual/layout.md#tables--cards-tblflip) |
| Resources | Three verdicts; unknown is never safe | [resources.md § Shared actions](../../features/ui/resources.md#shared-actions); [resources.md § Networks](../../features/ui/resources.md#networks) |
| Resources | Column order, digests do not sort, platform in the expansion, failure class | [resources.md § Images](../../features/ui/resources.md#images) |
| Settings | Sections; content-driven height; no editors | [activity-settings.md § Maintenance config source](../../features/ui/activity-settings.md#maintenance-config-source); `web/src/pages/SettingsPage.vue` |
| Settings | Registries: hosts only, never credentials | [activity-settings.md § Registries](../../features/ui/activity-settings.md#registries) |
| Settings | Terminal sessions; contents never recorded; detached is neutral | [activity-settings.md § Terminal policy](../../features/ui/activity-settings.md#terminal-policy) |
| Settings | Agents keyed by enrolment; skew neutral; error disclosure; revoked marker | [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) |
| Settings | Auth, RBAC, sinks read-only | [activity-settings.md § Authentication](../../features/ui/activity-settings.md#authentication); [activity-settings.md § RBAC](../../features/ui/activity-settings.md#rbac); [activity-settings.md § Audit sinks](../../features/ui/activity-settings.md#audit-sinks) |
| Shell | Nav order; no Docs item | [navigation.md § Main Navigation](../../features/ui/navigation.md#main-navigation) |
| Shell | Attention only, hidden at zero, announced once | [navigation.md § Attention-count badges](../../features/ui/navigation.md#attention-count-badges) |
| Shell | Top bar holds global chrome only | [navigation.md § Top Bar](../../features/ui/navigation.md#top-bar) |
| Shell | Account chip has no sign-out | [navigation.md § Top Bar](../../features/ui/navigation.md#top-bar) |
| Shell | One search entry, two shortcuts | [command-search.md § Global Search](../../features/ui/command-search.md#global-search); [keyboard-shortcuts.md § Search and Command Palette](../../features/ui/keyboard-shortcuts.md#search-and-command-palette) |
| Shell | Demo switch | Retired 3 |
| WorkloadDetail | Page order; observe, never author | [workloads.md § Layout](../../features/ui/workloads.md#layout); [principles.md § 2.6 No Deployment Authoring](../../features/principles.md#26-no-deployment-authoring) |
| WorkloadDetail | Container-backed workloads read one instance and say so | [workloads.md § Per-type section rendering (v0.6)](../../features/ui/workloads.md#per-type-section-rendering-v06) |
| WorkloadDetail | No load figures; no Open logs; logs from an instance | [workloads.md § Per-type section rendering (v0.6)](../../features/ui/workloads.md#per-type-section-rendering-v06) |
| WorkloadDetail | Refresh reason order; a paused rollout says what must happen | [workloads.md § Sticky Band](../../features/ui/workloads.md#sticky-band) |
| WorkloadDetail | Release line beside the update state; silence when nothing newer | [workloads.md § Image and Update Information](../../features/ui/workloads.md#image-and-update-information); [badges.md § Release badge](../../features/ui/visual/badges.md#release-badge) |
| WorkloadDetail | Refresh history: local time, 60-character cut, Swarm only | `web/src/components/RefreshHistoryTable.vue`; [workloads.md § Per-type section rendering (v0.6)](../../features/ui/workloads.md#per-type-section-rendering-v06) |
| WorkloadDetail | Instances act per row; All instances confirms | [workloads.md § Instance Actions (v0.6)](../../features/ui/workloads.md#instance-actions-v06) |
| WorkloadDetail | `runhold.description` verbatim in the header | [labels.md § runhold.group and runhold.description (v0.7+)](../../features/labels.md#runholdgroup-and-runholddescription-v07) |
| WorkloadDetail | Timeline is a service feed | [workloads.md § Section Grid](../../features/ui/workloads.md#section-grid) |
| Workloads | Cards, not rows; action bar; reasons when offline | [workloads.md § Workload List](../../features/ui/workloads.md#workload-list); [actions-and-edge-cases.md § Disabled-With-Reason Tooltip](../../features/ui/actions-and-edge-cases.md#disabled-with-reason-tooltip) |
| Workloads | Project breadcrumb; replicas, no CPU; group quiet | [workloads.md § Workload List](../../features/ui/workloads.md#workload-list) |
| Workloads | "Updates available" means what Runhold can apply | [workloads.md § Filter Bar](../../features/ui/workloads.md#filter-bar) |
| Workloads | Attention tiers; no Type, status or CPU sort | [workloads.md § Sort (v0.8)](../../features/ui/workloads.md#sort-v08) |
| Workloads | Group facet absent when nothing declares one; Clear keeps the order | [workloads.md § Filter Bar](../../features/ui/workloads.md#filter-bar); [workloads.md § Sort (v0.8)](../../features/ui/workloads.md#sort-v08) |
| common | Glyph vocabulary; paused against update-paused | [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) |
| common | Container reading order: failure outranks neutral | [containers.md § Filter Bar](../../features/ui/containers.md#filter-bar); [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) |
| common | Workload health is the worst live verdict | [workloads.md § Workload List](../../features/ui/workloads.md#workload-list) |
| common | Update tooltip; greyed when offline | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) — decision 27 |
| common | Release badge and pill | [badges.md § Release badge](../../features/ui/visual/badges.md#release-badge) |
| common | One predicate and field per release status | `crates/runhold-controller/src/api/workloads.rs`; `web/src/lib/releaseStatus.ts` |
| common | Canonical project and type label | [badges.md § Type chip](../../features/ui/visual/badges.md#type-chip); [workloads.md § Workload List](../../features/ui/workloads.md#workload-list) |
| common | Audit result names; indeterminate is neutral | [activity-settings.md § Action Icons](../../features/ui/activity-settings.md#action-icons) |
| common | One digest rule: 9 and 4 | [iconography.md § Typography as data iconography](../../features/ui/visual/iconography.md#typography-as-data-iconography) — decision 14 |
| common | Force-refresh eligibility has one definition | [workloads.md § Progressive enrichment — placeholders](../../features/ui/workloads.md#progressive-enrichment--placeholders) |
| common | Agent pill: hollow dot for offline | [badges.md § Agent status pill](../../features/ui/visual/badges.md#agent-status-pill) |
| common | Copy is a real button, copies the full value, announced | [iconography.md § Typography as data iconography](../../features/ui/visual/iconography.md#typography-as-data-iconography); `web/src/components/detail/CopyableId.vue` |
| common | Filter, sort and menu chips | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) |
| common | RelTime, Pager, SortTh, RetryCountdown | [layout.md § Timestamps (.reltime / .tz-badge)](../../features/ui/visual/layout.md#timestamps-reltime--tz-badge); [layout.md § Pagination (.pager)](../../features/ui/visual/layout.md#pagination-pager); [layout.md § Sortable header (.th-sort)](../../features/ui/visual/layout.md#sortable-header-th-sort); [states.md § Connection lost (controller unreachable)](../../features/ui/visual/states.md#connection-lost-controller-unreachable) — decision 13 |
| common | Skeleton and empty state | [states.md § Loading — skeleton](../../features/ui/visual/states.md#loading--skeleton); [states.md § Empty states](../../features/ui/visual/states.md#empty-states) — decision 15, decision 28 |
| icons | Lucide as inline SVG | Retired 3 |

## ui_kits/console/ CSS comments

| Where | Rule | Home or decision |
| --- | --- | --- |
| badges.css | One vocabulary for every status chip; glyphs 11–15px are anatomy | [badges.md § Runhold Badges — Visual Contracts](../../features/ui/visual/badges.md#runhold-badges--visual-contracts); `web/src/styles/badges.css` |
| badges.css | Live pulse from the chip's own colour; killed by reduced motion | [badges.md § Status badge](../../features/ui/visual/badges.md#status-badge) — decision 18 |
| badges.css | Offline pill hollow, amber | [badges.md § Agent status pill](../../features/ui/visual/badges.md#agent-status-pill) |
| badges.css | Stale update badge is a desaturating effect | [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) — decision 27 |
| badges.css | Sort chip quieter than a filter chip; no selected state | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) |
| badges.css | Quick-filter track never breaks inside | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) |
| badges.css | Card action at least 36px, touch-friendly | [viewports.md § Touch Targets and Gestures](../../features/ui/viewports.md#touch-targets-and-gestures); `web/src/components/ui/button/Button.vue` |
| buttons.css | Variants, sizes, states; one definition | `web/src/components/ui/button/Button.vue` |
| buttons.css | Half-pixel press settle | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) — decision 10 |
| buttons.css | Disabled-reason tooltip; end anchoring | [states.md § Disabled with a reason (BlockedBtn)](../../features/ui/visual/states.md#disabled-with-a-reason-blockedbtn) |
| buttons.css | Marketing size | Retired 1 |
| console.css | Banners scroll away, band stays pinned, until a panel docks | [panels-and-overlays.md § Placement and push semantics](../../features/ui/panels-and-overlays.md#placement-and-push-semantics); `web/src/styles/main.css` |
| console.css | Detail band opaque, never blurred | [layout.md § Transparency and blur](../../features/ui/visual/layout.md#transparency-and-blur) — decision 17 |
| console.css | Panel pushes; no scrim; resize keeps its animation | [layout.md § Runtime panel (.rpanel)](../../features/ui/visual/layout.md#runtime-panel-rpanel); `web/src/styles/runtime-panel.css` |
| console.css | Panel header: identity truncates, controls stay | [layout.md § Runtime panel (.rpanel)](../../features/ui/visual/layout.md#runtime-panel-rpanel); [panels-and-overlays.md § Header contract](../../features/ui/panels-and-overlays.md#header-contract) |
| console.css | ANSI colours: dim and combinations | [logs.md § 7.6 Logs](../../features/observability/logs.md#76-logs) |
| console.css | Row padding follows density, one step roomier or tighter | `web/src/components/maintenance/MaintJobRow.vue`; `web/src/components/ActivityRow.vue` |
| console.css | Run outcome never truncates; its detail does | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) — decision 33 |
| console.css | Toolbars of one height, so a tab switch does not shift | `web/src/styles/runtime-panel.css` |
| console.css | Inventory tiles: capped width, one row when they fit | `web/src/components/InventoryStrip.vue` |
| console.css | Digest tones in the Images table; failure class is a label | [resources.md § Images](../../features/ui/resources.md#images) |
| console.css | Unknown consumers get their own colour | `web/src/styles/badges.css` |
| console.css | Settings grid track may shrink; content-driven height | `web/src/pages/SettingsPage.vue` |
| console.css | Empty state inside the settings card, not nested | `web/src/components/settings/SettingsAgentsSection.vue` |
| console.css | Pinned Actions column with one flat edge gradient | `web/src/styles/tables.css`; [tokens.md § Overlay & utility tokens](../../features/ui/visual/tokens.md#overlay--utility-tokens) |
| console.css | Prune preview excludes volumes | [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) |
| console.css | Fluid card grids with no breakpoint of their own | [viewports.md § Tables → Cards](../../features/ui/viewports.md#tables--cards) — decision 8 |
| console.css | Cards follow density | `web/src/components/WorkloadCard.vue`; `web/src/components/ContainerCard.vue` |
| console.css | Project breadcrumb capped | `web/src/components/WorkloadCard.vue` |
| console.css | Node stats 2×2 | [nodes.md § Node List](../../features/ui/nodes.md#node-list) |
| console.css | Responsive shell: rail, off-canvas, flip, sheets; full parity | [viewports.md § Layout Reflow](../../features/ui/viewports.md#layout-reflow); [viewports.md § Degradation Rule](../../features/ui/viewports.md#degradation-rule) |
| console.css | Detail grid: 12 columns, equal-height rows | [philosophy.md § Reference grid](../../features/ui/philosophy.md#reference-grid) — decision 6 |
| console.css | Flipped row buttons are 44px | [viewports.md § Touch Targets and Gestures](../../features/ui/viewports.md#touch-targets-and-gestures) |
| console.css | Indeterminate is neutral, not amber | [activity-settings.md § Action Icons](../../features/ui/activity-settings.md#action-icons) |
| console.css | Error disclosure, bounded width; skew neutral | [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) |
| console.css | Screen-reader-only copy confirmations | `web/src/components/detail/CopyableId.vue` |
| console.css | Page-enter fade, leaning chevron, breathing health dot, thin scrollbars, lit top edge | Retired by the owner: decision 32 |
| console.css | Press scale on icon controls | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) — decision 10 |
| console.css | Demo state switch | Retired 3 |
| dialog.css | One shell, slots, five variants, modifiers | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog.css | Verb glyph repeated; footer pinned; hint says why | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs) |
| dialog.css | Override is an audited switch in the preflight | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs); [runtime-actions.md § 8.10 Protect-label override (v0.6)](../../features/runtime-actions.md#810-protect-label-override-v06) |
| dialog.css | Scrim only for overlays that block the page | [layout.md § Runtime panel (.rpanel)](../../features/ui/visual/layout.md#runtime-panel-rpanel) |
| forensics.css | Digest rows: declared, same, different; compact diff | [workloads.md § Image and Update Information](../../features/ui/workloads.md#image-and-update-information); `web/src/styles/forensics.css` |
| inputs.css | Input shell, sizes, ring; invalid and help rows | `web/src/styles/inputs.css`; [accessibility.md § Forms and Validation](../../features/ui/accessibility.md#forms-and-validation) |
| maintenance.css | Offline marker: icon and label, amber | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) |
| maintenance.css | Dry-run sheet: blast radius first; scrollers do not shrink | [maintenance.md § Dry run (preflight)](../../features/ui/maintenance.md#dry-run-preflight); `web/src/styles/dialog.css` |
| maintenance.css | Job editor styles | [maintenance.md § Job source](../../features/ui/maintenance.md#job-source) — decision 19 |
| pickers.css | Density, stacking below 560px, capped time column | `web/src/components/RangePicker.vue`; `web/src/components/TimePicker.vue` — decision 35 |
| surfaces.css | Shared shells, banner family, connection strip | [states.md § Banners](../../features/ui/visual/states.md#banners); [states.md § Connection lost (controller unreachable)](../../features/ui/visual/states.md#connection-lost-controller-unreachable) — decision 2 |
| tables.css | Table contract, density padding, opt-in hover, row header | [layout.md § Tables (.tbl)](../../features/ui/visual/layout.md#tables-tbl); `web/src/styles/tables.css` |
| tables.css | Sort, pager, reltime, zone badge | [layout.md § Sortable header (.th-sort)](../../features/ui/visual/layout.md#sortable-header-th-sort); [layout.md § Pagination (.pager)](../../features/ui/visual/layout.md#pagination-pager); [layout.md § Timestamps (.reltime / .tz-badge)](../../features/ui/visual/layout.md#timestamps-reltime--tz-badge) — decision 13 |
| tables.css | Tooltips in the Actions column open leftward | [layout.md § Disabled action tooltips in a table](../../features/ui/visual/layout.md#disabled-action-tooltips-in-a-table) |
| index.html | Kit page | Retired 3 |

## ui_kits/console/data.js comments

| Where | Rule | Home or decision |
| --- | --- | --- |
| Fixture shape, aliases, coverage notes | What each fixture is for | Retired 3 |
| Nodes and agents | Degraded blocks node actions; an agent may have no node; revoked is not a status | [nodes.md § Agent Status](../../features/ui/nodes.md#agent-status); [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) |
| Workloads | Update and release are separate answers; no release object is not "none" | [images.md § 9.5 Release Detection](../../features/images.md#95-release-detection); [badges.md § Release badge](../../features/ui/visual/badges.md#release-badge) |
| Tasks | A task may fail before it has a container | [workloads.md § Instances](../../features/ui/workloads.md#instances) |
| Containers | Unknown values are —, never invented | [content.md § Numbers, times and identifiers](../../features/ui/content.md#numbers-times-and-identifiers) |
| Resources | Incomplete evidence reads unknown, never safe; a zero count from it is not zero | [resources.md § Networks](../../features/ui/resources.md#networks); [data-model.md § Inventory completeness](../../features/data-model.md#inventory-completeness) |
| Resources | Protected and unused: Remove is offered and blocks inside the preflight | [layout.md § Alert dialogs](../../features/ui/visual/layout.md#alert-dialogs); [runtime-actions.md § 8.10 Protect-label override (v0.6)](../../features/runtime-actions.md#810-protect-label-override-v06) |
| Resources | Consumers and "Used by" come from one derivation | [resources.md § Shared actions](../../features/ui/resources.md#shared-actions) |
| Images | Running digest is always known; remote may be absent; check age | [resources.md § Images](../../features/ui/resources.md#images) — decision 36 |
| Timeline | Merged sources; a Runhold operation is an audit row | [workloads.md § Layout](../../features/ui/workloads.md#layout) |
| Maintenance | Job sources ui and file | [maintenance.md § Job source](../../features/ui/maintenance.md#job-source) — decision 19 |
| Maintenance | A run's summary is its four counts | [maintenance.md § Job detail](../../features/ui/maintenance.md#job-detail) |
| Activity | Rows state target type, API result and outcome; indeterminate must not be read past | [activity-settings.md § What the detail cell is backed by](../../features/ui/activity-settings.md#what-the-detail-cell-is-backed-by); [activity-settings.md § Action Icons](../../features/ui/activity-settings.md#action-icons) |
| Activity | A skip is a success with its reason; registry text is never recorded | [activity-settings.md § What the detail cell is backed by](../../features/ui/activity-settings.md#what-the-detail-cell-is-backed-by); [activity-settings.md § Action Icons](../../features/ui/activity-settings.md#action-icons) |
| Activity | "terminal.start" says the session was accepted, not opened | [terminal.md § Audit contract](../../features/observability/terminal.md#audit-contract) |
| Logs | ANSI escapes render; search and download see text | [panels-and-overlays.md § Logs Tab](../../features/ui/panels-and-overlays.md#logs-tab) |
| Shells | Candidates in probe order; the agent attaches the first | [panels-and-overlays.md § Terminal Tab](../../features/ui/panels-and-overlays.md#terminal-tab) — decision 29 |

## ui_kits/web/

| Where | Rule | Home or decision |
| --- | --- | --- |
| README, Landing.jsx, site.css | Landing page layout, copy and placeholders | Retired 1 |
| README Notes | Radial wash is the only decorative gradient | Retired 1 |
| README Notes | Never a decorative gradient behind data | [foundations.md § Backgrounds](../../features/ui/visual/foundations.md#backgrounds) |
| index.html | The marketing site is dark-only | Retired 1 |
| Scope section | What Runhold is and is not | [product.md § 1.3 Longer Description](../../features/product.md#13-longer-description); [principles.md § 2.6 No Deployment Authoring](../../features/principles.md#26-no-deployment-authoring) |

## design-system-guard skill

| Where | Rule | Home or decision |
| --- | --- | --- |
| §1, §2 | Sources and precedence against the kit | Prototype authority: removed with the export |
| §2 | Find which side is stale before changing either | [foundations.md § Changing a visual rule](../../features/ui/visual/foundations.md#changing-a-visual-rule) |
| §3 | No raw colour, number or arbitrary Tailwind value | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §3 | Compose before adding a token | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §4 | Reuse, compose and extend primitives; fork only with a reason | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §4 | `cn()` for conditional classes | [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §4 | `<script setup>`, scoped styles on tokens | `AGENTS.md`; [foundations.md § Token rules](../../features/ui/visual/foundations.md#token-rules) |
| §5 | States, focus, reduced motion, densities, no colour alone | [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states); [foundations.md § Motion](../../features/ui/visual/foundations.md#motion); [foundations.md § Spacing](../../features/ui/visual/foundations.md#spacing) |
| §6 | Workflow: update specs with the change; check both themes and densities | [foundations.md § Changing a visual rule](../../features/ui/visual/foundations.md#changing-a-visual-rule); [foundations.md § Themes](../../features/ui/visual/foundations.md#themes); [foundations.md § Spacing](../../features/ui/visual/foundations.md#spacing) |
| adding-a-token | When, where and how to name one | [foundations.md § Adding a token](../../features/ui/visual/foundations.md#adding-a-token) |
| states-a11y | State rules: skeleton, error families, empty, destructive, stale | [states.md § Loading — skeleton](../../features/ui/visual/states.md#loading--skeleton); [states.md § Error families](../../features/ui/visual/states.md#error-families); [states.md § Empty states](../../features/ui/visual/states.md#empty-states); [states.md § Stale data](../../features/ui/visual/states.md#stale-data) |
| states-a11y | Agent-offline blocks and greys update badges | [nodes.md § Agent Status](../../features/ui/nodes.md#agent-status); [badges.md § Update badge](../../features/ui/visual/badges.md#update-badge) |
| states-a11y | Focus ring, label with colour, contrast in both themes | [tokens.md § Focus token](../../features/ui/visual/tokens.md#focus-token); [foundations.md § Interaction states](../../features/ui/visual/foundations.md#interaction-states) |
| states-a11y | No breakpoint of its own; no compact-only spacing | [foundations.md § Spacing](../../features/ui/visual/foundations.md#spacing) |

## Prose comparisons in docs/features

| Where | Rule | Home or decision |
| --- | --- | --- |
| README.md Open Items | "Workload card Restart dispatches on click": stale, it confirms (`WorkloadCard.test.ts:810`) | [workloads.md § Quick Actions](../../features/ui/workloads.md#quick-actions) — removed |
| README.md Open Items | "Scan Run now opens a confirm": stale, it runs at once (`MaintJobRow.test.ts:146`, `MaintenanceJobDetailPage.test.ts:366`) | [maintenance.md § Page layout (list)](../../features/ui/maintenance.md#page-layout-list) — removed |
| README.md Open Items | Policy-exclusion count: still true. Scope & targets prints no count (`JobScopeSection.vue`), and a run lists a current target as `skipped` with only a sentence to tell it apart (`evaluate.rs`) | Stays an [Open Item](../../features/README.md#open-items) |
| roadmap.md v0.1 | "Prototype-faithful placeholders" | [workloads.md § Progressive enrichment — placeholders](../../features/ui/workloads.md#progressive-enrichment--placeholders) — reworded |
| activity-settings.md | "In both the kit and the product" | [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) — reworded |
| nodes.md | Kit caveat on the role model | [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) — kept as a rule |
| viewports.md | "Used throughout the kit" | [viewports.md § Detail and Settings Grids](../../features/ui/viewports.md#detail-and-settings-grids) — reworded |
| Nodes, Containers, Workloads, Resources, Activity | "Filter bar spec card" | [badges.md § Filter-bar controls](../../features/ui/visual/badges.md#filter-bar-controls) — repointed |
| ui/*.md headers, frontend.md, ui/README.md, keyboard-shortcuts.md | Canonical UI headers and prototype authority | Prototype authority: removed with the export |

## Contract and spec pages read against each other

| Where | Rule | Home or decision |
| --- | --- | --- |
| layout.md § App shell | Elements of the top bar | [layout.md § App shell](../../features/ui/visual/layout.md#app-shell); [navigation.md § Top Bar](../../features/ui/navigation.md#top-bar) — decision 3 |
| layout.md, viewports.md | Columns of .nd-grid | [layout.md § Named layout grids](../../features/ui/visual/layout.md#named-layout-grids); [viewports.md § Detail and Settings Grids](../../features/ui/viewports.md#detail-and-settings-grids); [nodes.md § Node Detail](../../features/ui/nodes.md#node-detail) — decision 4 |
| activity-settings.md § Agents | Heartbeat threshold | [activity-settings.md § Agents](../../features/ui/activity-settings.md#agents) — decision 30 |
| frontend.md § Terminal UI | What End session does | [frontend.md § Terminal UI](../../features/technical-stack/frontend.md#terminal-ui); [terminal.md § Ending a session](../../features/observability/terminal.md#ending-a-session) — decision 31 |

## Visual rules moved to the design snapshot

The six `docs/features/ui/visual/` pages kept behaviour, copy and accessibility, and gave how the
console looks to the snapshot (2026-12-05), each section pointing at its home there. A rule left
only where the snapshot says the same thing.

| Where | Rule | Home |
| --- | --- | --- |
| foundations.md intro | aesthetic paragraph | [README.md § Visual foundations](../../design_system/README.md#visual-foundations) |
| foundations.md § Themes | the section | [README.md § Theme](../../design_system/README.md#theme) |
| foundations.md § Backgrounds | the section | [README.md § Backgrounds](../../design_system/README.md#backgrounds) |
| foundations.md § Colour | the section | [README.md § Color](../../design_system/README.md#color) |
| foundations.md § Type | the section | [README.md § Type](../../design_system/README.md#type) |
| foundations.md § Spacing | the section | [README.md § Spacing and layout](../../design_system/README.md#spacing-and-layout) |
| foundations.md § Motion | the section | [README.md § Motion](../../design_system/README.md#motion) |
| foundations.md § Interaction states | Hover; Press; Selected; Disabled; Destructive | [README.md § Interaction states](../../design_system/README.md#interaction-states) |
| tokens.md intro | Theme switching callout | [tokens.md](../../design_system/tokens.md) |
| tokens.md § Surface tokens | the section | [tokens.md § Surface tokens](../../design_system/tokens.md#surface-tokens) |
| tokens.md § Text tokens | the section | [tokens.md § Text tokens](../../design_system/tokens.md#text-tokens) |
| tokens.md § Status tokens | the section | [tokens.md § Status tokens](../../design_system/tokens.md#status-tokens) |
| tokens.md § Action tokens | the section | [tokens.md § Action tokens](../../design_system/tokens.md#action-tokens) |
| tokens.md § Border tokens | the section | [tokens.md § Border tokens](../../design_system/tokens.md#border-tokens) |
| tokens.md § Focus token | table; prose | [tokens.md § Focus token](../../design_system/tokens.md#focus-token) |
| tokens.md § Operational tokens | Agent offline callout | [tokens.md § Operational tokens](../../design_system/tokens.md#operational-tokens) |
| tokens.md § Density tokens | table; prose | [tokens.md § Density tokens](../../design_system/tokens.md#density-tokens) |
| tokens.md § Overlay & utility tokens | the section | [tokens.md § Overlay & utility tokens](../../design_system/tokens.md#overlay--utility-tokens) |
| tokens.md § Z-scale tokens | the section | [tokens.md § Z-scale tokens](../../design_system/tokens.md#z-scale-tokens) |
| tokens.md § Typography tokens | the section | [tokens.md § Typography tokens](../../design_system/tokens.md#typography-tokens) |
| tokens.md § Spacing and radii | the section | [tokens.md § Spacing and radii](../../design_system/tokens.md#spacing-and-radii) |
| tokens.md § Runtime panel tokens | the section | [tokens.md § Runtime panel tokens](../../design_system/tokens.md#runtime-panel-tokens) |
| tokens.md § Runtime panel breakpoints | table | [tokens.md § Runtime panel breakpoints](../../design_system/tokens.md#runtime-panel-breakpoints) |
| tokens.md § Log colour tokens | the section | [tokens.md § Log colour tokens](../../design_system/tokens.md#log-colour-tokens) |
| tokens.md § Shell tokens | the value | [tokens.md § Shell tokens](../../design_system/tokens.md#shell-tokens) |
| tokens.md § Modal tokens | the values | [tokens.md § Modal tokens](../../design_system/tokens.md#modal-tokens) |
| tokens.md § Motion tokens | table | [tokens.md § Motion tokens](../../design_system/tokens.md#motion-tokens) |
| badges.md intro | glyph size sentence | [docs/components/badges.md](../../design_system/docs/components/badges.md) |
| badges.md § Status badge | table, except Stopped, Scaled to 0 and Replaced; status pill + pulse; Anatomy | [badges.md § Status badge](../../design_system/docs/components/badges.md#status-badge) |
| badges.md § Update badge | table; info-blue / neutral note; offline greyed | [badges.md § Update badge](../../design_system/docs/components/badges.md#update-badge) |
| badges.md § Condition badges | intro; table; Anatomy | [badges.md § Condition badges](../../design_system/docs/components/badges.md#condition-badges) |
| badges.md § Agent status pill | table; amber not red; Online dot fade | [badges.md § Agent status pill](../../design_system/docs/components/badges.md#agent-status-pill) |
| badges.md § Filter-bar controls | the controls' look | `FilterBar`, `QuickFilters`, `FilterChip` and `SortChip` in [components/](../../design_system/components) |
| badges.md § Type chip | the section | [badges.md § Type chip](../../design_system/docs/components/badges.md#type-chip) |
| badges.md § Stale marker | anatomy | [badges.md § Stale marker](../../design_system/docs/components/badges.md#stale-marker) |
| iconography.md § Icon system | Lucide, stroke, joins; Stroke, not fill; Colour currentColor; Stroke width; No emoji | [iconography.md § Icon system](../../design_system/docs/components/iconography.md#icon-system) |
| iconography.md § Common glyph table | the section | [iconography.md § Common glyph table](../../design_system/docs/components/iconography.md#common-glyph-table) |
| iconography.md § Status dots | the dot shapes | [iconography.md § Status dots](../../design_system/docs/components/iconography.md#status-dots) |
| iconography.md § Logo and brand mark | mark description; colour file; favicon; wordmark; meaning | [iconography.md § Logo and brand mark](../../design_system/docs/components/iconography.md#logo-and-brand-mark) |
| iconography.md § Typography as data iconography | Mono; tabular numerals | [iconography.md § Typography as data iconography](../../design_system/docs/components/iconography.md#typography-as-data-iconography) |
| layout.md § App shell | grid + diagram; Sidebar contents; agent-offline banner position | [layout.md § App shell](../../design_system/docs/components/layout.md#app-shell) |
| layout.md § Runtime panel (.rpanel) | structure + diagram; table: Surface/border, Full screen, Scrim; handle + header drop order | [layout.md § Runtime panel (`.rpanel`)](../../design_system/docs/components/layout.md#runtime-panel-rpanel) |
| layout.md § Named layout grids | table; prose | [layout.md § Named layout grids](../../design_system/docs/components/layout.md#named-layout-grids) |
| layout.md § Workload card (.wcard) anatomy | diagram; token details | [layout.md § Workload card (`.wcard`) anatomy](../../design_system/docs/components/layout.md#workload-card-wcard-anatomy) |
| layout.md § Tables (.tbl) | hairlines, cell padding, header type | [layout.md § Tables](../../design_system/docs/components/layout.md#tables-tbl) |
| layout.md § Sortable header (.th-sort) | the section's look | [layout.md § Sortable header](../../design_system/docs/components/layout.md#sortable-header-th-sort) |
| layout.md § Pagination (.pager) | the section's look | [layout.md § Pagination](../../design_system/docs/components/layout.md#pagination-pager) |
| layout.md § Timestamps (.reltime / .tz-badge) | the section's look | [layout.md § Timestamps](../../design_system/docs/components/layout.md#timestamps-reltime--tz-badge) |
| layout.md § Disabled action tooltips in a table | the tooltip's look | [states.md § Disabled with a reason](../../design_system/docs/components/states.md#disabled-with-a-reason-blockedbtn) |
| layout.md § Tables → Cards (.tbl.flip) | the section's look | [layout.md § Tables → Cards](../../design_system/docs/components/layout.md#tables--cards-tblflip) |
| layout.md § Breakpoints | Sidebar reflow | [layout.md § Breakpoints](../../design_system/docs/components/layout.md#breakpoints) |
| layout.md § Alert dialogs | Visual contract: Desktop; Visual contract: Phone; Visual contract: Danger tone; Visual contract: Blocked | [layout.md § Alert dialogs](../../design_system/docs/components/layout.md#alert-dialogs) |
| layout.md § Corner radii | the section | [layout.md § Corner radii](../../design_system/docs/components/layout.md#corner-radii) |
| layout.md § Shadows / elevation | the section | [layout.md § Shadows / elevation](../../design_system/docs/components/layout.md#shadows--elevation) |
| layout.md § Transparency and blur | the section | [layout.md § Transparency and blur](../../design_system/docs/components/layout.md#transparency-and-blur) |
| states.md § Loading — skeleton | matches final layout; shimmer; border-radius; per-page layout block | [states.md § Loading — skeleton](../../design_system/docs/components/states.md#loading--skeleton) |
| states.md § Empty states | structure; icon tile; heading; CTA; card shell; no coloured backgrounds | [states.md § Empty states](../../design_system/docs/components/states.md#empty-states) |
| states.md § Connection lost (controller unreachable) | strip + token; paused event stream | [states.md § Connection lost (controller unreachable)](../../design_system/docs/components/states.md#connection-lost-controller-unreachable) |
| states.md § Disabled with a reason (BlockedBtn) | the control and its tooltip | [states.md § Disabled with a reason (`BlockedBtn`)](../../design_system/docs/components/states.md#disabled-with-a-reason-blockedbtn) |
| states.md § Toasts | placement; surface; icon; body; radius | [states.md § Toasts](../../design_system/docs/components/states.md#toasts) |
| states.md § Banners | text; action link; severity table: icon + token columns | [states.md § Banners](../../design_system/docs/components/states.md#banners) |

Rules dropped as stale, the console agreeing with the snapshot rather than the spec:

| Where | Rule | Console and snapshot |
| --- | --- | --- |
| iconography.md § Icon system | Icon sizes 16 / 18 / 20 px | Sized per component (13 to 20 px) |
| layout.md § Breakpoints | The breakpoint table | `.wd-grid` collapses at 1180 and 860 px; the page breakpoints are [viewports.md](../../features/ui/viewports.md#breakpoints)'s |
| layout.md § App shell | Content padding | [layout.md § App shell](../../design_system/docs/components/layout.md#app-shell) |
| badges.md § Status badge | Unicode status glyphs | Lucide icons |
| states.md § Toasts | Close button `✕` in `--fg-muted` | `--fg-faint` |
| states.md § Banners | An info banner (`--info-bg`, `--info-border`, `info` icon) | No info banner ships, and the snapshot draws none |

Looks the spec keeps because the console draws them and the snapshot does not, each a row in
[design-system-upstream.md § (f)](../notes/design-system-upstream.md#f-looks-the-spec-still-states):
the operational token aliases, the Stopped, Scaled to 0 and Replaced status rows, the Unknown and
Local image update badges, the workload Release badge, two token usages, the offline-greyed update
badge, the empty-state body colour, and the toast's neutral border and action links.
