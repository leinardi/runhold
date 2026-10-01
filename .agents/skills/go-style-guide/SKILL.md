---
name: go-style-guide
description: >
  Project Go style rules enforced by golangci-lint v2 (all linters) + pre-commit.
  Apply when writing, editing, or reviewing any .go file in this repo. Consult
  before generating Go code, not after lint fails.
---

# Go Style Guide — runhold

Rules derived from `.golangci.yaml` (golangci-lint v2, `default: all`) and verified
against the existing codebase in `cmd/` and `internal/`. §1–§15 are what the linters
enforce, §16–§19 are review rules.

golangci-lint is not on `PATH` in every environment; run it through pre-commit
(`pre-commit run golangci-lint-full --all-files`). Never commit with `--no-verify` —
fix the underlying issue instead.

Linters that are **disabled** in `.golangci.yaml`, so their rules do not apply:

| Disabled linter | Reason |
| --- | --- |
| `exhaustruct`, `exhaustruct_v5` | Requires every struct field to be set; too noisy for short-lived structs |
| `gomodguard` | Replaced by `gomodguard_v2`, which is enabled |
| `gochecknoglobals` | Package-level sentinels, registries and defaults are intentional |
| `nonamedreturns` | Named returns are allowed |
| `wsl` | Whitespace style is enforced by `gofumpt` instead |

The formatters (`gci`, `gofmt`, `gofumpt`, `goimports`, `golines`) run in the
`golangci-lint-fmt` hook and in CI.

---

## 1. Import grouping

Three groups, separated by blank lines — this is enforced by both `gci` and
`goimports` simultaneously, and they must agree:

```go
import (
    // Group 1: stdlib
    "context"
    "errors"
    "fmt"

    // Group 2: third-party (everything that is NOT this module)
    "github.com/moby/moby/client"
    "github.com/prometheus/client_golang/prometheus"
    "golang.org/x/sys/unix"
    "gopkg.in/yaml.v3"

    // Group 3: local module (github.com/leinardi/runhold/...)
    "github.com/leinardi/runhold/internal/logger"
)
```

Within each group imports are sorted alphabetically. A blank line between groups
is required; no blank lines within a group. Getting this wrong triggers both
`gci` and `goimports`.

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

Always wrap errors so callers can use `errors.Is`/`errors.As`:

```go
return fmt.Errorf("inspect container %q: %w", id, err)
```

The prefix is a short, lowercase phrase naming the operation, not a full
sentence: no capital letters, no trailing period.

