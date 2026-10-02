# Audit policy by mutation class — runhold

Detail for §18 of [the Go style guide](../SKILL.md). Read it before writing or reviewing any code
that mutates state, records an audit event, or runs background work with a retry policy.

## Contents

- (a) Controller-local database mutation
- (b) Agent-dispatched Docker mutation
- (c) Settlement of a mutation that already happened
- (d) Automatic lifecycle and sweep retries

"Every mutating action must produce an audit event" is the invariant. *How* it is satisfied depends
on whether the mutation is the controller's own, or something an agent did to Docker that cannot be
taken back. Four classes, each with code that already implements it — copy that shape.

## (a) Controller-local database mutation

The audit row and the state change go in **one transaction**, and the event is published **after**
the commit.

`internal/api/agents/revoke.go` (`commitRevocation`) and
`internal/api/quarantines/handler.go` (`commitAcknowledgement`): `BeginTx`, the mutation,
`audit.New(qtx).Record`, `Commit`, then `PublishAudit`. An audit insert that fails rolls the
revocation back, so the token stays valid, the session is untouched and the request fails — there
is no state in which a credential is withdrawn without a record of who withdrew it. Publishing
after the commit is equally deliberate: a subscriber must never see an event for a transaction that
then rolled back.

**This class writes no failure event, and that supersedes the "success and failure" audit rule in
the *Action flow* section of the `mutating-action` skill.** That rule is right for a mutation whose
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

## (b) Agent-dispatched Docker mutation

The intent is recorded **before** dispatch, and a failure to record it fails the request closed —
nothing is sent.

`internal/dispatcher/dispatcher.go`: `AcquireActionIntent` claims the intent and the target's
dispatch lease before the action reaches the agent, and `errNoLifecycleStore` refuses to dispatch
at all when the lifecycle tables are missing, because dispatching would perform a mutation with no
intent, no lease and no audit trail. The intent describes an intention, not an event, so an
exchange that never produced an answer discards the pre-dispatch outcome.

What it records instead is the safety property of the whole class. An unanswered mutation is
`audit.ResultIndeterminate`, never `ResultFailure` (`classifyOutcome` → `undecidedOutcome`): the
agent may have applied it, and a failure row would tell an operator the opposite. A send that never
left the controller *is* a failure, because nothing was mutated. An action whose repetition is not
harmless sets `QuarantineOnIndeterminate`, which blocks further dispatch against that target until
an operator acknowledges the unresolved outcome — per action, not globally, because a Compose
refresh recreates containers while a restart does not.

## (c) Settlement of a mutation that already happened

Once the agent reports success, the mutation cannot be rolled back. If the record cannot be
completed, the honest answer is **207 Multi-Status**, not 500.

`internal/api/apierr/dispatch.go`: `WriteIncompleteRecord` answers 207 with an
`IncompleteRecordResponse` carrying `mutationPerformed: true`, which tells the client not to retry —
a 500 would invite exactly the retry that must not happen, because the action already took effect
and repeating it would apply it twice. It is reached from `Wait`, when `settle` returns an error and
the dispatcher hands back an `IncompleteRecordError`.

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

## (d) Automatic lifecycle and sweep retries

Anything that runs without a caller needs its retry policy written down where the constants live,
because nobody is watching it fail.

`internal/dispatcher/sweep.go`: `IntentExpiry` (comfortably beyond the longest action budget, so a
merely slow operation settles itself) and `SweepInterval`. The sweep does not retry the action — it
converts an abandoned intent into an `indeterminate` audit event plus a quarantine, through the same
claim-append-delete transaction the normal path uses, so the target is never momentarily free
between the two. `internal/registry`'s host backoff is the other shape: a policy persisted in the
database, so a controller that restarts mid-backoff does not resume asking a registry that just
objected.

New background work states its interval, its expiry or attempt bound, and what it does with an
outcome it cannot classify — in the code, next to the constants.
