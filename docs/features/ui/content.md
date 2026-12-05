# Content

[Feature index](../README.md) / [UI](README.md) / Content

How Runhold writes. The voice is a calm, precise senior operator briefing a colleague: trustworthy,
exact, never breathless. The reader is technical and the systems are sensitive.

## Tone

- Calm, declarative, operational. Short sentences. No hype and no exclamation marks.
- Precise about scope and consequence: the text says exactly what an action will do before it runs.
- Never overclaim. Runhold observes, refreshes, restarts and reports. It does not deploy, upgrade or
  fix, and no text implies that it owns or authors desired state.

## Person and address

- The operator is **you** ("You're about to remove 3 containers").
- The product is **Runhold**, or implicit ("Detected a newer digest"), and rarely "we".
- System state is third person, present tense: "2 services have drifted", "Node `swarm-03` is
  unreachable".

## Casing

- **Sentence case** for everything people read: headings, buttons, menu items, table headers
  ("Refresh image", not "Refresh Image").
- **Uppercase** is for small tracked eyebrow labels and status pills, and is set in CSS, not typed.
- Identifiers keep their real casing, in monospace: `nginx:1.27-alpine`, `swarm-03`.

## Numbers, times and identifiers

- Counts, digests, durations and timestamps are tabular monospace.
- Times follow [Timestamp precision rules](activity-settings.md#timestamp-precision-rules): relative
  in the UI, the absolute local form on hover.
- Digests follow [the one truncation rule](visual/iconography.md#typography-as-data-iconography).
- An unknown value reads `—`. It is never guessed.

## Microcopy

- Action labels are **verb-first**: "Refresh digest", "Restart", "Run now", "Remove".
- A destructive confirmation states the count and the irreversibility, and that IaC is not affected:
  *"Remove 3 stopped containers on `swarm-02`? This cannot be undone. IaC will not be affected."*
  The structure is in [Alert dialogs](visual/layout.md#alert-dialogs).
- A confirm button repeats the verb of the question. It is never OK, Yes, Confirm or Continue.
- An empty state is reassuring, never blank: *"No drift detected. Runtime matches the declared
  digests."* See [Empty](error-empty-loading-states.md#empty).
- A reminder of scope sits inline near a risky action: *"Runhold won't change your Compose files."*
- An image refresh is a same-reference digest refresh. It is never called an upgrade.
- A result toast says what happened and that it is recorded: *"Image refreshed. `api` now runs
  `sha256:1b9c44d2e…7f12`. Recorded in audit log."*
- **Dry run** is the one word for a maintenance preview.
- A session is ended, never killed ([Terminal Tab](panels-and-overlays.md#terminal-tab)).

## Punctuation

Apostrophes and quotation marks are straight (`'`, `"`), as in every string the console's catalogues
hold: a curly one does not match a search for the straight one, and translators type the straight
one. The ellipsis and the dashes keep their typographic forms (`…`, `—`, `–`).

## Emoji

None. Status is carried by typography, colour and icon glyphs.

## Related

- [Actions and edge cases](actions-and-edge-cases.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Theming and i18n](theming-and-i18n.md)
- [Foundations](visual/foundations.md)
