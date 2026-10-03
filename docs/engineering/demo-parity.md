# Demo parity harness

The console prototype (`docs/design_system/ui_kits/console/`) and the Vue console in demo mode
render the same fixture, `data.js`. The harness drives both through the same scenarios, compares
what they show, and holds the known differences in a committed baseline (`.parity-baseline`) that
may only shrink. It finds two kinds of drift: UI bugs on the Vue side, and gaps in the demo
adapter (`web/src/demo/adapter/`) that translates `data.js` into API shapes.

It is on demand, not CI: the prototype loads React, Babel, Lucide and its fonts from CDNs. After
the first run they come from a local cache (`web/parity/.cache/`), so later runs work offline.

## Running it

```bash
make demo-parity                          # default project: light, comfortable, 1440×900
make demo-parity SCENARIO=settings/*      # scenario ids or prefix/*, comma-separated
make demo-parity-full                     # all eight projects: {light,dark} × {comfortable,compact} × {1440×900,1024×768}
make demo-parity-report                   # the HTML report of the last run
make demo-parity-update                   # drop baseline entries a complete run no longer finds
make demo-parity-accept REASON="..."      # accept a complete run's new differences, with a reason
make demo-parity-servers                  # both sites on the harness ports, for playwright-cli
```

`MATRIX=full` works on every target. Playwright's own filters (`--grep`, `--project`, a file
argument, `--reporter`, `--last-failed`) are refused: the reporter judges a run against what the
selection says ran, so the selection has to be the harness's own.

A run takes about 20 seconds by default and about two minutes for the full matrix.

## What it compares

Each scenario (`web/parity/scenarios.ts`) runs its steps on both sides. Steps name `data.js` fixtures;
how each side reaches them lives in `web/parity/drivers.ts`. Before reading anything, both pages are
put in the same state: clock frozen at the fixture's anchor (`FIXTURE_NOW` in
`web/src/demo/time.ts`), UTC, en-US, reduced motion, the project's colour scheme and density. Then
the harness waits until no skeleton is left and the DOM has stopped changing.

| Layer | Reads | Produces |
| --- | --- | --- |
| Content | The accessibility tree of each region: sidebar, top bar, shell alerts (the banners between the top bar and the page), the page itself, open dialogs | `missing` (only in the prototype), `extra` (only in Vue), `changed` (same element, different name or text), `attrs` (different state such as `disabled` or `level`) |
| Style | A bounded set of elements (headings, buttons, links, tabs, radios, column headers, status badges), paired by region, role, name and occurrence | One finding per computed property that differs: font, colour, padding, gap, radius, border, size. Lengths within 1px are equal |
| Visual | Full-page screenshots of both sides and a heatmap | Report attachments only, never a finding |

Each top-level view compares all regions. Every other scenario compares the page, shell alerts and
dialogs. An overlay scenario compares only the overlay, because a modal hides the page from the
accessibility tree on one side and not on the other.

`web/parity/normalize.ts` lists what is deliberately treated as equal, each with its reason:

- a link and a button;
- a search field and a text field;
- a paragraph and its text;
- decorative icons;
- empty live regions;
- the prototype's ticking reconnect countdown.

Anything added there hides a class of difference for good, so it needs the same justification.

## Reading a run

The reporter prints a coverage table after every run:

```
demo parity · run 33fef1fc · matrix default · scenarios all · mode check
  expected  32 pairs (1 project × 32 scenarios)
  compared  32
  baseline  2286 checked · not checked this run: 17102 (project not selected), 0 (scenario filtered out), 0 (not compared)
```

A failed test is one of two different things:

- **A parity failure** lists differences missing from the baseline, or baseline entries that are no
  longer found. The pages rendered and were compared; they disagree with the baseline.
- **A harness error** (`harness: <side> <scenario> step <n>: ...`) means a step could not reach
  its target or a page never settled, so nothing was compared. Fix the driver or the scenario.
  Never accept your way past one; update and accept refuse to write while any exist.

The HTML report (`make demo-parity-report`) holds, per test:

- both screenshots and the heatmap;
- both raw accessibility snapshots of every region;
- `findings.json`.

## The baseline

`.parity-baseline` is tab-separated, one line per difference:
`projects  scenario  layer  path  kind  detail  reason`. In the projects column, `*` means all eight.
The harness writes the file; never edit it by hand.

- A normal run fails on a difference the baseline does not list, on a listed one that is gone, and
  on an entry naming a scenario or project that no longer exists.
- `update` only removes entries. `accept` also adds the run's new differences, with the given
  reason, and keeps the reason of entries already there.
- Both write only after a complete run: every expected pair compared, no harness error, nothing
  skipped or interrupted. Otherwise the file is left byte-identical. The write is atomic.
- Only the pairs a run compared are changed. A default-project or filtered run leaves every other
  entry as it is and reports it as "not checked".

The baseline was adopted with the full matrix, so `make demo-parity-full` passes from the start.
Run it after changing tokens, theme, density or layout, and before accepting anything style-related.

## Triage

For each new difference, decide where it belongs, in this order:

1. **The adapter** (`web/src/demo/adapter/`) translates a `data.js` field wrongly or not at all.
   For example, Vue shows `0m` uptime where the prototype shows `—`.
2. **The Vue console** renders it differently: a missing label, a different weight, a wrong token.
3. **The prototype** is wrong or out of date. It is the design reference, so changing it is a design
   decision.
4. **Intentional.** Accept it with a reason that says why.

`playwright-cli` (pinned in `web/package.json`) is the interactive half. Start
`make demo-parity-servers`, then open both sides in named sessions:

```bash
npm --prefix web exec --no -- playwright-cli -s=proto open http://127.0.0.1:5181/ui_kits/console/index.html
npm --prefix web exec --no -- playwright-cli -s=vue open http://127.0.0.1:5180/workloads
npm --prefix web exec --no -- playwright-cli -s=proto run-code "async page => { await page.keyboard.press('g'); await page.keyboard.press('w') }"
npm --prefix web exec --no -- playwright-cli -s=vue snapshot
```

The prototype has no URLs, so it is navigated with the g-chords. Send both keys in one `run-code`:
two separate CLI calls outlast the chord's timeout. Close everything with `playwright-cli close-all`.

## Extending it

- **A new scenario**: an entry in `scenarios.ts`, and a driver method when the step is new. Explore
  the target with `playwright-cli` on both sides first. When the two sides need different locators,
  that difference goes in the driver, never in the scenario.
- **A new step that cannot reach its target on one side** is a harness error, by design. Keep only
  targets both sides have; the content layer still reports what one side lacks.
- **The unit tests** (`web/parity/**/*.test.ts`, run by `make verify-web`) cover the parser, the
  comparisons, the selection and the baseline rules. They need no browser.
