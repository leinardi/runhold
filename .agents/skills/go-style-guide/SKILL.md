---
name: go-style-guide
description: >
  Go coding rules for runhold. Covers the golangci-lint v2 (`default: all`) rules that
  bite: import groups, sentinel errors wrapped with %w, nolint directives, complexity
  limits, mnd, varnamelen and depguard. Also covers review rules: reuse shared helpers
  (apierr, opctx, resourceremove, testsync, dbtest), comments carry rationale, audit
  policy per mutation class, and time.Sleep in tests. Use when writing, editing, or
  reviewing any .go file in runhold, before generating code rather than after lint fails.
---

# Go Style Guide — runhold

Rules derived from `.golangci.yaml` (golangci-lint v2, `default: all`) and verified
against the existing codebase in `cmd/` and `internal/`. §1–§15 are what the linters
enforce, §16–§19 are review rules.

golangci-lint is not on `PATH` in every environment; run it through pre-commit (`make go-lint`
runs the whole-module hook at its pin). Never commit with `--no-verify` — fix the underlying issue
instead.

`run.build-tags` is `integration` and `image`, so the linter also loads the tagged packages
(`test/integration`, `internal/testenv`, `test/image`). Code behind those tags is linted like
everything else; `make verify-go` vets it too (`go-vet-integration`, `go-vet-image`).

Linters that are **disabled** in `.golangci.yaml`, so their rules do not apply:

| Disabled linter | Reason |
| --- | --- |
| `exhaustruct`, `exhaustruct_v5` | Requires every struct field to be set; too noisy for short-lived structs |
| `gomodguard` | Replaced by `gomodguard_v2`, which is enabled |
| `gochecknoglobals` | Package-level sentinels, registries and defaults are intentional |
| `nonamedreturns` | Named returns are allowed |
| `wsl` | The deprecated v4 linter; its successor `wsl_v5` stays enabled |

The formatters (`gci`, `gofmt`, `gofumpt`, `goimports`, `golines`) run in the
`golangci-lint-fmt` hook and in CI.

---

## 1. Import grouping

Three groups separated by blank lines — stdlib, third-party, then this module
(`github.com/leinardi/runhold/...`) — alphabetical within each group. `gci` and
`goimports` both enforce it and the formatters fix it; write it right to keep the diff
clean.

---

## 2. Error handling

### 2a. No inline error assignment in `if` (`noinlineerr`)

**Wrong:**

```go
if err := doSomething(); err != nil {
```

**Right:**

```go
err := doSomething()
if err != nil {
```

When a variable is already declared in the same scope, use `=` not `:=` for
the second and later assignments:

```go
err := firstThing()
if err != nil { ... }
err = secondThing() // = not :=
if err != nil { ... }
```

### 2b. Wrap errors with `%w` (`errorlint`)

```go
return fmt.Errorf("inspect container %q: %w", id, err)
```

Use `errors.Is`/`errors.As` (or `errors.AsType[T]`) for comparisons, never `==` on
error values — `err113` flags that too. Docker API errors are classified with
`github.com/containerd/errdefs` (`cerrdefs.IsNotFound`), which works because the Docker
client maps HTTP status codes to those errors. Prefer `errors.AsType[T]` over `errors.As` with a
pointer to a target variable: it returns the typed value and a bool, with no variable to declare:

```go
_, tooLarge := errors.AsType[*http.MaxBytesError](err)
```

### 2c. Errors are sentinels, detail is wrapped (`err113`)

`err113` flags every `errors.New` inside a function body and every `fmt.Errorf`
without a `%w` verb — a static message included. Declare the error once as a
package-level sentinel and attach the runtime detail by wrapping it:

```go
return fmt.Errorf(
    "%w: compose_projects.%s: project_name %q is already declared by compose_projects.%s",
    ErrInvalidComposeProject,
    key,
    project.ProjectName,
    first,
)
```

Suppress with `//nolint:err113` only when no sentinel can fit, and say why (§3):

```go
return fmt.Errorf( //nolint:err113 // dynamic value from user config
    "require-label %q: must be key=value format",
    policy,
)
```

Sentinels are package-level `var`s built with `errors.New`. Export them (`Err…`)
when callers need `errors.Is`; unexported is fine for package-internal use:

```go
var ErrInvalidComposeProject = errors.New("invalid compose project")
var ErrRefused = errors.New("compose probe refused")
```

