---
name: parity-triage
description: >
  Work through runhold's demo-parity differences as clusters recorded in .parity-triage.json,
  resumable from committed state alone: sync with a full-matrix run, group what nothing owns yet,
  gather spec, kit and Vue evidence, ask the user to decide every conflict, then fix one cluster per
  commit and close it from a complete full run. The user picks the winner whenever the spec, the
  prototype and Vue disagree; the agent never does. Use when the user asks to "triage the parity
  differences", "resume parity triage", "fix the next parity cluster", or runs
  /parity-triage [status|triage|fix|restart].
---

# Parity triage: clusters, decisions, fixes

The reference is [`docs/engineering/demo-parity.md`](../../../docs/engineering/demo-parity.md)
§ Triage; running and reading the harness itself is the `demo-parity` skill. The ledger
(`.parity-triage.json`) and `.parity-baseline` are the only state: everything here resumes or
restarts from them.

Modes: `status` (Sync only, then report), `triage` (Sync, Cluster, Evidence, Decide), `fix` (Sync,
then Fix the next cluster), `restart` (Restart, then `triage`). No mode given means `triage`.

The helper is `make demo-parity-triage CMD="..."` (status when `CMD` is unset). Make expands `$`, so
a rule with an anchor such as `^font-weight$` goes straight to node instead:

```bash
make demo-parity-triage CMD="drafts --limit 10"
cd web && node parity/triage/cli.ts try '{"scenarios":["workloads"],"kind":"^font-weight$"}'
```

Commands: `status`, `drafts [--limit N]`, `show <id>`, `try '<match JSON>'`,
`snapshot <id> [--extend]`, `admit <id>`, `close <id> [--note "..."]`,
`release <id> --match '<match JSON>'`; `--json` on any of them. Exit 1 means a flag or a refused
mutation, 2 a usage error.

## Sync

Every mode starts here.

1. `make demo-parity-update MATRIX=full`. A harness error stops the session: fix it as the
   `demo-parity` skill says, never triage past it. Parity failures are expected; they are the
   pending findings.
2. `make demo-parity-triage`. The coverage line must read `matrix full · scenarios all · complete`.
3. Work the flags in this order:
   - **problems** (validation problems, rule overlaps, hash collisions): fix the ledger first.
   - **regressions** (a `done` cluster with owned entries back, or new rule matches): reopen it by
     setting its status back to `in-progress` with a new action, or create a new cluster for what
     came back.
   - **scope growth** (unowned matches on a decided, accepted or deferred cluster): ask the user
     whether the new entries share the decision. Yes: `snapshot <id> --extend`. No: narrow the
     rule, or split it out with `release <id> --match '...'` and a new cluster.

## Cluster

1. `drafts` suggests groups of unclustered entries, largest first, each with a matching rule.
2. `try '<match JSON>'` the rule, narrowed until it holds one decision's worth: it shows the counts,
   samples, and what other clusters already own of it.
3. Add the cluster to `.parity-triage.json` as `open`: `id`, `title`, `match`, `type`
   (`conflict`, `adapter`, `fixture` or `harness`), `aspect` (conflicts only: `style`, `content`,
   `behavior`, `feature` or `a11y`), and `decision`, `owned`, `resolution` null or empty. Then
   `status`.
4. Non-conflict types (an adapter or fixture gap, harness noise) are confirmed, not decided. Ask in
   batches of up to 4 `AskUserQuestion` questions. For each one confirmed, record a
   `confirmation` decision with its actions, set `decided`, and run `snapshot <id>`.

## Evidence

Before a conflict is asked about, record in `evidence` what each source says, with a ref and an
excerpt:

- the run: `make demo-parity-report` (screenshots, heatmap, snapshots, `findings.json`), and
  `playwright-cli` on both sides (`make demo-parity-servers`, see the `demo-parity` skill);
- **spec**: `docs/features/` (`says: "silent"` when it says nothing);
- **kit**: `docs/design_system/ui_kits/console/`;
- **vue**: `web/src/`;
- for a `feature` conflict, the code (`web/src/`, `internal/`, `api/openapi.yaml`), which says
  whether Vue has the feature at all, and the Open Items in `docs/features/README.md`.

## Decide

- One `AskUserQuestion` question per conflict, up to 4 per round. The preview holds the three
  excerpts (spec, kit, Vue) and the size (differences and entries).
- Options: **Spec wins**, **Kit wins**, **Vue wins**, **Keep the difference**. "Other" covers a new
  decision (winner `new` with its `text`) or a deferral.
- You may recommend an option, with a reason. **Never record a choice the user did not make.**
- Afterwards, for each answer:
  - record the `decision` (`verdict` with its winner, or `deferral`) with the user's rationale
      and today's date;
  - derive the actions: every source that disagrees with the winner gets one. A `kit` action
      also gets an `upstream` action for `docs/engineering/design-system-upstream.md`. A silent
      spec gets an action only for a `behavior` or `feature` conflict;
  - set the status: `decided` for spec, kit, vue or new; `accepted` for keep; `deferred` for a
      deferral;
  - run `snapshot <id>`, and `admit <id>` for an accepted cluster;
  - run `status`.
- Commit the ledger and the baseline together as `test(parity): triage <n> clusters`.

## Fix

One cluster per commit.

1. Order: `harness` first, then `adapter` and `fixture`, then conflicts by owned size, largest
   first. `status` lists the decided clusters under next.
2. Fix it with the matching skills (`design-system-guard` and `vue-page-patterns` for Vue,
   `demo-parity` for the harness and the adapter), and mark each action `done`.
3. Run the checks the Validation section of `AGENTS.md` names for what changed, then
   `make demo-parity-update MATRIX=full SCENARIO=<required scenarios>`: every scenario the cluster
   owns an entry in, plus every scenario its rule names.
4. `close <id>`; it refuses until no owned entry is present and nothing new matches.

   A fix can change text that undecided baselined differences carry (a fixture clock, a label), so
   they come back as new under a new identity. Carry them over only when the cluster has an action
   that says so, and only when every new difference in a full run pairs with a gone one of the same
   scenario, layer, path and kind, its detail differing only in that text. Then run
   `make demo-parity-accept MATRIX=full REASON="..."` in place of the update in step 3, with a
   reason naming the cluster. Anything else new stops the fix.
5. Commit the code, `.parity-baseline` and `.parity-triage.json` together:
   - `fix(web)` for Vue;
   - `test(demo)` for the adapter;
   - `docs(design-system)` for the kit or the spec;
   - `test(parity)` for the harness or the ledger.

   A fix that spans types gets one commit per type, and `close` happens in the last one.

## Restart

Delete the `open` clusters that have no decision, keep every other cluster, then cluster again from
`drafts`.

## Never

- Hand-edit `owned`, `resolution` or `.parity-baseline`: only the helper writes them.
- Accept in bulk, or accept anything the user did not decide. The one exception is the
  re-identification carry-over in § Fix, which adds no difference.
- Close or admit from anything but a complete full-matrix run. The helper refuses, and the answer is
  to run one, never to work around it.
