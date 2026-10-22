---
name: go-style-guide
description: >
  Go coding rules for runhold. Covers the golangci-lint v2 (`default: all`) rules whose fix is
  not obvious from the message: inline errors, sentinel errors wrapped with %w, nolint
  directives, complexity limits, mnd, hugeParam, varnamelen and new(expr). Also covers review
  rules: reuse shared helpers (apierr, opctx, resourceremove, testsync, dbtest), comments carry
  rationale, audit policy per mutation class, and time.Sleep in tests. Use when writing, editing,
  or reviewing any .go file in runhold, before generating code rather than after lint fails.
---

# Go Style Guide — runhold

`.golangci.yaml` is the source of truth for the linters (golangci-lint v2, `default: all`, the
`integration` and `image` build tags included); this skill does not restate what a lint message
already says. §1–§15 are the rules whose fix is worth knowing before writing the code, §16–§19 are
review rules no linter checks.

golangci-lint is not on `PATH` in every environment; `make go-lint` runs the whole-module hook at
its pin. Never commit with `--no-verify`.

---

## 1–15. Lint rules that bite

**Errors (§2).**

- `noinlineerr`: no `if err := f(); err != nil`. Assign on one line, test on the next; the second
  and later assignments in a scope use `=`, not `:=`.
- `errorlint`: wrap with `%w`; compare with `errors.Is`, or `errors.AsType[T]` rather than
  `errors.As` with a target variable. Docker API errors are classified with
  `cerrdefs.IsNotFound` (`github.com/containerd/errdefs`).
- `err113`: no `errors.New` in a function body and no `fmt.Errorf` without `%w`, a static message
  included. Declare a package-level sentinel (`var ErrInvalidComposeProject = errors.New(…)`,
  exported when callers need `errors.Is`) and wrap it with the runtime detail:
  `fmt.Errorf("%w: compose_projects.%s: …", ErrInvalidComposeProject, key)`. An error carrying
  structured data is a private struct whose constructor returns `error`.
- Aggregate with `errors.Join`. Ignore an unactionable error explicitly: `_, _ = …`.

**`nolint` (§3).** `nolintlint` requires a named linter, a reason, and no unused directive. The
reason says why the fix does not apply here, not which rule fired. Name every linter that fires,
comma-separated without spaces:

```go
//nolint:cyclop,gocyclo,funlen // exhaustive action-type switch: size scales with the action list, not with logic
```

**Complexity (§4).** `gocyclo` and `cyclop` 15 (they fire together), `gocognit` 35, `funlen` 50
statements. Test files are exempt. Extract a helper before suppressing.

**Magic numbers (§5).** Only 0–3 are free in non-test code; any other literal in an argument,
case, condition or return is a named constant.

**Large values (§7).** `hugeParam` (over ~80 bytes by value): pass a pointer, or suppress when an
interface fixes the signature (`slog.Handler`). `rangeValCopy`: iterate by index,
`service := &services[index]`.

**Shadowing (§12).** No `:=` that shadows an outer variable; name errors after their source
(`listErr`, `processErr`).

**Names (§13).** `varnamelen` flags a name under 3 characters used more than 5 lines from its
declaration. Receivers are exempt; parameters are not, so give them descriptive names from the
start (`modeStr`, not `s`).

**Pointers (§14).** `modernize` flags a pointer-boxing helper and every call to it. `new` takes an
expression: `Replicas: new(uint64(3))`.

**Comments.** No `FIXME` (`godox`). Exported symbols have a doc comment starting with their name.
Do not add doc comments to code you did not otherwise change.

---

## 16. Reuse before writing

Every helper below exists because the hand-written version of it was written more than once and
the copies disagreed. Before adding a preflight, a context, a decoder, a wait or a fixture, check
whether one of these already answers the question — and if it nearly does, extend it rather than
forking it.

