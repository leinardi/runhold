---
name: rust-style-guide
description: >
  Rust coding rules for runhold. Covers the workspace lints and each product crate's
  clippy.toml bans whose fix is not obvious from the message (#[expect] with a reason, no
  unwrap or expect outside tests, the wall-clock, file-write, process and Docker bans), and
  points at beautiful-rust:rust-best-practices for the rest. Also covers review rules: reuse
  shared helpers (api::common, dispatcher::op, api::common::removal, db::testing, wait_for),
  comments carry rationale, audit policy per mutation class, and sleeps in tests. Use when
  writing, editing, or reviewing any .rs file in runhold, before generating code rather than
  after clippy fails.
---

# Rust Style Guide — runhold

The workspace `Cargo.toml` (`[workspace.lints]`) and each product crate's `clippy.toml` are the
source of truth for the lints; this skill does not restate what a lint message already says. For
idiom, API design, errors, async and tests, load `beautiful-rust:rust-best-practices` first: it
is the general guide, and §1 below lists only what Runhold adds to it. §2–§5 are review rules no
linter checks.

Never commit with `--no-verify`.

---

## 1. Lints that bite

**The workspace set** (`Cargo.toml`): `unsafe_code = "forbid"`, clippy `pedantic`,
`unwrap_used` and `expect_used` denied outside tests, `wildcard_enum_match_arm`,
`min_ident_chars`, and `allow_attributes` with `allow_attributes_without_reason`.

- **Silence a lint with `#[expect(clippy::name, reason = "...")]` on the narrowest item**, never
  `#[allow]`. `expect` fails once the lint stops firing, so a stale suppression cannot stay. The
  reason says why the fix does not apply here, not which rule fired, and shows that the
  extraction was tried (AGENTS.md, Rules).
- **No `unwrap` or `expect` in product code.** A fallible step returns a `Result`; an invariant
  that cannot fail is still a `Result` or a match, not a panic. Tests may use both
  (`allow-unwrap-in-tests`, `allow-expect-in-tests`).
- **A match on an enum names every variant** (`wildcard_enum_match_arm`), so a new variant is a
  compile-time decision at every match.

