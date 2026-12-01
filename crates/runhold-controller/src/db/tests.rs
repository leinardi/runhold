/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 *
 */

//! The database's open, pragmas and migrations, and the baseline against the schema Go's
//! migrations build (`testenv/fixtures/db/schema.json`).

use serde_json::{Map, Value, json};
use sqlx::sqlite::SqliteRow;
use sqlx::{Row, SqlitePool};

use super::testing::{at_version, memory};
use super::{DbError, MIGRATOR, migrate, open};

/// The fixture Go wrote from a database its goose migrations built (the commit body holds the
/// generator).
const GO_SCHEMA: &str = include_str!("../../../../testenv/fixtures/db/schema.json");

/// How a pragma column reads.
#[derive(Clone, Copy)]
enum Kind {
    Int,
    Text,
    NullableText,
}

/// Runs an introspection query and reads each row into a JSON object, column by column.
async fn rows(
    pool: &SqlitePool,
    sql: &'static str,
    argument: Option<&str>,
    columns: &[(&str, Kind)],
) -> Vec<Value> {
    let query = sqlx::query(sql);
    let query = match argument {
        Some(argument) => query.bind(argument.to_owned()),
        None => query,
    };
    let found: Vec<SqliteRow> = query.fetch_all(pool).await.expect(sql);
    found
        .iter()
        .map(|row| {
            let mut object = Map::new();
            for &(name, kind) in columns {
                let value = match kind {
                    Kind::Int => json!(row.try_get::<i64, _>(name).expect(name)),
                    Kind::Text => json!(row.try_get::<String, _>(name).expect(name)),
                    Kind::NullableText => {
                        json!(row.try_get::<Option<String>, _>(name).expect(name))
                    }
                };
                object.insert(name.to_owned(), value);
            }
            Value::Object(object)
        })
        .collect()
}

/// `text` with every run of whitespace made one space, as the fixture holds each statement.
fn collapse(text: &str) -> String {
    text.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// The schema as the Go generator describes it: every table's statement, columns, indexes and
/// foreign keys, and every index, trigger and view statement. sqlx's own table is left out, as
/// Go's goose table is.
async fn schema(pool: &SqlitePool) -> Value {
    let objects = rows(
        pool,
        "SELECT type, name, tbl_name, sql FROM sqlite_master
         WHERE name NOT LIKE 'sqlite_%' AND tbl_name <> '_sqlx_migrations' ORDER BY rowid",
        None,
        &[
            ("type", Kind::Text),
            ("name", Kind::Text),
            ("tbl_name", Kind::Text),
            ("sql", Kind::NullableText),
        ],
    )
    .await;
    let mut tables = Map::new();
    let mut named = [
        ("index", Map::new()),
        ("trigger", Map::new()),
        ("view", Map::new()),
    ];
    for object in &objects {
        let kind = object["type"].as_str().expect("type");
        let name = object["name"].as_str().expect("name");
        let Some(sql) = object["sql"].as_str() else {
            continue;
        };
        if kind == "table" {
            tables.insert(name.to_owned(), table(pool, name, sql).await);
        } else if let Some((_, map)) = named.iter_mut().find(|(each, _)| *each == kind) {
            map.insert(
                name.to_owned(),
                json!({ "table": object["tbl_name"], "sql": collapse(sql) }),
            );
        }
    }
    let [(_, indexes), (_, triggers), (_, views)] = named;
    json!({ "tables": tables, "indexes": indexes, "triggers": triggers, "views": views })
}

/// One table's statement, columns, indexes (by name) and foreign keys.
async fn table(pool: &SqlitePool, name: &str, sql: &str) -> Value {
    let columns = rows(
        pool,
        r#"SELECT cid, name, type, "notnull", dflt_value, pk, hidden FROM pragma_table_xinfo(?)"#,
        Some(name),
        &[
            ("cid", Kind::Int),
            ("name", Kind::Text),
            ("type", Kind::Text),
            ("notnull", Kind::Int),
            ("dflt_value", Kind::NullableText),
            ("pk", Kind::Int),
            ("hidden", Kind::Int),
        ],
    )
    .await;
    let mut indexes = rows(
        pool,
        r#"SELECT name, "unique", origin, partial FROM pragma_index_list(?)"#,
        Some(name),
        &[
            ("name", Kind::Text),
            ("unique", Kind::Int),
            ("origin", Kind::Text),
            ("partial", Kind::Int),
        ],
    )
    .await;
    for index in &mut indexes {
        let index_name = index["name"].as_str().expect("name").to_owned();
        let index_columns = rows(
            pool,
            r#"SELECT seqno, cid, name, "desc", coll, "key" FROM pragma_index_xinfo(?)"#,
            Some(&index_name),
            &[
                ("seqno", Kind::Int),
                ("cid", Kind::Int),
                ("name", Kind::NullableText),
                ("desc", Kind::Int),
                ("coll", Kind::NullableText),
                ("key", Kind::Int),
            ],
        )
        .await;
        index["columns"] = Value::Array(index_columns);
    }
    indexes.sort_by(|left, right| left["name"].as_str().cmp(&right["name"].as_str()));
    let foreign_keys = rows(
        pool,
        r#"SELECT id, seq, "table", "from", "to", on_update, on_delete, "match"
           FROM pragma_foreign_key_list(?)"#,
        Some(name),
        &[
            ("id", Kind::Int),
            ("seq", Kind::Int),
            ("table", Kind::Text),
            ("from", Kind::Text),
            ("to", Kind::NullableText),
            ("on_update", Kind::Text),
            ("on_delete", Kind::Text),
            ("match", Kind::Text),
        ],
    )
    .await;
    json!({
        "sql": collapse(sql),
        "columns": columns,
        "indexes": indexes,
        "foreign_keys": foreign_keys,
    })
}

/// The names of `pool`'s tables, sqlx's own and SQLite's left out.
async fn table_names(pool: &SqlitePool) -> Vec<String> {
    rows(
        pool,
        "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
         AND name <> '_sqlx_migrations' ORDER BY name",
        None,
        &[("name", Kind::Text)],
    )
    .await
    .into_iter()
    .map(|row| row["name"].as_str().expect("name").to_owned())
    .collect()
}

/// How many migrations sqlx has recorded as applied.
async fn applied(pool: &SqlitePool) -> i64 {
    sqlx::query_scalar("SELECT COUNT(*) FROM _sqlx_migrations")
        .fetch_one(pool)
        .await
        .expect("the migration table reads")
}

/// The baseline equivalence gate: the baseline builds, column by column, index by index and
/// statement by statement, the schema Go's 44 goose migrations build. Only the baseline: the
/// forward migrations after it are Runhold's own and are tested one by one.
/// Go: `TestOpen_MatchesAFreshMigration`, and every `TestMigrate_0NN_*` (test map).
#[tokio::test]
async fn the_baseline_builds_the_schema_go_migrations_build() {
    let want: Value = serde_json::from_str(GO_SCHEMA).expect("the fixture is JSON");
    let got = schema(&at_version(1, "").await).await;
    let want_tables: Vec<&String> = want["tables"].as_object().expect("tables").keys().collect();
    let got_tables: Vec<&String> = got["tables"].as_object().expect("tables").keys().collect();
    assert_eq!(got_tables, want_tables);
    for section in ["tables", "indexes", "triggers", "views"] {
        for (name, shape) in want[section].as_object().expect(section) {
            assert_eq!(got[section].get(name), Some(shape), "{section} {name}");
        }
    }
    assert_eq!(got, want);
}

/// Go: `TestOpen_ReturnsDB`; the file is created when missing.
#[tokio::test]
async fn open_returns_db() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let path = directory.path().join("runhold.db");
    let pool = open(&path).await.expect("the database opens");
    assert!(path.exists(), "{path:?} was not created");
    pool.close().await;
}

