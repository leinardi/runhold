# Finding format and the QA file

## Severity

- **High:** wrong or unsafe — an action that skips its gate, a security hole, a state that is the
  opposite of the truth, or a task the operator cannot complete.
- **Medium:** misleading, or a broken flow with a workaround — a wrong count, a stale table, a
  missing not-found state, an overflow that hides content, an accessibility failure on a main path.
- **Low:** cosmetic, copy, or an accessibility nit off the main path.

## Evidence

- **Verified:** re-checked against the API, `docker` or the code after it was seen.
- **Observed:** seen, with the cause located but not re-checked. Say why it could not be.

## One finding

```markdown
### QA-NN: <the defect, as one sentence a reader can act on>

- **Observed:** what happens, with the fixture, route, viewport and theme that reproduce it.
- **Expected:** what the spec says, cited as a link with its line or section.
- **Cause:** the file and line that causes it, when found.
- **Evidence:** verified (how) / observed (why not re-checked).
- **Status:** Open.
```

High and medium findings get a section each. Low findings go in one table with the columns
**ID | Finding | Location | Status**, a finding in one sentence or a short list of nits.

## The QA file

`docs/engineering/qa/<date>-<name>.md`. Prose wraps at 100 columns; tables may run longer.

1. **Title and status:** `# Exploratory QA — <name>, <date>`, then **Open.** and a short paragraph
   saying what the round was for and which round it follows.
2. **The setup:** commit under test, stack, auth controllers, tooling and viewports, areas, and
   every side effect on the lab.
3. **How to use this file:** a fix commit names the ID in its body (`Fixes QA-NN.`) and the Status
   line records the short hash; a deferral gives its reason; what *verified* and *observed* mean.
4. **Decisions:** D-n entries, each with the context and the decision. While a question is open it
   is a Q-n under **Open questions**, and the findings it blocks say "Blocked on Q-n".
5. **High**, **Medium** (sections), **Low** (table).
6. **To investigate:** seen once, or possibly by design; the next round gives each a verdict.
7. **By design, no action:** link the earlier round's entry rather than repeating it.
8. **Previous round's fixes re-checked:** a table of the ones that are not fully holding and the
   new ID that tracks what is left.
9. **Suggested plan split:** added once the user agrees it (SKILL.md §9).

When every finding is fixed, the last fix plan writes the hashes into the Status lines, folds the
verdicts into To investigate, and flips **Open.** to **Closed.**
