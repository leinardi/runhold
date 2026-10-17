# playwright-cli in a QA round

Run from the repository root:

```bash
npm --prefix web exec --no -- playwright-cli -s=<session> open http://127.0.0.1:8080/
npm --prefix web exec --no -- playwright-cli -s=<session> resize 390 844
npm --prefix web exec --no -- playwright-cli -s=<session> eval "() => document.title"
npm --prefix web exec --no -- playwright-cli --help
```

The tool's own guide is
`web/node_modules/@playwright/cli/node_modules/playwright-core/lib/tools/skills/playwright-cli/SKILL.md`.

## Traps

- **The AI snapshot omits some accessible names.** A dialog or menu item can look unnamed in the
  snapshot while Chromium names it correctly. Before reporting a missing name, read it with `eval`
  (`aria-labelledby`, `aria-label`, the label's text) or from Chromium's accessibility tree over
  CDP. Round 1 reported names that were there.
- **`.playwright-cli/` is shared by every session.** The newest `page-*.yml` snapshot may be
  another session's. Read the snapshot path the command printed, never "the latest file".
- **A session name is not isolation.** Two agents that share a helper script, or one that guesses
  another's session name, drive each other's browser: pages jump, dialogs open, the browser closes.
  Give each agent its own scratch directory and, for stateful flows, a private headless Chromium
  through `web/node_modules/playwright` in a one-shot script.
- **Downloads land in the repository** (an Activity export arrives in `.playwright-cli/`). Move them
  to the scratch directory.
- **jsdom habits do not apply:** this is a real browser, so measure, do not guess.

## Measuring layout

- Sideways scroll: `document.documentElement.scrollWidth > innerWidth`, at every viewport, after
  any action that adds a row.
- Which element causes it: walk the cards and compare each one's min-content width (set
  `width: min-content` on a clone, or read `scrollWidth`) with the viewport.
- Touch targets: `getBoundingClientRect()` of each button at 390 px, against 44 × 44.
- Focus: press Tab and read `document.activeElement` (its text, role and whether it is visible on
  screen).
- A flash on load: a `MutationObserver` installed with `addInitScript`, recording text with
  timestamps from the first paint.
