---
name: qa-round
description: >
  Run a hand-driven exploratory QA round of the Runhold console against the lab, with playwright-cli,
  curl and the docker CLI as the source of truth: set the stack up, cover every area at every
  viewport, re-check the previous round's fixes, verify and deduplicate the findings, write them to
  a new file under docs/engineering/qa/, ask the open product questions as decisions, and suggest
  how to split the findings into fix plans of 30-40 each. Use when the user asks for "a QA round",
  "another round of QA", "exploratory QA", "QA with playwright", or runs /qa-round.
---

# QA round: exploratory testing of the console

A QA round finds what the automated suites cannot see: a state the console reads wrongly, an
action that skips its gate, a flow that breaks at a viewport, copy that misleads. It never fixes
anything. Its product is a QA file under [`docs/engineering/qa/`](../../../docs/engineering/qa/),
the decisions it needs, and a suggested split into fix plans.

This skill holds the method. Findings live in the QA files, never here: they go stale, the files
already track them, and a checklist copied from one round would re-report what the next round
fixed.

## 1. Before the round

1. Read the newest file in `docs/engineering/qa/` in full, and skim the older ones' **Decisions**,
   **By design, no action** and **To investigate** sections. A decided or by-design item is not
   re-reported; an item under investigation gets a verdict this round.
2. List every finding a commit fixed since the last round (`git log --grep 'QA-'`). Each is
   re-checked in its area and reported as holds, partly or regressed.
3. Note the commit under test (`git log -1`) and that the worktree is clean. Rebuild
   `./dist` (`make build`) if the auth harness will need it.

## 2. The stack

```bash
make lab-reset          # every fixture settled; only lab objects are touched
make lab-run            # run in the background: controller + agent on :8080, auth none, debug log
make lab-bump           # the stale-digest fixtures get a newer digest
```

Timing traps, learned the hard way:

- The registry digest cache holds a resolved digest for **5 minutes**. An image scan run sooner
  than 5 minutes after the agent's start-up scan still reads the old digest, so trigger
  `POST /api/jobs/image-scan/run` (header `X-Requested-With: XMLHttpRequest`) after that window.
- Disk telemetry samples every `disk_interval` (10 minutes). The first sample can time out on a
  busy engine, so a node's **Disk reclaimable** may read "—" for up to 10 minutes after start-up.
- Configs and secrets created outside Runhold appear only at the collector's resync (up to
  5 minutes).
- Swarm cluster authority needs a few snapshots, so removal verdicts on cluster-scoped networks read
  Unknown for the first minutes.

The auth modes need their own controllers: [references/auth-harness.md](references/auth-harness.md).

## 3. Coverage

Every area in [references/areas.md](references/areas.md), each with its standing checks. Every
surface is looked at in this matrix, and layout is swept at all of it:

- **Viewports:** 1440×900, 768×1024, 390×844 (add 1280, 1024 and 820 wide for the chrome).
- **Themes and densities:** light and dark, comfortable and compact.
- **Accessibility:** Tab order, visible focus, Esc, focus moving into and back out of dialogs and
  drawers, `aria-expanded` on toggles, accessible names, 44 px touch targets on phones.

Compare everything against three sources, never against what the console shows elsewhere:

- the spec in `docs/features/` (cite the file and line in each finding), which wins on behavior
  and copy,
- the prototype's boards in `docs/design_system/prototype/`, which win on look (read a board's
  markup and the design system's component contracts it uses),
- the real state: the API (`curl`, contract in `api/openapi.yaml`) and the `docker` CLI.

playwright-cli has traps that produce false findings:
[references/playwright-cli.md](references/playwright-cli.md).

## 4. Fanning out (optional)

One agent per area works well; five areas took about two hours. Isolate them or they corrupt each
other's results:

- a distinct playwright-cli session name **and** a scratch directory of its own (`/tmp/qa/<area>/`)
  for every script, snapshot and download; agents never share or edit each other's scripts;
- private headless Chromium through `web/node_modules/playwright` for any stateful flow, since the
  `.playwright-cli/` snapshot directory is shared by every session;
- an explicit list of what each agent may mutate (below), so two agents never act on the same
  fixture;
- the auth agent alone starts and stops processes.

Each agent writes its report to its scratch directory in the format of
[references/finding-format.md](references/finding-format.md) and returns it.

## 5. Safety

- Prunes run as dry runs only. Never a real prune, never `make lab-down`.
- Remove only scratch objects the round created itself (`docker network create qa-net`, a
  `docker run -d --name qa-scratch alpine sleep 1d`), and remove every one before the end.
- Restart, refresh and terminal sessions are allowed on `rhlab*` fixtures; nothing outside the lab.
- Record every side effect on the lab in the QA file's header, including the ones a bug caused (an
  action that skipped its confirmation is both a finding and a side effect).
- Never record a secret value, a registry credential or terminal contents beyond what a bug needs.
- At the end, stop every process the round started, including `make lab-run` and the harness
  controllers.

## 6. Verify and consolidate

1. Re-check every high, and a sample of the mediums, against the code before writing it down:
   find the line that causes it. A finding the code contradicts is dropped or rewritten.
2. Merge duplicates across areas into one finding with every symptom (one cause, one ID).
3. Hold the severity definitions in the format reference, not each agent's own.
4. A finding that depends on a product choice the spec does not settle becomes an **open question**
   (Q-n), and the finding says it is blocked on it.

## 7. Write the QA file

`docs/engineering/qa/<date>-<name>.md`, laid out as
[references/finding-format.md](references/finding-format.md) says. IDs continue from the previous
round so one finding keeps one name across files; decisions continue the D-n sequence.

Then:

```bash
git add docs/engineering/qa/<file>.md
pre-commit run lychee --all-files
pre-commit run markdownlint-cli2 --files docs/engineering/qa/<file>.md
```

Commit only after the user approves: `docs(qa): record the <name> QA round`.

## 8. Decisions

Ask every open question with `AskUserQuestion`: the options, what each costs, and a recommendation
first. Record the answers as decisions D-n in the QA file, with the context and the decision, and
mark each blocked finding "Decided by D-n". Commit as `docs(qa): record the decisions …`.

## 9. Suggest the plan split

Suggest how to divide the open findings into fix plans, and record the agreed split in the QA file
under **Suggested plan split**. No planning yet: only which findings go together.

- **At most 30-40 findings per plan.** Toward 30 when the plan is mostly Rust, API, agent or
  security work, or has several highs; toward 40 when it is mostly copy, layout and small web fixes.
  More findings than that make another plan.
- Split by the kind of work and the skills it needs: server, agent, API and security work
  (`rust-style-guide`, `api-contract`, `trust-boundary`, integration tests) apart from console
  presentation (`vue-page-patterns`, `design-system-guard`).
- Keep one model in one plan: findings that share a cause or a reading (a status model, a consumer
  count) land together, so the console never disagrees with itself between plans.
- Order the plans: highs and the work other findings depend on go first, and say which findings
  wait for which.
- Name the borderline findings and which way each could go.
- Check the split covers every open finding exactly once.

Then end: the fixes are planned separately, one plan at a time.
