---
name: db-and-migrations
description: >
  Persistence workflow for runhold's controller database on SQLite: sqlx with compile-checked
  queries against the committed .sqlx/ offline cache, the one baseline migration, forward-only
  migrations, make sqlx-prepare (never a hand-edited .sqlx/), the db::repo modules, and the
  db::testing helpers (memory, at_version) for tests. Use when adding or changing a table, column,
  migration, or query, or touching crates/runhold-controller/migrations/,
  crates/runhold-controller/src/db/**, or .sqlx/.
---

# DB & Migrations — runhold

SQLite through sqlx, in the controller only (`crates/runhold-controller`). Every statement is a
compile-checked `sqlx::query!`, `query_as!` or `query_scalar!` in a `db::repo` module: no SQL
string in business logic.

---

## 1. The schema (`crates/runhold-controller/migrations/`)

- **One baseline.** `0001_baseline.sql` is the whole schema, the one the Go controller's goose
  migrations built, squashed (difference 11). It was generated from Go and is never hand-edited;
  `the_baseline_builds_the_schema_go_migrations_build` (`src/db/tests.rs`) compares what it
  builds with the frozen `testenv/fixtures/db/schema.json`.
- **A database the Go controller migrated is refused** at startup: it carries
  `goose_db_version`, and the fix is a fresh volume. Runhold is unreleased, so there is no
  installed base to carry over.
- **Forward only.** A new migration is `NNNN_short_name.sql`, the next number after the highest
  file, with the GPL header and no `.down.sql`. Never edit a migration already committed: add a
  new one. A new migration also changes the schema the baseline test compares, so that test is
  updated in the same commit, with the reason in its body.
- **Embedded.** `db::MIGRATOR` is `sqlx::migrate!("./migrations")`, applied by `db::migrate` at
  startup; there is no external migration CLI in production.
- **SQLite dialect:** no `ALTER COLUMN`; use the table-rebuild pattern when a column changes.
- **One connection** with Go's pragmas (`db::open`): a second connection or a pool size change is
  a decision, not a tuning.

## 2. Queries (`src/db/repo/`)

- One module per table (`agents.rs`, `services.rs`, …), each function named for what it does
  (`upsert_volume`, `get_agent_by_id`, `list_services`, `delete_service_by_id`).
- A query of one statement takes any executor (`impl SqliteExecutor`), so it runs on the pool or
  inside a caller's transaction. Statements that must commit together open their own transaction,
  or take the caller's connection when they run inside one.
- **Every stamp is a parameter**, never read from a clock in `db::repo`.
- A list of IDs is one parameter, a JSON array the statement reads with `json_each`
  (`repo::id_list`), so the statement stays compile-checked.
- Upserts follow the existing `INSERT … ON CONFLICT(pk) DO UPDATE SET col = excluded.col`
  pattern (see `repo/services.rs`).
- Runtime `sqlx::query` (unchecked) is for test seeds and schema introspection only.

## 3. The offline cache (`.sqlx/`)

- The macros check every statement against the committed `.sqlx/` cache (`SQLX_OFFLINE=true`),
  so a build needs no database.
- After adding or changing a query or a migration, run `make sqlx-prepare`: it migrates a scratch
  database from `migrations/` and rewrites `.sqlx/`. The `sqlx-prepare-check` hook
  (`scripts/sqlx-prepare.sh --check`) fails a stale cache.
- `.sqlx/` is generated: never hand-edit it.

## 4. Tests

- `db::testing::memory()` is a fresh, fully migrated in-memory database for every test that needs
  one; nothing written to it reaches any other.
- **A data migration is tested from the version before it:** `db::testing::at_version(n, seed)`
  migrates a fresh in-memory database up to `n` and runs the seed; the test then calls
  `db::migrate` and asserts on what the migration made of the seed.
- A handler test seeds rows with `api::testing::seed` rather than its own SQL helper
  (`rust-style-guide` §2).

---

## Checklist

- [ ] New migration `NNNN_*.sql`, the next number, forward only; committed migrations untouched
- [ ] A data migration has an `at_version` test
- [ ] Queries through `sqlx::query!`/`query_as!` in `db::repo`; no SQL strings in handlers or
      services
- [ ] `make sqlx-prepare` run, `.sqlx/` never hand-edited
- [ ] `make verify-rust` green; fix and re-run until it is