When an error must carry structured data, implement `error` on a private struct
and have the constructor return `error`, not the concrete type, so callers are not
coupled to it.

### 2d. Aggregating multiple errors

Aggregate with `errors.Join`; name per-item errors after their source (§12).

### 2e. Ignoring errors explicitly

Unactionable errors (draining a body, `ResponseWriter` writes): `_, _ = …`.

---

## 3. `nolint` directives

`nolintlint` enforces three things:

- **Specific**: name every linter — no bare `//nolint`
- **Explanation required**: every directive needs `// reason`
- **No unused**: remove directives when the code no longer triggers that linter

The explanation says why the fix does not apply here, not which rule fired (§17). Put the
directive on the same line for a statement, on the preceding line for a func or type.
Name every linter that fires, comma-separated with no spaces — `gocyclo`, `cyclop` and
`gocognit` usually fire together:

```go
//nolint:cyclop,gocyclo,funlen // exhaustive action-type switch: size scales with the action list, not with logic
```

**Suppressions are ratcheted.** [`.suppressions-baseline`](../../../.suppressions-baseline) holds
one count per rule (`nolint/<linter>`, plus the eslint, ts-directive, fallow, shellcheck and
hadolint families). `scripts/check-suppressions.sh` runs as the `check-suppressions` pre-commit
hook and refuses a count above its baseline, a rule the baseline does not know, a count below its
baseline (the file must describe the tree), and a staged diff that adds a suppression line without
also changing the baseline. Every new, moved or removed suppression therefore needs
`scripts/check-suppressions.sh --update`, committed with the change that earned it. Raising a count
needs a reviewer's agreement; the baseline file is what they read (AGENTS.md, "Suppressions are
ratcheted").

---

## 4. Complexity limits

| Linter | Threshold | Note |
| --- | --- | --- |
| `gocyclo` | 15 | Cyclomatic complexity |
| `cyclop` | 15 | Same metric, different linter — both fire together |
| `gocognit` | 35 | Cognitive complexity |
| `funlen` | 50 statements | Lines are disabled (`lines: -1`) |

Prefer extracting helpers over suppressing. When suppression is the right call
(e.g., a function that branches over many independent config fields), explain
why in the nolint comment.

Test files are exempt from `funlen`, `gocognit`, `gocyclo`, `maintidx` and the
`cyclop` "calculated cyclomatic complexity" check.

---

## 5. Magic numbers (`mnd`)

Numbers 0, 1, 2, 3 are allowed everywhere. Any other literal integer/float in
an `argument`, `case`, `condition`, or `return` position needs a named constant.
Any literal used more than once, or that needs explaining, is a constant too:

```go
const (
    pollIntervalAvailable = 30 * time.Second
    backoffProbeMin       = 2 * time.Second
    backoffProbeMax       = 60 * time.Second
)
```

`strings.SplitN` is excluded from mnd checks.

Test files (`_test.go`) are fully exempt from `mnd`.

---

## 6. Type aliases

Write `any`, not `interface{}` — the `gofmt` rewrite rule would otherwise change your diff.

---

## 7. Struct size (`gocritic hugeParam`)

Structs passed by value that are over ~80 bytes trigger `hugeParam`. Pass by
pointer instead — or add `//nolint:gocritic // <interface constraint reason>`
when the signature is fixed by an interface (e.g., `slog.Handler`).

The same applies to `rangeValCopy`: iterate large slices by index
(`service := &services[index]`).

---

## 8. Line length (`lll`)

Max 140 characters. `golines` wraps automatically, but try to stay within
bounds when writing new code — especially long function signatures and struct
tags. Test files are exempt.

---

## 9. Forbidden packages (`depguard`)

| Forbidden | Use instead |
| --- | --- |
| `github.com/sirupsen/logrus` | `github.com/leinardi/runhold/internal/logger` (only the logger package itself may touch logging backends) |
| `github.com/pkg/errors` | stdlib `errors` + `fmt.Errorf(...%w...)` |
| `github.com/instana/testify` | `github.com/stretchr/testify` |
| `github.com/docker/docker/…` and `github.com/moby/moby/…` (outside `internal/dockerclient`, `internal/agent/collector`, `internal/testenv`, `test/integration`) | go through `internal/dockerclient` — this is the IaC-safety boundary; new runtime mutations must be reviewed against the core invariant |

---

## 10. Comments and `godox`

