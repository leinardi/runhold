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

The console ships in English, Czech, German, Spanish, French, Italian, Dutch, Polish, Brazilian
Portuguese, Russian, Swedish, Ukrainian and Simplified Chinese. `SUPPORTED_LOCALES` in
`web/src/i18n/index.ts` is the one list of languages; Settings → Appearance offers them, each by its
own name. The language controls the copy, the dates and the numbers. Each catalog is complete: a key
or a plural form that is missing fails the `locales` test.

English is the source, and part of the bundle. Any other catalog is a file of its own, downloaded
when its language is used. The translations are written and reviewed by machine, each text in the
place the console shows it; corrections are welcome.

### Choosing the language

- A language chosen in Settings is stored in the browser, and always wins.
- With none stored, the console opens in the first of the browser's languages that ships, or in
  English. A detected language is never stored, so a later change in the browser is followed.
- A browser language matches its own tag, else its base language: `it-CH` opens in Italian. Every
  Portuguese is Brazilian Portuguese. `zh`, `zh-CN`, `zh-SG` and `zh-Hans` are Simplified Chinese;
  Traditional Chinese (`zh-TW`, `zh-HK`, `zh-MO`, `zh-Hant`) is not, and detection goes on to the
  next language.

A catalog is a download, so it can fail or stall. That never costs the operator the console:

- At startup the console waits 3 seconds for it at most, then opens in English. The stored choice is
  kept.
- A switch changes the language and the stored choice only once the catalog is there, with the same
  limit. The last choice wins when two overlap, and a catalog that arrives late changes nothing on
  the page.
- A toast names the language that did not load and offers **Retry**, which tries again in place.
  Choosing the language again does the same. When that fails too, as it does after an upgrade
  removed the old file, the toast offers **Reload**: the page loads again on the same route, in the
  language asked for.
- A failed catalog never reloads the page by itself, as a missing page chunk does.

### Wrapping convention

- Every user-visible string goes through `t('key')` (or the project's equivalent helper).
- Keys are namespaced by surface: `workloads.list.columns.name`, `actions.preflight.confirm`,
  `errors.connection.lost`, etc.
- Date, time, and number formatting goes through the i18n helper as well — this prevents
  `toLocaleString()` drift between components. Dates are printed in the UI's chosen locale, never
  the browser's: an English console in an Italian browser reads "Oct 16", while Italian selected in
  an English browser reads "16 ott". The named formats (`short`, `dateTime`, `time`, `withZone`) are
  the i18n `datetimeFormats`, applied through `formatDateAs` (`web/src/lib/dateFormat.ts`); the
  timezone stays the viewer's own. An ESLint rule refuses `toLocale*String` with no locale, or an
  empty list, in production code.
- Numbers with decimals go through `web/src/lib/numberFormat.ts`. It rounds as the controller does
  and writes the result with the language's decimal mark, ungrouped: 1,150 bytes are `1.1 KB` in
  English and `1,1 KB` in Italian. Size units are the language's (`web/src/lib/units.ts`); short
  durations are messages. Requests, exports and stored values never change.
- Do not build a sentence out of pieces. Lists of names, whole sentences set one after another, and
  the parts of one phrase ("All nodes where env=prod") are joined through
  `web/src/lib/punctuation.ts`, and a name put inside a sentence goes through `midSentence`:
  Chinese has marks of its own, and German nouns keep their capital. The `joinedTexts` test reads
  the joined texts in Chinese.
- The calendar's week starts on Sunday in English and Brazilian Portuguese, on Monday elsewhere.
- Two checks refuse English written in the code. ESLint's `no-raw-text` covers literal text in a
  template, between tags and in the text attributes and props that `web/src/test/textAttributes.ts`
  lists. The `hardcodedText` test covers scripts and the expressions inside templates. Neither can
  tell a lower-case word alone in a script from a Docker or API key, so a new one is looked for in
  the demo in another language.

### Plurals

A message that shows a count holds one form per plural category of the language, separated by `|`:
two in English and most others, three in Polish or Russian, one in Chinese. The raw count is passed
as the plural argument. Ratios ("2 of 3"), units and lines with several counts have one form.

**A form changes grammar only, never what the message says.** Russian uses one form for 1 and
for 21. A confirmation for every instance therefore says so in its words, at any count: "Stop all
instances of {name}? ({count})". A form may leave its count out only when it takes a single number.

### Controller text

The controller writes English. Where a code comes with the text, the console can say it in the UI's
language:

- An API refusal is translated by its `code`, for the codes whose message adds nothing to it
  (`web/src/api/errors.ts`). A message that names an operation, an agent or a label stays as it is.
- A registry failure is worded from its update state or `failureClass`. The controller's sentence is
  the more specific one, so an English console shows that; another language shows its own words,
  with the original on hover, or after them in a toast.
- Text with no code stays in English: problem details, the reasons an action is blocked, event
  titles.

The console never matches on the controller's prose to translate it.

### Dates typed into a picker

A date field shows a date as the UI's language writes it ("Mar 5, 2026", "5 mar 2026"), and reads
back exactly that. The field is as wide as the English date: a language whose short date is longer
writes it in numbers ("05.03.2026"), as German, French and Brazilian Portuguese do in most browsers.
The browser's own date library decides, so the list can differ by engine. It also reads:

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

### Fonts

The embedded IBM Plex files hold the letters of Western European languages. Two more families per
stack hold the others: `… Ext` for Central European languages (Polish, Czech) and `… Cyrillic`. Each
stack names them after its base family, and their `unicode-range` in `web/src/styles/tokens.css` lets
a browser download one only for a page that shows such a letter. Chinese uses the system's fonts:
no file is bundled for it. The `fonts` browser test draws every letter of every catalog in all three
stacks, Chinese characters left out. It checks that an English console downloads neither, a Polish
one the Ext files and no Cyrillic one, and a Russian or Ukrainian one the Cyrillic files.

### What does **not** need wrapping

- Identifiers that are user-supplied or Docker-supplied (workload names, image digests, container
  IDs, node labels).
- Code blocks and `<pre>` content.
- Developer-only debug surfaces.
- Values Docker or the API defines and shows as they are: health and rollout states, network and
  volume drivers, audit action names.
- Text the controller writes and sends without a code ([Controller text](#controller-text)).

---

## Related

- [Token reference](visual/tokens.md)
- [Accessibility](accessibility.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Activity and settings](activity-settings.md)
