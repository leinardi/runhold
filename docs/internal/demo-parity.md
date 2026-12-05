# Demo parity harness

The design prototype (the boards of `docs/design_system/prototype/`, the pinned design snapshot) and
the Vue console in demo mode render the same fixture, `web/src/demo/data.js`. The harness drives
both through the same scenarios, compares what they show, and holds the known differences in a
committed baseline (`.parity-baseline`) that may only shrink. It finds two kinds of drift: UI bugs
on the Vue side, and gaps in the demo adapter (`web/src/demo/adapter/`) that translates `data.js`
into API shapes; and it shows where the prototype has fallen behind the console.

It is on demand, not CI, and runs offline. `web/parity/prototypeServer.ts` serves the boards on the
canvas runtime `design-sync` caches in `web/parity/.cache/canvas/` (gitignored), and refuses to
start when that file is missing or is not the one `docs/design_system/SOURCE.json` pins; run the
`design-sync` skill's download once to fill it. Both pages may load only from the two local
servers: any other request is refused, so nothing outside the repository can change a result.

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

Each scenario (`web/parity/scenarios.ts`) runs its steps on both sides. Steps name `data.js`
fixtures; how each side reaches them lives in `web/parity/drivers.ts`. The prototype's demo states
are the props of its Main board (`Main.dc.html` `data-props`: `controller`, `terminalShell`,
`startView`). The driver sends only `controller` today, through the canvas runtime's
`__dcSetProps` as the design editor does, and reaches views with the g-chords; the Vue demo's
states are its Demo state menu. Before reading anything, both
pages are put in the same state: clock frozen at the fixture's anchor (`FIXTURE_NOW` in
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
`web/parity/compare/style.ts` skips a property only where it cannot render: a border colour with no
border, a gap outside flex and grid, and the padding, gap and weight of an icon-only button centred
in a box of the same size on both sides, where the icon sits in the same place whatever they are.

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
`projects  scenario  layer  path  kind  detail  reason`. In the projects column, `*` means all
eight. The harness writes the file; never edit it by hand.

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

## Classifying a difference

For each new difference, decide where it belongs, in this order:

1. **The adapter** (`web/src/demo/adapter/`) translates a `data.js` field wrongly or not at all.
   For example, Vue shows `0m` uptime where the prototype shows `—`.
2. **The Vue console** renders it differently: a missing label, a different weight, a wrong token.
3. **The prototype** is wrong or out of date. It is never edited here: the fix is a note in
   [notes/design-system-upstream.md](notes/design-system-upstream.md), published to the design
   artifacts and synced (`design-sync`); until then the difference is accepted with a reason that
   names the note.
4. **Intentional.** Accept it with a reason that says why.

Review new differences with the user grouped by cause, not one by one: which of the spec, the
prototype and Vue is right is the user's call. Then fix what is wrong in Vue, and accept the rest
with `make demo-parity-accept MATRIX=full REASON="..."`. It reruns the matrix, so compare what it
adds with what was reviewed before committing the baseline.

`playwright-cli` (pinned in `web/package.json`) is the interactive half. Start
`make demo-parity-servers`, then open both sides in named sessions. The servers listen on
`PARITY_PROTO_PORT` (5181) and `PARITY_DEMO_PORT` (5180), the make-common defaults; bitgauge uses
5183 and 5182, so both projects can run the harness at once. Any parity target takes other ones on
the command line (`make demo-parity PARITY_DEMO_PORT=5290 PARITY_PROTO_PORT=5291`); a port already in
use fails the run rather than comparing another project's server.

```bash
npm --prefix web exec --no -- playwright-cli -s=proto open http://127.0.0.1:5181/Main.dc.html
npm --prefix web exec --no -- playwright-cli -s=vue open http://127.0.0.1:5180/workloads
npm --prefix web exec --no -- playwright-cli -s=proto run-code "async page => { await page.evaluate(() => window.__dcSetProps('Main', { startView: 'Workloads' })) }"
npm --prefix web exec --no -- playwright-cli -s=vue snapshot
```

The prototype has no URLs. Open a view through its `startView` prop, as above, or with the g-chords;
on the canvas it listens for its shortcuts on the console's `.app` element, not the window, so a
key pressed with the focus outside it does nothing (the driver dispatches its keys there). Close
everything with `playwright-cli close-all`.

## When a feature changes

The harness gates what it already visits. A change to anything a scenario compares fails
`make demo-parity`:

- **Stale differences** are fixes: drop them with `make demo-parity-update`.
- **New differences** fail until they are reviewed (§ Classifying a difference). A feature that
  moves Vue away from the prototype is a decision to update the prototype and the spec, to rework
  the change, or to keep the difference.
- **A renamed heading, card or label** gives every difference under it a new identity, because the
  path is part of it: the old entries go stale and the same differences come back new. Drop the
  stale ones with `make demo-parity-update` and accept the new ones with the same reason.

What no scenario visits is invisible to it. `web/parity/coverage.test.ts`, run with the other
parity unit tests by `npm --prefix web run test:parity` (and so by `make demo-parity`), closes the
part of that gap that can be enumerated. It fails when:

- a Vue route or a prototype view has no row in its page table, or a row names one that is gone;
- the two consoles list different Settings sections or Resources tabs (the prototype's are read
  from `Settings.dc.html` and `Resources.dc.html`), or a section or tab has no scenario;
- a prop value the driver sends is not an option of `Main.dc.html`'s props;
- a scenario names a `data.js` fixture that no longer exists.

A Vue route the prototype has no page for goes in its `VUE_ONLY_ROUTES`, with the reason. Dialogs,
menus, empty and error states cannot be enumerated, so to bring a new or changed feature into
parity:

1. **Fixtures first.** Put the data the feature shows in `data.js`, and map every new API field in
   the adapter. Otherwise the demo shows an empty state, and an empty state on both sides compares
   as equal.
2. **A scenario for every new screen, tab, dialog or state**, with a driver method when the step is
   new (§ Extending it).
3. **Run `make demo-parity`**, and `make demo-parity-full` after a token, theme, density or layout
   change.
4. **Review what is new** with the user, by cause (§ Classifying a difference).

## Extending it

- **A new scenario**: an entry in `scenarios.ts`, and a driver method when the step is new. Explore
  the target with `playwright-cli` on both sides first. When the two sides need different locators,
  that difference goes in the driver, never in the scenario.
- **A new step that cannot reach its target on one side** is a harness error, by design. Keep only
  targets both sides have; the content layer still reports what one side lacks.
- **The unit tests** (`web/parity/**/*.test.ts`, run by `npm --prefix web run test:parity`, which
  `npm run parity` runs before Playwright) cover the parser, the comparisons, the selection, the
  baseline rules and the scenario coverage. They need no browser, and they are not part of
  `make verify-web` or the commit hooks: parity runs on demand.
- **A new page** fails the coverage test until it has a scenario and a row in that test's page
  table.

## Limits

- The prototype offers only the demo states its Main board has props for; a state it cannot reach
  (a stopped stream, an empty inventory) has no scenario.
- The style layer pairs elements by role and name, so a control one side draws as a link and the
  other as a button is paired, and a table that sizes its columns differently reports every width.
- A finding names the page as it was read: a difference both sides share is invisible, and the
  harness says nothing about what the spec wants where both disagree with it.
