# Demo parity harness

> **Disabled.** The harness does not drive the restored prototype yet
> ([Design export](../README.md#design-export)), so the make targets below are gone and the
> Playwright run refuses to start. This page describes the harness as it was, against the Claude
> Design export at `90085d42`; `npm --prefix web run test:parity` still passes.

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
make demo-parity-triage CMD="..."         # the triage helper over the ledger and the last run (§ Triage)
```

`MATRIX=full` works on every target. Playwright's own filters (`--grep`, `--project`, a file
argument, `--reporter`, `--last-failed`) are refused: the reporter judges a run against what the
selection says ran, so the selection has to be the harness's own.

A run takes about 20 seconds by default and about two minutes for the full matrix.

## What it compares

Each scenario (`web/parity/scenarios.ts`) runs its steps on both sides. Steps name `data.js`
fixtures; how each side reaches them lives in `web/parity/drivers.ts`. Before reading anything, both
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

Every run, in every mode and however it ended, also leaves `web/parity/.run/completion.json`: the
run's selection (matrix, scenario filter, mode, projects, scenarios), the pairs it really compared,
and the refusals that would stop it writing the baseline. `complete` is true exactly when there are
none. Parity failures leave a run complete, because comparing is what it was for; an interruption,
a timeout, a missing record, an unfinished test or a harness error does not. The triage helper
trusts a completion only when its `runId` matches `expected.json` beside it and every pair it
claims has that run's compared record.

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
3. **The prototype** is wrong or out of date. It is the design reference, so changing it is a design
   decision.
4. **Intentional.** Accept it with a reason that says why.

`playwright-cli` (pinned in `web/package.json`) is the interactive half. Start
`make demo-parity-servers`, then open both sides in named sessions. The servers listen on
`PARITY_PROTO_PORT` (5181) and `PARITY_DEMO_PORT` (5180), the make-common defaults; bitgauge uses
5183 and 5182, so both projects can run the harness at once. Any parity target takes other ones on
the command line (`make demo-parity PARITY_DEMO_PORT=5290 PARITY_PROTO_PORT=5291`); a port already in
use fails the run rather than comparing another project's server.

```bash
npm --prefix web exec --no -- playwright-cli -s=proto open http://127.0.0.1:5181/ui_kits/console/index.html
npm --prefix web exec --no -- playwright-cli -s=vue open http://127.0.0.1:5180/workloads
npm --prefix web exec --no -- playwright-cli -s=proto run-code "async page => { await page.keyboard.press('g'); await page.keyboard.press('w') }"
npm --prefix web exec --no -- playwright-cli -s=vue snapshot
```

The prototype has no URLs, so it is navigated with the g-chords. Send both keys in one `run-code`:
two separate CLI calls outlast the chord's timeout. Close everything with
`playwright-cli close-all`.

## Triage

Thousands of differences need different fixes, and the spec (`docs/features/`), the prototype and
Vue do not always agree on which side is right. Triage works through them as clusters, recorded in
the committed ledger `.parity-triage.json`, so a session resumes or restarts from committed state
alone. The working loop is the `parity-triage` skill.

### The ledger

One cluster per group of differences that one decision covers:

- `match`: a rule (scenarios, projects, layer, and regular expressions on path, kind and detail)
  that finds candidates;
- `type`: `conflict`, `adapter`, `fixture` or `harness`, and for a conflict an `aspect`;
- `evidence`: what the spec, the kit and Vue each say, with a ref;
- `decision`: a `verdict` (spec, kit, vue, new or keep), a `confirmation` for a non-conflict, or a
  `deferral`, with its rationale and date;
- `actions`, `status` (`open`, `decided`, `in-progress`, `accepted`, `deferred`, `done`);
- `owned` and `resolution`, which only the helper writes.

The helper validates the whole ledger on every command and reports what is wrong instead of
failing: the invariants per status, unique ids, rules that compile and select something.

### Ownership

A rule only discovers. What the user decided about is the cluster's `owned` snapshot: per
scenario, a 12-character hash of each difference (layer, path, kind, detail; never the reason)
with the projects it covers, `*` for all eight. Owned entries are found again by identity alone,
so narrowing or widening a rule never moves a decided entry. A rule's matches that no cluster owns
are new candidates on an open cluster and scope growth on a decided one. One entry is never owned
by two clusters; two rules may overlap only on entries one of them owns.

`status` fails (exit 1) on a regression (a `done` cluster whose owned entries are back, or with new
matches), on scope growth, and on problems: validation problems, rule overlaps on unowned entries,
hash collisions.

### One acceptance policy

Nothing enters the baseline without a decision. A difference the baseline does not list stays
pending, and keeps failing `make demo-parity`, until a cluster that owns it is `accepted` and the
helper admits it with `triage <id>: <rationale>` as its reason. To work through many differences,
or accept any during triage, use the helper rather than `make demo-parity-accept`: it admits only
what the user decided, per cluster, from a complete full-matrix run.

Every mutation needs a valid completion record from a complete, full-matrix run whose scenarios
cover the cluster's required scenarios: those it owns an entry in, and those its rule names. A
refused command lists every reason and writes nothing. A `done` cluster keeps the run it was
closed under in `resolution.run`, so it validates without `.run/`, which the next run wipes.

### Commands

```bash
make demo-parity-triage                        # status: coverage, problems, clusters, flags, next work
make demo-parity-triage CMD="drafts --limit 10" # suggested clusters for what nothing owns or matches
make demo-parity-triage CMD="show <id>"        # owned present, owned gone, unowned matches
cd web && node parity/triage/cli.ts try '<match JSON>'          # what a rule would match
make demo-parity-triage CMD="snapshot <id>"    # own the rule's matches (--extend adds new ones)
make demo-parity-triage CMD="admit <id>"       # an accepted cluster's owned entries into the baseline
make demo-parity-triage CMD="close <id>"       # a fixed cluster done (--note "...")
cd web && node parity/triage/cli.ts release <id> --match '<match JSON>' # give up what a rule matches
```

Make expands `$`, so a rule with an anchored regular expression goes to node directly, as `try`
and `release` do above. `--json` works on every command. `PARITY_TRIAGE_LEDGER` and
`PARITY_BASELINE_FILE` point the helper at scratch copies of the ledger and the baseline; a relative
path is taken from the repository root, and a named baseline must exist.

## When a feature changes

The harness gates what it already visits. A change to anything a scenario compares fails
`make demo-parity`:

- **Stale differences** are fixes: drop them with `make demo-parity-update`.
- **New differences** stay pending until a triage decision covers them (§ Triage). Which of the
  spec, the prototype and Vue is right is the user's call, so a feature that moves Vue away from
  the prototype is a decision to update the prototype and the spec, to rework the change, or to keep
  the difference.
- **A renamed heading, card or label** gives every difference under it a new identity, because the
  path is part of it. The old ones go stale, the same differences come back pending, and a decided
  cluster reports scope growth; `snapshot --extend` once the user confirms it is the same decision.

What no scenario visits is invisible to it. `web/parity/coverage.test.ts`, run with the other
parity unit tests by `npm --prefix web run test:parity` (and so by `make demo-parity`), closes the
part of that gap that can be enumerated. It fails when:

- a Vue route or a prototype view has no row in its page table, or a row names one that is gone;
- the two consoles list different Settings sections or Resources tabs, or a section or tab has no
  scenario;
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
4. **Triage what is new** with the `parity-triage` skill. Never accept it in bulk.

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