Use `errors.Is`/`errors.As` (or Go 1.26's `errors.AsType[T]`) for comparisons, never
`==` on error values — `err113` flags that too. Docker API errors are classified with
`github.com/containerd/errdefs` (`cerrdefs.IsNotFound`), which works because the Docker
client maps HTTP status codes to those errors.

Prefer flat code with early returns; no `else` after a `return` (`revive`'s
`indent-error-flow`).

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

Use `errors.Join`:

```go
var errs []error
for _, item := range items {
    processErr := process(item)
    if processErr != nil {
        errs = append(errs, fmt.Errorf("process %q: %w", item, processErr))
    }
}
return errors.Join(errs...)
```

### 2e. Ignoring errors explicitly

When an error return genuinely cannot be acted upon (draining a response body
before closing it, writing to a `ResponseWriter`), assign it to the blank
identifier:

```go
_, _ = io.Copy(io.Discard, resp.Body)
```

---

## 3. `nolint` directives

`nolintlint` enforces three things:

- **Specific**: name every linter — no bare `//nolint`
- **Explanation required**: every directive needs `// reason`
- **No unused**: remove directives when the code no longer triggers that linter

The explanation says why the fix does not apply here, not which rule fired (§17).

### Inline (same-line) — for a single statement or return

```go
switch evt.Type { //nolint:exhaustive // every other event type is irrelevant to notifications
```

### Preceding-line — for a function or type declaration

```go
//nolint:gocyclo,cyclop // inherent: this select is the session's whole state machine
func (sess *session) run(lifecycleCtx context.Context) {
```

### Multiple linters — comma-separated, no spaces

```go
//nolint:cyclop,gocyclo,funlen // exhaustive action-type switch: size scales with the action list, not with logic
```

Always name all linters that fire. If `gocyclo` AND `cyclop` both fire for a
complex function, suppress both. Same for `gocyclo`/`cyclop`/`gocognit` when
all three exceed their thresholds.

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

Use `any` instead of `interface{}`. `gofmt` rewrites `interface{}` → `any`
automatically, but write `any` in new code to avoid the formatter changing
your diff.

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
- Comment style: gocritic's `whyNoLint` check is disabled, but all `//nolint`
  directives still need an explanation per nolintlint's `require-explanation` setting.

Doc comments:

- Every exported function, type, and variable has a doc comment beginning with
  the symbol name.
- Unexported symbols get one when their purpose is not obvious from the name;
  simple getters/setters may omit it.
- Inline comments explain *why*, not *what* (see [§17](#17-comments-carry-rationale-history-goes-in-the-commit)).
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

- **Local variables** follow the same distance rule: a variable named `c` that
  is still used more than 5 lines later is flagged; rename it to reflect its type
  or role.

Rule of thumb: if the name alone doesn't tell you what the variable holds,
make it longer.

---

## 14. `modernize` — no pointer-boxing helpers

The `modernize` linter (`newexpr` check) flags any function whose sole purpose
is to return a pointer to its argument — the generic `func ptr[T any](v T) *T`
included — at the declaration and at every call site. Go 1.26's `new` takes an
expression, so no helper is needed:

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
| A mutation that must outlive the request | `opctx.Detach(req.Context(), 0)` — `0` is `opctx.DefaultBudget` (5 minutes), which is what every handler uses | `req.Context()`, which a browser disconnect cancels mid-mutation |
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

`Detach` on a context that is already detached reuses the outer operation and hands back a no-op
`Cancel`, so a handler that set its own budget keeps it: the dispatcher's budget does not silently
shorten an operation the caller owns.

**One error envelope.** `apierr` is the only thing that may write an error body. A new failure mode
gets a new stable code there, not a bespoke shape at one call site: the frontend switches on those
codes, and a handler that invents its own leaves a client that cannot tell what happened. This is
the rule, not yet a description of every line. No `http.Error` survives under `internal/api` any
more; two places outside it still write one, and both are debt:

- `internal/server/meta_handlers.go` (`handleMe`, `handleServerInfo` and `handleDebugAudit`,
  serving `/api/me`, `/api/server/info` and the debug audit route) — debt, and nothing is
  scheduled to clean it up yet.
- `internal/transport/hub/session.go` (`ConnectHandler`, serving `/api/agents/connect`) — the one
  with an argument for it: the response goes to an agent failing a WebSocket upgrade, not to the
  frontend. It is still not a pattern to copy.

Do not copy either of them, and do not add one.

**Every 500 names what failed.** `WriteInternal(resp, action, err)` takes the action for a reason:
it is the only thing the log line will say, and "internal error" in a log is a failure nobody can
place. The action is a verb phrase for what the handler was doing — `"look up container to
restart"`, `"build agent logs start request"` — not the error's own text, which is logged
alongside it. A handler that writes its own body instead of going through `WriteInternal` still
logs: `apierr.LogFailure(action, err)` before it answers, because a 500 with no log line at all is
worse than one logged badly.

The two mappers that fall through to a 500, `apierr.WriteDispatchError` and
`resourceremove.WriteRouteError`, take an action for the same reason and pass it down. They do not
take the same shape, because they fail at different moments:

- `WriteDispatchError` reports an action that was sent, so its action is always
  `"dispatch " + string(...)` with the `wire.ActionType` being sent — `"dispatch container.restart"`.
  Do not hand-write English there: the point is that the log line, the audit row and the agent all
  spell the action the same way. Take the constant from whoever owns the dispatch — a handler that
  reports on a dispatch another package issues references that package's constant rather than
  repeating its value.
- `WriteRouteError` fails while deciding *which agent* should receive the action, before any
  dispatch exists, so there is no `wire.ActionType` to name. Its action is an ordinary verb phrase
  for the routing — `"route volume removal"`, `"route config inspect to a manager"`.

---

## 17. Comments carry rationale; history goes in the commit

A comment says **why the code is the way it is** — the constraint, the failure it avoids, the
alternative that was rejected and what broke. It does not narrate what changed, when, or at whose
request. That belongs in the commit body, where `git log` and `git blame` can find it and where it
does not rot as the code moves.

```go
// Bad — history in the code.
// Changed in v0.5 after the review; used to use the request context.

// Good — rationale in the code.
// Detached from the request context on purpose: a browser disconnect must not cancel the wait,
// unregister the result waiter and drop the audit write while the agent carries on mutating.
```

The same rule is what makes `//nolint` explanations useful: say why the fix does not apply here,
not that the linter complained.

---

## 18. Audit policy by mutation class

"Every mutating action must produce an audit event" is the invariant. *How* it is satisfied depends
on whether the mutation is the controller's own, or something an agent did to Docker that cannot be
taken back. Four classes, each with code that already implements it — copy that shape.

### (a) Controller-local database mutation

The audit row and the state change go in **one transaction**, and the event is published **after**
the commit.

`internal/api/agents/revoke.go` (`commitRevocation`) and
`internal/api/quarantines/handler.go` (`commitAcknowledgement`): `BeginTx`, the mutation,
`audit.New(qtx).Record`, `Commit`, then `PublishAudit`. An audit insert that fails rolls the
revocation back, so the token stays valid, the session is untouched and the request fails — there
is no state in which a credential is withdrawn without a record of who withdrew it. Publishing
after the commit is equally deliberate: a subscriber must never see an event for a transaction that
then rolled back.

**This class writes no failure event, and that supersedes the "both outcomes, success and failure"
rule in the `mutating-action` skill (§1) for class (a).** That rule is right for a mutation whose
effect is already out in the world when it fails — there, a failure nobody recorded is a mutation
nobody can account for. Here the transaction is the accounting: a rollback leaves no mutation to
record, so a failure row would describe something that did not happen. Add a failure `Record` only
outside the transaction's reach.

**`PublishAudit` is not optional here either.** A row appended through `audit.New(qtx)` never went
through the auditor's own `Record`, so its fan-out never ran: without the post-commit publish the
event reaches no browser stream and no external sink at all. Take the publisher as a one-method
interface declared in the consuming package (`AuditPublisher` — `dispatcher`, `agents` and
`quarantines` each declare their own; `*server.busAuditor` satisfies all three), call it once after
the commit, and never also call `Record` — that would write a second row for one mutation.

### (b) Agent-dispatched Docker mutation

The intent is recorded **before** dispatch, and a failure to record it fails the request closed —
nothing is sent.

`internal/dispatcher/dispatcher.go`: `AcquireActionIntent` claims the intent and the target's
dispatch lease before the action reaches the agent, and `errNoLifecycleStore` refuses to dispatch
at all when the lifecycle tables are missing, because dispatching would perform a mutation with no
intent, no lease and no audit trail. Note what the intent is *not*: it describes an intention, not
an event, so an exchange that never produced an answer discards the pre-dispatch outcome.

What it records instead is the safety property of the whole class. An unanswered mutation is
`audit.ResultIndeterminate`, never `ResultFailure` (`classifyOutcome` → `undecidedOutcome`): the
agent may have applied it, and a failure row would tell an operator the opposite. A send that never
left the controller *is* a failure, because nothing was mutated. An action whose repetition is not
harmless sets `QuarantineOnIndeterminate`, which blocks further dispatch against that target until
an operator acknowledges the unresolved outcome — per action, not globally, because a Compose
refresh recreates containers while a restart does not.

### (c) Settlement of a mutation that already happened

Once the agent reports success, the mutation cannot be rolled back. If the record cannot be
completed, the honest answer is **207 Multi-Status**, not 500.

`internal/api/apierr/dispatch.go`: `WriteIncompleteRecord` answers 207 with an
`IncompleteRecordResponse` carrying `mutationPerformed: true`, which is what tells the client not
to retry — a 500 would invite exactly the retry that must not happen, because the action already
took effect and repeating it would apply it twice. It is reached from `Wait`, when `settle` returns
an error and the dispatcher hands back an `IncompleteRecordError`.

Only that one outcome is class (c). `apierr.WriteDispatchError` is the single mapper from a
dispatcher sentinel to a response, and the other three codes it writes belong to earlier moments,
where nothing was mutated:

| Code | Status | Where it comes from |
| --- | --- | --- |
| `target_busy` | 409 | `Begin`, when `AcquireActionIntent` finds another operation holding the lease — pre-dispatch refusal |
| `target_quarantined` | 409 | `Begin`'s quarantine check — pre-dispatch refusal |
| `timeout` | 504 | the exchange, when the agent does not answer inside the action budget |
| `audit_record_incomplete` | 207 | a failed `settle`, whatever the exchange returned — `Wait` checks the settle error first, because a mutation that may have taken effect must not be reported as a plain failure |

Answering 207 with `mutationPerformed` for a busy or quarantined target would tell a client a
mutation happened that never left the controller. Reach for it only on the last row.

### (d) Automatic lifecycle and sweep retries

Anything that runs without a caller needs its retry policy written down where the constants live,
because nobody is watching it fail.

`internal/dispatcher/sweep.go`: `IntentExpiry` (15 minutes, comfortably beyond the longest action
budget, so a merely slow operation settles itself) and `SweepInterval` (one minute). The sweep does
not retry the action — it converts an abandoned intent into an `indeterminate` audit event plus a
quarantine, through the same claim-append-delete transaction the normal path uses, so the target is
never momentarily free between the two. `internal/registry`'s host backoff is the other shape: a
policy persisted in the database, so a controller that restarts mid-backoff does not resume asking
a registry that just objected.

New background work states its interval, its expiry or attempt bound, and what it does with an
outcome it cannot classify — in the code, next to the constants.

---

## 19. `time.Sleep` in tests: classify before you write one

A sleep is the right tool for exactly three of the five things tests use it for. Decide which of
these a site is *before* writing or converting it; the class dictates the shape.

**Positive eventual — never a sleep.** "Something another goroutine will do has happened": a row
reaches the database, a session registers, a sink records an attempt. Use
`testsync.WaitFor(tb, timeout, what, cond)`. It polls every `testsync.PollInterval` and fails
naming `what`, so a slow machine costs milliseconds instead of flaking, and the timeout message
says which contract was broken rather than "unexpected nil". A hand-rolled `for { … deadline …
time.Sleep }` is this class too — convert it. When a helper serves several callers with different
reasons for expecting the thing, thread `what` through as a parameter rather than flattening them
to one message.

This class needs something *observable* to poll. Where the only honest observable is unexported,
prefer adding a small read-only seam on the production type over poking at internals:
`hub.Hub.CurrentSessionID` and `eventbus.Bus.SubscriberCount` exist for this, and both answer a
question a diagnostic endpoint could reasonably ask too. Waiting on "a session exists" is subtly
wrong for a reconnect — one already exists — so the dial helpers wait for the session id to differ
from the one they read before dialing.

**Negative assertion — a sleep, bounded and commented.** "Nothing happens": a deduplicated
notification never fires, a route never matches. There is no condition to poll for; the test gives
the wrong behavior a bounded chance to appear and then asserts it did not. Say so in a comment, so
the next reader does not "fix" it into a `WaitFor` that cannot exist.

**Real elapsed window — a sleep, and the duration is the point.** A dedup window, an idle timeout,
a creation stamp with one-second resolution, a probe cadence measured against `WithPingConfig`.
The duration is under test; shortening it changes what is asserted. Name the window as a constant
or express it as a multiple of the interval under test (`10 * pingInterval`), never a bare literal
chosen by feel.

**Ordering barrier with no quiescence signal — a sleep, and say why no seam exists.** "Let the
consume loop reach the blocking Send before stopping", or a generic envelope sender that cannot
know what its caller will assert. These are the ones worth revisiting when a seam appears; the
comment is what makes that possible.

**Poll tick inside an eventual-wait helper — already correct.** The sleep inside
`testsync.WaitFor` itself, and the integration suite's own poll helpers. Leave them.

Two shapes are always wrong: a sleep whose comment says "give X time to Y" where Y is observable,
and a sleep added to make a flaky test pass without deciding which class it belongs to.

---

## Quick checklist before submitting Go code

- [ ] Imports in 3 groups: stdlib / third-party / local, alphabetical within each
- [ ] No `if err := f(); err != nil` — split to two lines
- [ ] All errors wrapped with `%w`; `cerrdefs.IsNotFound` / `errors.Is` for classification
- [ ] No `errors.New` or `%w`-less `fmt.Errorf` in a function body: wrap a package-level sentinel
- [ ] `any` not `interface{}`; `new(expr)`, not a pointer-boxing helper
- [ ] Numbers other than 0–3 extracted to named constants (non-test code)
- [ ] Each `//nolint` names specific linters and explains why the fix does not apply
- [ ] No `FIXME` comments
- [ ] Function statement count ≤ 50 (non-test code)
- [ ] No shadowed variables
- [ ] Checked §16 for an existing helper before writing a new one; errors go through `apierr`
- [ ] Comments say why, not what changed — history is in the commit body (§17)
- [ ] Mutation follows its class in §18: same transaction, intent before dispatch, 207 on an
      unrecordable success, or a written retry policy
- [ ] Every `time.Sleep` in a test is classified per §19: a positive eventual uses
      `testsync.WaitFor`, and any surviving sleep says which of the other classes it is