| Need | Use | Not |
| --- | --- | --- |
| Any error response from an HTTP handler | `internal/api/apierr` — `WriteNotFound`, `WriteUnauthenticated`, `WriteForbidden`, `WriteInternal`, `WriteError` with a stable snake_case code | a hand-built JSON error body |
| Answering a dispatched action | `internal/api/apierr` — `WriteActionAccepted` for the 202, `WriteActionFailure` for an action the agent refused, `WriteDispatchError` for the lifecycle outcomes | a per-package accepted body, `"accepted"` constant or failure mapper |
| A mutation that must outlive the request | `opctx.Detach(req.Context(), 0)` — `0` is `opctx.DefaultBudget`, which is what every handler uses | `req.Context()`, which a browser disconnect cancels mid-mutation |
| An operation that owns a longer-than-default action | `opctx.Detach(ctx, dispatcher.OperationBudgetFor(timeout))` — the action budget plus settle headroom; `dispatcher.Begin`, and the Compose refresh handler that owns the operation around it | inventing a duration at the call site |
| A read that must outlive the request but is not a mutation | `context.WithTimeout(context.WithoutCancel(req.Context()), budget)`, built where the work starts | `opctx.Detach`, which claims an operation that was never dispatched — or an unbounded `WithoutCancel` nobody ends |
| Network / volume / config / secret removal | `internal/api/resourceremove` — `GateSafety`, `Dispatch`, `WriteRouteError` | a fourth hand-copied destructive preflight |
| Container / service removal once the handler's own gates have passed | `internal/api/removedispatch` — `Run` with `BeforeDispatch` and `Forget` | a hand-copied detach, dispatch, forget-the-row, answer-202 tail |
| Is this resource removable at all | `internal/removal` (support policy, allowlist) with `internal/consumers` (is anything using it) | one boolean that tries to mean both |
| Reading a stored Docker label blob | `internal/labels` — `DecodeJSON`, `DecodeJSONStrict` | an inline `json.Unmarshal` with its own idea of what a malformed blob means |
| Taking the controller-wide label-policy defaults as a dependency | `internal/labels` — `DefaultsSource`, embedded when the consumer needs more than that one method | a per-package `ImageDefaults`/`DefaultsSource` with the identical single method |
| Is this resource prune-protected, given its stored blob | `internal/labels` — `IsProtectedJSON`, `IsProtectedNullJSON` | decoding the blob at the call site and asking `IsProtected` yourself |
| The prior state of a config or a secret for an audit event | `internal/api/resourceremove` — `IdentityPrevState` | a per-package marshaller that could grow a field carrying the value |
| Waiting in a test for another goroutine | `testsync.WaitFor` | `time.Sleep` with a guessed duration |
| A migrated database in a unit test | `dbtest.Open(t)` / `dbtest.Queries(t)` | `db.Open` + `db.Migrate` per test (keep those only for tests *of* migrations) |
| An `internal/api` handler test | `internal/api/apitest` — request/response helpers, hub stand-ins, inventory seed builders | a private harness that drifts from the others |

Writing an error response, a 500, or a dispatch or route error mapper? Read
[references/error-envelope.md](references/error-envelope.md) first: `apierr` is the only error
envelope, every 500 names what failed, and the dispatch and route mappers spell their action
differently. It also lists the known `http.Error` exceptions, which are not to be copied.

---

## 17. Comments carry rationale; history goes in the commit

A comment says **why the code is the way it is** — the constraint, the failure it avoids, the
alternative that was rejected and what broke. It does not narrate what changed, when, or at whose
request. That belongs in the commit body, where `git log` and `git blame` can find it and where it
does not rot as the code moves.

```go
// Wrong — history in the code.
// Changed in v0.5 after the review; used to use the request context.

// Right — rationale in the code.
// Detached from the request context on purpose: a browser disconnect must not cancel the wait,
// unregister the result waiter and drop the audit write while the agent carries on mutating.
```

---

## 18. Audit policy by mutation class

Every mutating action produces an audit event; *how* depends on the class. Read
[references/audit-policy.md](references/audit-policy.md) before writing or reviewing a mutation,
an audit write, or background work with a retry policy.

- **(a) Controller-local DB mutation:** audit row and state change in one transaction, published
  after the commit; no failure row, because a rollback leaves nothing to record.
- **(b) Agent-dispatched Docker mutation:** intent recorded before dispatch, fail closed if it
  cannot be; an unanswered mutation is `indeterminate`, never `failure`.
- **(c) Settlement of a mutation that already happened:** an unrecordable success answers 207
  with `mutationPerformed`, never 500.
- **(d) Automatic lifecycle and sweep retries:** interval, bound and unclassifiable-outcome
  handling written next to the constants.

---

## 19. `time.Sleep` in tests: classify before you write one

Positive eventual waits use `testsync.WaitFor`; a surviving sleep must be a negative assertion, a
real elapsed window, or an ordering barrier, with a comment saying which. Read
[references/test-sleeps.md](references/test-sleeps.md) before writing or converting a sleep.

---

## Quick checklist before submitting Go code

- [ ] Checked §16 for an existing helper before writing a new one; errors go through `apierr`
- [ ] Comments say why, not what changed — history is in the commit body (§17)
- [ ] Mutation follows its class in §18: same transaction, intent before dispatch, 207 on an
      unrecordable success, or a written retry policy
- [ ] Every `time.Sleep` in a test is classified per §19: a positive eventual uses
      `testsync.WaitFor`, and any surviving sleep says which of the other classes it is
- [ ] Each `//nolint` names its linters and says why the fix does not apply

## Lint loop

1. `pre-commit run golangci-lint-full --files <changed .go files>` (or `--all-files`).
2. Fix every finding and re-run until clean.
3. `make verify-go` (build, `go test -race`, vet); fix and re-run until green.
4. `git status` — the `golangci-lint-fmt` formatters may have rewritten files; review and keep
   those changes.