/// A directory that does not exist cannot hold the file, and the error names the path.
#[tokio::test]
async fn open_names_the_path_it_could_not_open() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let path = directory.path().join("missing").join("runhold.db");
    let error = open(&path).await.expect_err("the directory is missing");
    assert!(matches!(error, DbError::Open { .. }), "{error:?}");
    assert!(error.to_string().contains("missing/runhold.db"), "{error}");
}

/// Go: `TestOpen_KeepsConnectionPragmas`, on a file, where WAL applies too.
#[tokio::test]
async fn open_keeps_connection_pragmas() {
    let directory = tempfile::tempdir().expect("a temporary directory");
    let pool = open(&directory.path().join("runhold.db"))
        .await
        .expect("the database opens");
    for (pragma, want) in [
        ("PRAGMA foreign_keys", 1),
        ("PRAGMA busy_timeout", 5000),
        ("PRAGMA synchronous", 1),
        ("PRAGMA cache_size", -16384),
    ] {
        let got: i64 = sqlx::query_scalar(pragma)
            .fetch_one(&pool)
            .await
            .expect(pragma);
        assert_eq!(got, want, "{pragma}");
    }
    let journal: String = sqlx::query_scalar("PRAGMA journal_mode")
        .fetch_one(&pool)
        .await
        .expect("journal_mode");
    assert_eq!(journal, "wal");
    pool.close().await;
}

/// SQLite is compiled without allocation statistics (`.cargo/config.toml`): their global mutex is
/// taken by every allocation of every connection in the process.
#[tokio::test]
async fn sqlite_keeps_no_allocation_statistics() {
    let options: Vec<String> = sqlx::query_scalar("PRAGMA compile_options")
        .fetch_all(&memory().await)
        .await
        .expect("compile_options");
    assert!(
        options.contains(&"DEFAULT_MEMSTATUS=0".to_owned()),
        "{options:?}"
    );
}