- `FIXME` is flagged by `godox`. Do not leave `FIXME` comments in committed code.
- `TODO` is allowed.

Doc comments:

- Every exported function, type, and variable has a doc comment beginning with
  the symbol name.
- Inline comments explain *why*, not *what* (§17).
- Do not add doc comments or comment scaffolding to code you did not otherwise
  change, e.g. as a side effect of a bug fix.

---

## 11. Duplication (`dupl`)

Avoid copy-pasting blocks longer than ~100 tokens. Extract shared logic into a
helper. Test files are exempt from `dupl`.

---

## 12. Shadowing (`govet shadow`)

`govet` shadow detection is enabled. Avoid re-declaring variables with `:=`
when they shadow an outer-scope variable. Prefer distinct names or
restructuring to avoid shadows — name errors after their source (`listErr`,
`processErr`) rather than reusing `err` in a nested scope.

---

## 13. Variable naming (`varnamelen`)

Short variable names are fine in tight scopes (loop indices `i`, `k`, map
values `v`). `varnamelen` flags a name shorter than 3 characters whose last use
is more than 5 lines from its declaration (its defaults: `min-name-length: 3`,
`max-distance: 5`). Test files are exempt.

**Specific rules that bite most often:**

- **Receivers are exempt**: `(sess *session)`, `(ex *Executor)`, `(s *server)` — all fine.
- **Parameters are checked like locals.** A one-letter parameter passes in a
  three-line function and is flagged as soon as the body grows, so give
  parameters ≥ 3-char descriptive names from the start:

  ```go
  // Wrong — 's', 'l', 'n' are too short for params
  func parseMode(s string) (Mode, error)
  func parseGlobList(raw, l string) ([]string, error)
  func isNodeSchedulable(n *swarm.Node) bool

  // Right
  func parseMode(modeStr string) (Mode, error)
  func parseGlobList(raw, labelName string) ([]string, error)
  func isNodeSchedulable(node *swarm.Node) bool
  ```

---

## 14. `modernize` — no pointer-boxing helpers

The `modernize` linter (`newexpr` check) flags any function whose sole purpose
is to return a pointer to its argument — the generic `func ptr[T any](v T) *T`
included — at the declaration and at every call site. `new` takes an expression,
so no helper is needed:

```go
// Wrong — flagged twice
func uint64Ptr(v uint64) *uint64 { return &v }
service.Spec.Mode.Replicated = &swarm.ReplicatedService{Replicas: uint64Ptr(3)}

// Right
service.Spec.Mode.Replicated = &swarm.ReplicatedService{Replicas: new(uint64(3))}
```

Taking the address of a local (`val := computeSomething()`, then `&val`) is fine
too, and reads better when the value is computed or used more than once.

---

## 15. Constant strings (`goconst`)

String literals appearing 3+ times with length ≥ 2 should be extracted to a
named constant. Test files are exempt.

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

- [ ] Imports in 3 groups: stdlib / third-party / local, alphabetical within each
- [ ] No `if err := f(); err != nil` — split to two lines
- [ ] All errors wrapped with `%w`; `cerrdefs.IsNotFound` / `errors.Is` for classification
- [ ] No `errors.New` or `%w`-less `fmt.Errorf` in a function body: wrap a package-level sentinel
- [ ] `any` not `interface{}`; `new(expr)`, not a pointer-boxing helper
- [ ] Numbers other than 0–3 extracted to named constants (non-test code)
- [ ] Each `//nolint` names specific linters, explains why the fix does not apply, and moves
      `.suppressions-baseline`
- [ ] No `FIXME` comments
- [ ] Function statement count ≤ 50 (non-test code)
- [ ] No shadowed variables
- [ ] Checked §16 for an existing helper before writing a new one; errors go through `apierr`
- [ ] Comments say why, not what changed — history is in the commit body (§17)
- [ ] Mutation follows its class in §18: same transaction, intent before dispatch, 207 on an
      unrecordable success, or a written retry policy
- [ ] Every `time.Sleep` in a test is classified per §19: a positive eventual uses
      `testsync.WaitFor`, and any surviving sleep says which of the other classes it is

## Lint loop

1. `pre-commit run golangci-lint-full --files <changed .go files>` (or `--all-files`).
2. Fix every finding and re-run until clean.
3. `make verify-go` (build, `go test -race`, vet); fix and re-run until green.
4. `git status` — the `golangci-lint-fmt` formatters may have rewritten files; review and keep
   those changes.
