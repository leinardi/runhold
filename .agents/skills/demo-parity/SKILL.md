---
name: demo-parity
description: >
  Compare runhold's design prototype (docs/design_system/prototype/) with the Vue demo
  (VITE_DEMO=1) and work through the differences: run make demo-parity, read the coverage table and the
  findings, reproduce one on both sides with playwright-cli, decide whether it belongs to the demo
  adapter, the Vue console or the prototype, then fix it or accept it with a reason. Use when the
  user asks to find or fix differences between the prototype and the demo, when editing
  web/src/demo/** or web/parity/**, after a design sync, or when a demo-parity
  run or web/parity/coverage.test.ts fails. On demand: an ordinary console change does not need a
  parity run.
---

# Demo parity: prototype vs Vue demo

The full reference is [`docs/engineering/demo-parity.md`](../../../docs/engineering/demo-parity.md).
This skill is the working loop.

## 1. Run

```bash
make demo-parity                         # default project; about 20 s
make demo-parity SCENARIO=workload/*     # ids or prefix/*, comma-separated
make demo-parity-full                    # all eight projects; after token, theme, density or layout changes
```

Never pass Playwright's own filters (`--grep`, `--project`, a file): the harness refuses them,
because the baseline is judged against what its own selection says ran.

## 2. Read the result

- **`harness: <side> <scenario> step <n>`**: a step could not reach its target, so nothing was
  compared. Fix `web/parity/drivers.ts` (side-specific locators) or the scenario. This is never
  something to accept.
- **"difference(s) not in .parity-baseline"**: a new difference. Classify it (§3).
- **"baseline entries no longer found"**: fixed, or changed. If it was fixed on purpose, run
  `make demo-parity-update` with the same `SCENARIO`/`MATRIX`. If a fix changed one difference into
  another, classify the new one.
- **The coverage table** says what was really compared. "Not checked" entries were outside this
  run's selection, and nothing is claimed about them.

`make demo-parity-report` shows each test's screenshots, its heatmap, both raw accessibility
snapshots and `findings.json`.

## 3. Classify one difference

1. Start both sides: `make demo-parity-servers` (run it in the background). The prototype is on
   port 5181, the Vue demo on 5180 (`PARITY_PROTO_PORT` and `PARITY_DEMO_PORT` move them).
2. Reproduce with playwright-cli, one named session per side:

   ```bash
   npm --prefix web exec --no -- playwright-cli -s=proto open http://127.0.0.1:5181/Main.dc.html
   npm --prefix web exec --no -- playwright-cli -s=vue open http://127.0.0.1:5180/
   # The prototype has no URLs: open a view through its Main board's startView prop.
   npm --prefix web exec --no -- playwright-cli -s=proto run-code "async page => { await page.evaluate(() => window.__dcSetProps('Main', { startView: 'Workloads' })) }"
   npm --prefix web exec --no -- playwright-cli -s=vue goto http://127.0.0.1:5180/workloads
   npm --prefix web exec --no -- playwright-cli -s=proto find "jellyfin"
   npm --prefix web exec --no -- playwright-cli -s=vue screenshot
   npm --prefix web exec --no -- playwright-cli close-all
   ```

3. Classify it, in this order:
   - **Adapter** (`web/src/demo/adapter/`): a `data.js` field translated wrongly or dropped.
   - **Vue**: the console renders the same data differently. Follow `design-system-guard` and,
     for pages, `vue-page-patterns`.
   - **Prototype**: wrong or stale. `docs/design_system/` is never edited: write a note in
     `docs/engineering/design-system-upstream.md` for the `design-sync` skill, and accept the
     difference with a reason that names it.
   - **Intentional**: accept it.
4. Fix it, rerun the scenario, then `make demo-parity-update` for the entries the fix removed.

## 4. Accepting

Review many differences with the user grouped by cause; which side is right is their call. Pending
findings stay failing until they are accepted.

```bash
make demo-parity-accept MATRIX=full REASON="why these differences are right"
```

- Accept reruns the matrix: compare every entry it adds with what was reviewed before committing
  `.parity-baseline`. If it adds anything unreviewed, revert the file and show it to the user.

- Only accept with a reason that would convince a reviewer. "Pre-existing" is not a reason for a new
  difference.
- Accepting a style difference needs a full-matrix run (`MATRIX=full`), so all eight projects agree.
- Update and accept write only after a complete run (no harness error, nothing missing or
  interrupted). A refused write leaves `.parity-baseline` unchanged; fix the cause and rerun.
- Never edit `.parity-baseline` by hand.

## 5. Extending

- **New scenario**: explore the target on both sides with playwright-cli first. Then add an entry in
  `web/parity/scenarios.ts`, and a driver method if the step is new. When the two sides need
  different locators, that goes in the driver, never in the scenario. Locators are role and name
  only.
- **New normalization rule** (`web/parity/normalize.ts`): hides a class of difference for good, so
  say why a person could not see it.
- **New page**: `web/parity/coverage.test.ts` fails until it has a scenario and a row in the test's
  page table. A Vue route the prototype has no page for goes in `VUE_ONLY_ROUTES`, with the reason.
- After editing `web/parity/**`, run `make verify-web` (lint, typecheck), then `make demo-parity`,
  which runs the parity unit tests (`npm --prefix web run test:parity`) before Playwright. If the
  change could alter findings, run `make demo-parity-full` too.

## 6. When a feature changes

The harness sees only what a scenario visits. When the user asks to bring a new or changed feature
into parity:

1. Put the data it shows in `data.js`, and map every new API field in `web/src/demo/adapter/`. An
   empty state on both sides compares as equal.
2. Add a scenario for every new screen, tab, dialog or state (§5). The coverage test catches pages,
   Settings sections and Resources tabs, never dialogs or states.
3. Run `make demo-parity`, and `make demo-parity-full` after a token, theme, density or layout
   change.
4. Classify what is new (§3). A renamed label brings its differences back under new identities: drop
   the stale entries with `make demo-parity-update` and accept the new ones with the same reason.