/// Go: `TestOpen_EnforcesForeignKeys`
#[tokio::test]
async fn open_enforces_foreign_keys() {
    let pool = memory().await;
    sqlx::raw_sql(
        "CREATE TABLE fk_parent (id INTEGER PRIMARY KEY);
         CREATE TABLE fk_child (parent_id INTEGER NOT NULL REFERENCES fk_parent (id));",
    )
    .execute(&pool)
    .await
    .expect("the tables are created");
    let inserted = sqlx::raw_sql("INSERT INTO fk_child (parent_id) VALUES (42)")
        .execute(&pool)
        .await;
    assert!(
        inserted.is_err(),
        "a row referencing a missing parent was inserted"
    );
}

/// Go: `TestOpen_IsolatesEachDatabase`
#[tokio::test]
async fn memory_isolates_each_database() {
    let first = memory().await;
    let second = memory().await;
    sqlx::raw_sql("CREATE TABLE isolation_probe (id INTEGER PRIMARY KEY)")
        .execute(&first)
        .await
        .expect("the table is created");
    assert!(
        !table_names(&second)
            .await
            .contains(&"isolation_probe".to_owned())
    );
}

/// Go: `TestOpen_MigrateIsANoOp`
#[tokio::test]
async fn migrate_is_a_no_op_on_a_migrated_database() {
    let pool = memory().await;
    let before = applied(&pool).await;
    migrate(&pool).await.expect("the migrations apply again");
    assert_eq!(applied(&pool).await, before);
    assert_eq!(
        usize::try_from(before).expect("a count"),
        MIGRATOR.iter().count()
    );
}

/// Go: `TestMigrate_CreatesAuditEventsTable` and `TestMigrate_CreatesInventoryTables`
#[tokio::test]
async fn migrate_creates_the_audit_and_inventory_tables() {
    let tables = table_names(&memory().await).await;
    for name in [
        "audit_events",
        "services",
        "tasks",
        "containers",
        "networks",
        "volumes",
        "configs",
        "secrets",
    ] {
        assert!(tables.contains(&name.to_owned()), "{name} is missing");
    }
}

/// A database the Go controller migrated is refused, naming the fix, and left as it was
/// (difference 11).
#[tokio::test]
async fn a_database_the_go_controller_migrated_is_refused() {
    let pool = at_version(
        0,
        "CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY, version_id INTEGER NOT NULL,
         is_applied INTEGER NOT NULL, tstamp TIMESTAMP DEFAULT (datetime('now')));
         INSERT INTO goose_db_version (version_id, is_applied) VALUES (44, 1);",
    )
    .await;
    let error = migrate(&pool).await.expect_err("Go's database is refused");
    assert!(matches!(error, DbError::GoDatabase), "{error:?}");
    assert!(error.to_string().contains("fresh volume"), "{error}");
    assert_eq!(table_names(&pool).await, ["goose_db_version"]);
}

/// The pattern a data migration is tested with (decision 2), on the one migration there is: the
/// database stops at version 0, the seed goes in, and `migrate` applies the baseline on top of
/// it without disturbing it.
#[tokio::test]
async fn a_seed_before_a_migration_is_migrated_over() {
    let pool = at_version(
        0,
        "CREATE TABLE seed_probe (value TEXT NOT NULL);
         INSERT INTO seed_probe (value) VALUES ('kept');",
    )
    .await;
    assert!(
        table_names(&pool).await == ["seed_probe"],
        "the baseline ran early"
    );
    migrate(&pool)
        .await
        .expect("the baseline applies over the seed");
    assert_eq!(
        usize::try_from(applied(&pool).await).expect("a count"),
        MIGRATOR.iter().count()
    );
    let tables = table_names(&pool).await;
    assert!(tables.contains(&"agents".to_owned()), "{tables:?}");
    let kept: String = sqlx::query_scalar("SELECT value FROM seed_probe")
        .fetch_one(&pool)
        .await
        .expect("the seed reads");
    assert_eq!(kept, "kept");
}

/// The pattern a data migration after the baseline is tested with (decision 2): migrate to the
/// version before it, seed, migrate, assert. Here the seed sits at the baseline itself, so the
/// migrate after it must keep the row as written.
/// Go: `TestQueries_UsesAMigratedDatabase`, on the pattern's database.
#[tokio::test]
async fn a_seed_at_a_version_survives_the_migrations_after_it() {
    let pool = at_version(
        1,
        "INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
                             swarm_role, status, enrolled_at, display_name)
         VALUES ('agent-001', 'hash', 'worker-01', 'linux', 'amd64', '27.0.0',
                 'worker', 'offline', '2026-11-18T10:00:00Z', 'worker-01');",
    )
    .await;
    migrate(&pool)
        .await
        .expect("the migrations after the seed apply");
    let agent = sqlx::query!(
        "SELECT hostname, status, last_seen_at FROM agents WHERE agent_id = ?",
        "agent-001"
    )
    .fetch_one(&pool)
    .await
    .expect("the seeded agent reads");
    assert_eq!(agent.hostname, "worker-01");
    assert_eq!(agent.status, "offline");
    assert_eq!(agent.last_seen_at, None);
}
