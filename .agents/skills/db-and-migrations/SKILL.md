---
name: db-and-migrations
description: >
  Persistence workflow for runhold's goose migrations and sqlc queries on SQLite:
  migration naming and Up/Down rules, ASCII-only query files, regenerating
  internal/db/sqlcgen (never hand-edited), and dbtest helpers for tests. Use when
  adding or changing a table, column, migration, or query, or touching
  internal/db/migrations/, internal/db/queries/, or sqlc.yaml.
---

# DB & Migrations — runhold

SQLite (`modernc.org/sqlite`, CGO-free) + goose migrations + sqlc query layer.
No inline SQL strings in business logic — everything goes through `db.Queries`.

---

## 1. Migrations (`internal/db/migrations/`)

- Naming: zero-padded sequence prefix — `NNN_short_name.sql`, using the next number after the
  highest file in `internal/db/migrations/`.
- Every file: GPL header comment, then `-- +goose Up` and `-- +goose Down` sections.
  Down must actually revert.
- Embedded via `migrations/embed.go` (`embed.FS`); applied at startup by `db.Migrate`
  (`internal/db/migrate.go`). No external goose CLI in production.
- Never edit an already-committed migration — add a new one.
- SQLite dialect: no `ALTER COLUMN`; use table-rebuild pattern when changing columns.

## 2. Queries (`internal/db/queries/`)

- One `.sql` file per table (`services.sql`, `agents.sql`, …), sqlc annotations:
  `-- name: GetServiceByID :one`, `:many`, `:exec`.
- **ASCII only**, comments included. sqlc slices statements by byte offset, so a multi-byte
  character anywhere in the file silently truncates the tail of every statement after it
  (`ORDER BY x ASC` → `ORDER BY x AS`). The result compiles and fails at runtime.
- Upserts follow the existing `INSERT … ON CONFLICT(pk) DO UPDATE SET col = excluded.col`
  pattern (see `queries/services.sql`).
- Keep query naming consistent: `Upsert<X>`, `Get<X>ByID`, `List<X>s`, `Delete<X>`.

## 3. Regeneration

- `internal/db/sqlcgen/` is **generated** — never hand-edit (golangci excludes it).
- The `sqlc-generate` pre-commit hook regenerates on changes to `queries/`, `migrations/`,
  or `sqlc.yaml`; CI fails if committed output is stale. To run it by hand:
  `pre-commit run sqlc-generate --all-files` (the hook pins the sqlc version).
- sqlc reads the schema from the migration files — a new column needs a migration first,
  then query changes, then regen.

## 4. Tests

Unit tests that need a migrated database use `dbtest.Open(t)` / `dbtest.Queries(t)`
(`internal/db/dbtest`): migrations run once per test binary and each call deserializes a fresh
copy, which is far cheaper under `-race`. The `dbtest` schema-parity test fails the suite on a
broken migration.

Only a test *of* a migration opens and migrates its own database: a step-wise `TestMigrate_NNN_*`
test in `internal/db/` (`migrate_NNN_test.go`) that walks the goose provider with `UpTo` and
`Down` — copy `migrate_038_test.go`, which migrates to N-1, seeds rows, applies N, asserts,
then runs `Down`.

---

## 5. The Rust controller (`crates/runhold-controller`)

While the port runs, both controllers exist; the Go rules above stay for Go.

- **One baseline.** `crates/runhold-controller/migrations/0001_baseline.sql` is the schema Go's
  goose migrations build, generated from Go, never hand-edited. The test
  `the_baseline_builds_the_schema_go_migrations_build` compares it with
  `testenv/fixtures/db/schema.json`, which a Go run writes; a Go migration added during the port
  regenerates both (the M4 phase 2 commit body holds the generator). A database carrying
  `goose_db_version` is refused at startup (difference 11).
- **Forward only** (finding 12): a new migration is `NNNN_short_name.sql`, the next number, with
  no `.down.sql`. Never edit one already committed.
- **A data migration is tested from the version before it:** `db::testing::at_version(n, seed)`
  migrates a fresh in-memory database up to `n` and runs the seed, the test calls
  `db::migrate`, then asserts on what the migration made of the seed. `db::testing::memory()` is
  a fresh, fully migrated database for every other test.
- **Queries** are `sqlx::query!`/`query_as!`/`query_scalar!`, checked against the committed
  `.sqlx/` cache (`SQLX_OFFLINE=true`). After adding or changing a query or a migration, run
  `make sqlx-prepare`; the `sqlx-prepare-check` hook fails a stale cache. `.sqlx/` is never
  hand-edited. Runtime `sqlx::query` is for tests that introspect the schema.
- **One connection** with Go's pragmas (`db::open`): a second connection or a pool size change
  is a decision, not a tuning.

---

## Checklist

- [ ] New migration `NNN_*.sql` with working Up **and** Down; old migrations untouched
- [ ] Up and Down exercised by a step-wise `TestMigrate_NNN_*` test (`UpTo(N-1)` → `UpTo(N)` →
      `Down`)
- [ ] Queries via sqlc annotations; no SQL strings in handlers/services
- [ ] `sqlcgen/` regenerated (hook), never edited
- [ ] `make verify-go` green; fix and re-run until it is
- [ ] Rust: a forward-only migration, an `at_version` test for a data migration, `make sqlx-prepare`
      run, `make verify-rust` green
