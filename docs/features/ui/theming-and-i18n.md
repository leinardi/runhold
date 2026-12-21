# Theming and Internationalisation

[Feature index](../README.md) / [UI](README.md) / Theming and Internationalisation

This page covers the **behavioral** rules for theme switching, density, and internationalisation.
Token definitions and CSS variable names live in the canonical token reference:

> **Token table:** [`docs/features/ui/visual/tokens.md`](visual/tokens.md)

---

## Dark Mode

Dark mode ships in v0.1. See [Roadmap
§16.1](../roadmap.md#161-version-01-swarm-first-readaction-core--done).

- Theme is user-selectable: `System` (default — follows `prefers-color-scheme`), `Light`, `Dark`.
- The full labelled selector lives under `Settings → Appearance` (see [Activity and
  settings](activity-settings.md#settings)).
- The top bar includes a quick theme-cycle button before the user chip. It cycles
  `System → Light → Dark → System` and writes the same preference as the Settings selector.
- The user's choice is persisted per browser/user in `localStorage` (no server-side storage).
- Apply `data-theme="light"` on the root element to activate the paper theme. Dark is `:root`
  default.

### Token convention

Frontend code must not hard-code hex values for colours. Reference semantic tokens only. Token
groups:

```text
surface.background    surface.elevated    surface.muted
text.primary          text.secondary      text.muted          text.inverse
status.info           status.success      status.warning      status.error
action.primary        action.danger       action.disabled
border.default        border.strong
focus.ring
```

Each group resolves to a different value per theme. Full mapping (dot-notation → CSS variable):
[`docs/features/ui/visual/tokens.md`](visual/tokens.md).

### Status tokens

Status tokens drive the badges defined in
[Accessibility](accessibility.md#status-colours-and-badges) and the severity colours in
[Notifications and toasts](notifications-and-toasts.md#severity-colour-and-icons). The same severity
uses the same token group across surfaces so a `Failed` badge, a failed-action toast, and a
connection-lost banner read as the same colour family.

Visual contract for each badge family:
[`docs/features/ui/visual/badges.md`](visual/badges.md).

### Density

Density is user-selectable alongside theme and lives in the same `Settings → Appearance` subsection.
Two levels:

- `Comfortable` (default) — standard row height and spacing; suitable for most desktop use.
- `Compact` — reduced row height and tighter padding; fits more rows on screen for users who prefer
  information-dense views.

Token convention for density-sensitive values:

```text
density.row-height          (default: 48px comfortable, 36px compact)
density.cell-padding-y      (default: 12px comfortable, 8px compact)
density.section-gap         (default: 24px comfortable, 16px compact)
```

All list tables, card grids, and timeline feeds must consume these tokens; hard-coded pixel values
for row height or cell padding are not allowed. Drawers, modals, and the top bar are not
density-sensitive — they use fixed sizing.

The user's choice is persisted per browser/user in `localStorage` alongside the theme preference.

### Reduced motion

Independent of theme, the frontend honours `prefers-reduced-motion`. Settings → Appearance's
Reduce motion switch overrides it: the choice is a browser-local preference, like theme and
density, stored and applied at start-up, so it survives leaving Settings and a reload. With no
choice stored the operating system's preference applies and is followed as it changes. See
[Accessibility](accessibility.md#motion-and-reduced-motion).

---

## Internationalisation

The product ships in English and Italian. The reader chooses the interface language in Settings →
Appearance; that browser-local preference controls both copy and date/time formatting. Further
localisation remains unscheduled; see [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled).

Frontend code must still wrap every user-visible string in the project's i18n helper from day one
(v0.1). This means a future i18n rollout is a string-table swap, not a codebase-wide refactor.

### Wrapping convention

- Every user-visible string goes through `t('key')` (or the project's equivalent helper).
- Keys are namespaced by surface: `workloads.list.columns.name`, `actions.preflight.confirm`,
  `errors.connection.lost`, etc.
- Date, time, and number formatting goes through the i18n helper as well — this prevents
  `toLocaleString()` drift between components. Dates are printed in the UI's chosen locale, never
  the browser's: an English console in an Italian browser reads "Oct 16", while Italian selected
  in an English browser reads "16 ott". The named formats (`short`, `dateTime`, `time`,
  `withZone`) are the i18n `datetimeFormats`, applied through `formatDateAs`
  (`web/src/lib/dateFormat.ts`); the timezone stays the viewer's own. An ESLint rule refuses
  `toLocale*String` with no locale, or an empty list, in production code.
- Pluralisation and gender are handled by the helper; do not concatenate strings.
- Two checks refuse English written in the code. ESLint's `no-raw-text` covers literal text in a
  template, between tags and in the text attributes and props that `web/src/test/textAttributes.ts`
  lists. The `hardcodedText` test covers scripts and the expressions inside templates. Neither can
  tell a lower-case word alone in a script from a Docker or API key, so a new one is looked for in
  the demo in another language.

### Dates typed into a picker

A date field shows a date as the UI's language writes it ("Mar 5, 2026", "5 mar 2026"), and reads
back exactly that. It also reads:

- `YYYY-MM-DD`, in every language;
- a month written by its full name, or by enough of it to be told from the others;
- numbers alone, only in the order of the language: month first in English, day first in Italian,
  year first in Chinese and Swedish. Another order is refused, not guessed at.

A refused entry, one the field cannot read or a date outside the dates it allows, stays on screen
with its error. While a range picker's field shows one, Apply is off, so the range applied is always
the one the fields show.

The calendar's month and weekday names follow the language too. The value a picker hands on is the
same in every language.

When the language changes while a field holds a date, the date is written again in the new language.
Text typed and not yet committed stays as typed, with its error if it has one, and is read by the
language it was typed in. The change itself commits nothing.

### What does **not** need wrapping

- Identifiers that are user-supplied or Docker-supplied (workload names, image digests, container
  IDs, node labels).
- Code blocks and `<pre>` content.
- Developer-only debug surfaces.
- Values Docker or the API defines and shows as they are: health and rollout states, network and
  volume drivers, audit action names.
- Text the controller writes and sends without a code, such as a problem's detail. It stays in
  English.

---

## Related

- [Token reference](visual/tokens.md)
- [Accessibility](accessibility.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Activity and settings](activity-settings.md)