**The lint boundary** (each product crate's `clippy.toml`, denied through `disallowed_*`;
[`docs/features/technical-stack/rust.md`](../../../docs/features/technical-stack/rust.md#lint-boundary)
has the full table, and `meta/tests/lint_inheritance.rs` checks that every product crate holds its
bans):

- **The wall clock** (`SystemTime::now`, `std::time::Instant::now`, jiff's `now`) is read
  through the injected rust-common `Clock`; `tokio::time::Instant` follows the paused test clock
  and stays allowed.
- **No file write** in a product crate. The agent's one exemption is `state.rs`; SQLite files are
  created by sqlx.
- **No process spawn**, except in the agent's `compose::cli`.
- **Output goes through `tracing`**: `print*`, `eprint*` and `dbg` are banned; the CLI's own
  help and refusals use an explicit `writeln!` to a handle.
- **Docker** is reached only through `runhold-docker` (the crate graph, proved by
  `deny-shipped-*.toml` and `meta/tests/docker_boundary.rs`), and every bollard call that changes
  Docker state is banned there too: each mutation in `ops.rs` or `prune.rs` carries one
  `#[expect(clippy::disallowed_methods, reason = "IaC-reviewed: …")]` (`mutating-action`).

**Comments.** By convention every public item has a doc comment; no lint enforces it (`missing_docs`
is not enabled, and `cargo doc -D warnings` catches only rustdoc's own warnings). Do not add doc
comments to code you did not otherwise change.

---

## 2. Reuse before writing

Every helper below exists because the hand-written version of it was written more than once and
the copies disagreed. Before adding a preflight, an operation, a decoder, a wait or a fixture,
check whether one of these already answers the question, and if it nearly does, extend it rather
than forking it. Paths are under `crates/runhold-controller/src/` unless they name a crate.

| Need | Use | Not |
| --- | --- | --- |
| Any error response from an HTTP handler | `api::common`: `not_found`, `unauthenticated`, `forbidden`, `internal`, `error` with a stable snake_case code | a hand-built JSON error body |
| Answering a dispatched action | `api::common`: `action_accepted` for the 202, `action_failure` for an action the agent refused, `dispatch_error` for the lifecycle outcomes | a per-module accepted body or failure mapper |
| A list answer | `api::common::list` and `respond_page` (the `{items, total}` envelope and its pagination) | a hand-built envelope |
| A mutation that must outlive the request | `Dispatcher::run` or `Dispatcher::begin` with `Origin::Caller`: the operation is detached on the dispatcher's `Tracker` (`dispatcher::op`) with `DEFAULT_BUDGET`, so dropping the request future cancels nothing | work done inside the handler's own future, which a browser disconnect drops mid-mutation |
| An operation that owns a longer-than-default action | `operation_budget_for(timeout)`, the action budget plus the settle headroom; `Origin::Within(&op)` for an action inside that operation (`Op::nested`) | inventing a duration at the call site |
| A read-only call to an agent | `Dispatcher::call`: no lease, no audit row | `run`, which records an operation that never mutated |
| Network, volume, config or secret removal | `api::common::removal`: `gate_safety`, `route_error`, `identity_prev_state` | a hand-copied destructive preflight |
| Container or service removal once the handler's own gates have passed | `api::common::removal`'s `run` (detach, dispatch, forget the row, answer 202) | a hand-copied removal tail |
| Is this resource removable at all | `runhold_protocol::removal` (support policy, allowlist) with `inventory::consumers` (is anything using it) | one boolean that tries to mean both |
| Reading a stored Docker label blob | `runhold_protocol::labels`: `decode_json`, `decode_json_strict` and their `_null_` forms | an inline `serde_json::from_str` with its own idea of what a malformed blob means |
| Is this resource prune-protected, given its stored blob | `runhold_protocol::labels::is_protected_json`, `is_protected_null_json` | decoding the blob at the call site |
| Free text from outside the controller, before it is stored | `runhold_protocol::redact::credentials` | a local scrub |
| Waiting in a test for another task | `hub::testing::wait_for` (controller), the collector tests' poll helper (agent), the suite's `eventually` (`testenv`) | a sleep with a guessed duration |
| A migrated database in a unit test | `db::testing::memory()`, or `at_version(n, seed)` for a test of a data migration (`db-and-migrations`) | opening and migrating a file database per test |
| A handler test | `api::testing`: `read`, `seed`, `dispatcher`, `idle_hub`, the answer stand-ins, and `api::testing::actions` for the admin caller, the auditors and the removal conformance cases | a private harness that drifts from the others |

Writing an error response, a 500, or a dispatch or route error mapper? Read
[references/error-envelope.md](references/error-envelope.md) first: `api::common` is the only
error envelope, every 500 names what failed, and the dispatch and route mappers spell their action
differently.

---

## 3. Comments carry rationale; history goes in the commit

A comment says **why the code is the way it is**: the constraint, the failure it avoids, the
alternative that was rejected and what broke. It does not narrate what changed, when, or at whose
request. That belongs in the commit body, where `git log` and `git blame` can find it and where it
does not rot as the code moves.

```rust
// Wrong: history in the code.
// Changed after the review; used to run inside the handler.

// Right: rationale in the code.
// Detached from the request on purpose: a browser disconnect must not drop the wait, the
// result waiter and the audit write while the agent carries on mutating.
```

A Go name in a doc comment (`(`internal/api/apierr`)`, `/// Go:`TestX``) is provenance: it
says which Go code the item was ported from, and stays.

---

## 4. Audit policy by mutation class

Every mutating action produces an audit event; *how* depends on the class. Read
[references/audit-policy.md](references/audit-policy.md) before writing or reviewing a mutation,
an audit write, or background work with a retry policy.

- **(a) Controller-local database mutation:** audit row and state change in one transaction,
  published after the commit; no failure row, because a rollback leaves nothing to record.
- **(b) Agent-dispatched Docker mutation:** intent recorded before dispatch, fail closed if it
  cannot be; an unanswered mutation is `indeterminate`, never `failure`.
- **(c) Settlement of a mutation that already happened:** an unrecordable success answers 207
  with `mutationPerformed`, never 500.
- **(d) Automatic lifecycle and sweep retries:** interval, bound and unclassifiable-outcome
  handling written next to the constants.

---

## 5. Sleeps in tests: classify before you write one

Positive eventual waits poll with `wait_for`; a surviving sleep must be a negative assertion, a
real elapsed window, or an ordering barrier, with a comment saying which. Read
[references/test-sleeps.md](references/test-sleeps.md) before writing or converting a sleep.

---

## Quick checklist before submitting Rust code

- [ ] `beautiful-rust:rust-best-practices` loaded; §1's bans respected, every `#[expect]` has
      a reason that says why the fix does not apply
- [ ] Checked §2 for an existing helper before writing a new one; errors go through
      `api::common`
- [ ] Comments say why, not what changed; history is in the commit body (§3)
- [ ] Mutation follows its class in §4: same transaction, intent before dispatch, 207 on an
      unrecordable success, or a written retry policy
- [ ] Every sleep in a test is classified per §5

## Lint loop

1. `make rust-fmt`, then `make rust-clippy` (warnings are errors).
2. Fix every finding and re-run until clean.
3. `make verify-rust` (build, fmt, clippy, tests, docs); fix and re-run until green.
4. `make rust-meta-tests` when a `clippy.toml`, a `deny*.toml`, a Dockerfile or a workflow
   changed.
