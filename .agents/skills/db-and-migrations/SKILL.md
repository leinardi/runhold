---
name: db-and-migrations
description: >
  Runhold persistence workflow: goose migrations + sqlc queries on SQLite.
  Apply when touching internal/db/migrations/, internal/db/queries/, sqlc.yaml,
  or anything schema-related. Generated code in internal/db/sqlcgen/ is never hand-edited.
---

# DB & Migrations — runhold

SQLite (`modernc.org/sqlite`, CGO-free) + goose migrations + sqlc query layer.
No inline SQL strings in business logic — everything goes through `db.Queries`.

---

## 1. Migrations (`internal/db/migrations/`)

- Naming: zero-padded sequence prefix — `NNN_short_name.sql` (next after `012_…`).
- Every file: GPL header comment, then `-- +goose Up` and `-- +goose Down` sections.
  Down must actually revert.
- Embedded via `embed.go` (`embed.FS`); applied at startup by `db.Migrate`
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
  or `sqlc.yaml`; CI fails if committed output is stale. Manual:
  `go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.29.0 generate`.
- sqlc reads the schema from the migration files — a new column needs a migration first,
  then query changes, then regen.

## 4. Tests

In-memory pattern (see `newLiveServer` in `internal/server/agent_flow_test.go`):

```go
sqlDB, err := db.Open(ctx, ":memory:")
// …
err = db.Migrate(ctx, sqlDB)
queries := db.New(sqlDB)
```

Unit tests that only need a migrated database use `dbtest.Open(t)` / `dbtest.Queries(t)`
(`internal/db/dbtest`) instead: migrations run once per test binary and each call deserializes a
fresh copy, which is far cheaper under `-race`. Keep the explicit `db.Open` + `db.Migrate` pattern
only for tests that exercise migrations themselves (step-wise `UpTo`/`Down`, `TestMigrate_*`).
The `dbtest` schema-parity test still fails the suite on a broken migration.

---

## Checklist

- [ ] New migration `NNN_*.sql` with working Up **and** Down; old migrations untouched
- [ ] Queries via sqlc annotations; no SQL strings in handlers/services
- [ ] `sqlcgen/` regenerated (hook or manual), never edited
- [ ] `make go-test` green (in-memory migration tests cover the new schema)
