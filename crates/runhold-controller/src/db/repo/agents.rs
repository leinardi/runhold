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

//! The `agents` table (`internal/db/queries/agents.sql`, `internal/db/queries_agents.go`): what
//! enrollment, the agent list, the hub's sessions and the startup liveness correction read and
//! write.

use std::collections::BTreeMap;

use jiff::Timestamp;
use sqlx::SqliteExecutor;

use crate::db::stamp::{self, StampError};

#[cfg(test)]
mod tests;

/// One enrolled agent (`db.Agent`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Agent {
    /// The ID enrollment issued.
    pub agent_id: String,
    /// The SHA-256 hex digest of the agent's token (difference 10), or the revocation sentinel.
    pub token_hash: String,
    /// The host's own name.
    pub hostname: String,
    /// What an operator calls the host; empty when nobody has named it.
    pub display_name: String,
    /// The host's OS.
    pub os: String,
    /// The host's architecture.
    pub arch: String,
    /// The Docker engine version.
    pub engine_version: String,
    /// `manager`, `worker` or `none`.
    pub swarm_role: String,
    /// `online`, `degraded` or `offline`.
    pub status: String,
    /// When the agent (re-)enrolled.
    pub enrolled_at: Timestamp,
    /// The last heartbeat.
    pub last_seen_at: Option<Timestamp>,
    /// The last Docker error the agent reported, redacted.
    pub last_error: Option<String>,
    /// The Swarm node the agent runs on; set only by [`list_agents`]'s join, as Go's list.
    pub node_id: Option<String>,
    /// Since when the agent has been continuously offline.
    pub offline_since: Option<Timestamp>,
    /// When an admin withdrew the agent's credential.
    pub revoked_at: Option<Timestamp>,
    /// The protocol version the agent's hello advertised; 0 before one.
    pub protocol_version: i64,
    /// The Compose CLI version of the current session's capability report; not read by the list.
    pub compose_cli_version: Option<String>,
    /// The current session's sanitized capability report.
    pub compose_capability: Option<String>,
    /// The session the capability report was made on.
    pub compose_capability_session: Option<String>,
    /// When the capability report arrived; not read by the list.
    pub compose_capability_at: Option<Timestamp>,
    /// The Runhold build the agent reported.
    pub agent_version: String,
}

/// Why an agent row could not be read.
#[derive(Debug, thiserror::Error)]
pub enum AgentError {
    /// The query failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] StampError),
}

/// A new agent row (`InsertAgentParams`).
#[derive(Debug, Clone, Copy)]
pub struct InsertAgent<'a> {
    /// The ID to issue.
    pub agent_id: &'a str,
    /// The token's digest.
    pub token_hash: &'a str,
    /// The host's own name; unique among agents.
    pub hostname: &'a str,
    /// The starting display name: enrollment passes the hostname.
    pub display_name: &'a str,
    /// The host's OS.
    pub os: &'a str,
    /// The host's architecture.
    pub arch: &'a str,
    /// The Docker engine version.
    pub engine_version: &'a str,
    /// `manager`, `worker` or `none`.
    pub swarm_role: &'a str,
    /// When the agent enrolled.
    pub enrolled_at: Timestamp,
}

/// Why [`insert_agent`] wrote nothing.
#[derive(Debug, thiserror::Error)]
pub enum InsertAgentError {
    /// Another agent row already has the hostname (`ErrAgentHostnameTaken`).
    #[error("insert agent {hostname:?}: agent hostname already enrolled: {source}")]
    HostnameTaken {
        /// The refused hostname.
        hostname: String,
        /// SQLite's unique-index refusal.
        #[source]
        source: sqlx::Error,
    },
    /// Any other failure.
    #[error("insert agent: {0}")]
    Query(#[source] sqlx::Error),
}

/// A revoked agent's re-enrollment (`ReenrollAgentParams`).
#[derive(Debug, Clone, Copy)]
pub struct ReenrollAgent<'a> {
    /// The revoked row's hostname.
    pub hostname: &'a str,
    /// The fresh token's digest.
    pub token_hash: &'a str,
    /// The host's OS.
    pub os: &'a str,
    /// The host's architecture.
    pub arch: &'a str,
    /// The Docker engine version.
    pub engine_version: &'a str,
    /// `manager`, `worker` or `none`.
    pub swarm_role: &'a str,
    /// When the agent re-enrolled.
    pub enrolled_at: Timestamp,
}

/// A capability report accepted for one session (`UpdateAgentComposeCapabilityParams`).
#[derive(Debug, Clone, Copy)]
pub struct ComposeCapabilityReport<'a> {
    /// The reporting agent.
    pub agent_id: &'a str,
    /// The hub session that reported it, which fences the row to one connection.
    pub session_id: &'a str,
    /// The sanitized report; host names, never a credential.
    pub capability_json: &'a str,
    /// The Compose CLI version.
    pub cli_version: &'a str,
    /// When it arrived.
    pub reported_at: Timestamp,
}

/// The engine metadata a hello refreshes (`UpdateAgentEngineInfoParams`).
#[derive(Debug, Clone, Copy)]
pub struct EngineInfo<'a> {
    /// The agent.
    pub agent_id: &'a str,
    /// The host's own name.
    pub hostname: &'a str,
    /// The host's OS.
    pub os: &'a str,
    /// The host's architecture.
    pub arch: &'a str,
    /// The Docker engine version.
    pub engine_version: &'a str,
    /// `manager`, `worker` or `none`.
    pub swarm_role: &'a str,
}

/// Writes a newly enrolled agent row, `offline`. A hostname already enrolled, by a concurrent
/// insert too, is [`InsertAgentError::HostnameTaken`] (the unique index on `agents.hostname`).
///
/// # Errors
///
/// [`InsertAgentError`].
pub async fn insert_agent(
    db: impl SqliteExecutor<'_>,
    agent: &InsertAgent<'_>,
) -> Result<(), InsertAgentError> {
    let enrolled_at = stamp::rfc3339(agent.enrolled_at);
    let inserted = sqlx::query!(
        "INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role,
                             status, enrolled_at, display_name)
         VALUES (?, ?, ?, ?, ?, ?, ?, 'offline', ?, ?)",
        agent.agent_id,
        agent.token_hash,
        agent.hostname,
        agent.os,
        agent.arch,
        agent.engine_version,
        agent.swarm_role,
        enrolled_at,
        agent.display_name,
    )
    .execute(db)
    .await;
    match inserted {
        Ok(_) => Ok(()),
        Err(source) if is_hostname_violation(&source) => Err(InsertAgentError::HostnameTaken {
            hostname: agent.hostname.to_owned(),
            source,
        }),
        Err(source) => Err(InsertAgentError::Query(source)),
    }
}

/// Go's `isUniqueViolation(err) && strings.Contains(err.Error(), "agents.hostname")`.
fn is_hostname_violation(error: &sqlx::Error) -> bool {
    error.as_database_error().is_some_and(|database| {
        database.is_unique_violation() && database.message().contains("agents.hostname")
    })
}

/// The agent with `agent_id`; `None` when there is none.
///
/// # Errors
///
/// [`AgentError`] when the query fails or a stored stamp does not parse.
pub async fn get_agent_by_id(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Option<Agent>, AgentError> {
    let row = sqlx::query!(
        r#"SELECT agent_id AS "agent_id!", token_hash, hostname, os, arch, engine_version,
                  swarm_role, status, enrolled_at, last_seen_at, last_error, offline_since,
                  protocol_version, compose_cli_version, compose_capability,
                  compose_capability_session, compose_capability_at, display_name, agent_version,
                  revoked_at
           FROM agents
           WHERE agent_id = ?"#,
        agent_id,
    )
    .fetch_optional(db)
    .await?;
    let Some(row) = row else {
        return Ok(None);
    };
    Ok(Some(Agent {
        agent_id: row.agent_id,
        token_hash: row.token_hash,
        hostname: row.hostname,
        display_name: row.display_name,
        os: row.os,
        arch: row.arch,
        engine_version: row.engine_version,
        swarm_role: row.swarm_role,
        status: row.status,
        enrolled_at: stamp::parse(&row.enrolled_at)?,
        last_seen_at: optional(row.last_seen_at.as_deref())?,
        last_error: row.last_error,
        node_id: None,
        offline_since: optional(row.offline_since.as_deref())?,
        revoked_at: optional(row.revoked_at.as_deref())?,
        protocol_version: row.protocol_version,
        compose_cli_version: row.compose_cli_version,
        compose_capability: row.compose_capability,
        compose_capability_session: row.compose_capability_session,
        compose_capability_at: optional(row.compose_capability_at.as_deref())?,
        agent_version: row.agent_version,
    }))
}

/// Every agent, newest enrollment first, with the Swarm node each runs on (Go's `ListAgents`
/// join). As in Go, the list does not read the capability's CLI version or arrival time.
///
/// # Errors
///
/// [`AgentError`] when the query fails or a stored stamp does not parse.
pub async fn list_agents(db: impl SqliteExecutor<'_>) -> Result<Vec<Agent>, AgentError> {
    let rows = sqlx::query!(
        r#"SELECT a.agent_id AS "agent_id!", a.token_hash, a.hostname, a.display_name, a.os,
                  a.arch, a.engine_version, a.swarm_role, a.status, a.enrolled_at,
                  a.last_seen_at, a.last_error, a.offline_since, a.protocol_version,
                  a.compose_capability, a.compose_capability_session, a.agent_version,
                  a.revoked_at, n.node_id AS "node_id?"
           FROM agents a
           LEFT JOIN nodes n ON n.agent_id = a.agent_id
           ORDER BY a.enrolled_at DESC"#,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(Agent {
                agent_id: row.agent_id,
                token_hash: row.token_hash,
                hostname: row.hostname,
                display_name: row.display_name,
                os: row.os,
                arch: row.arch,
                engine_version: row.engine_version,
                swarm_role: row.swarm_role,
                status: row.status,
                enrolled_at: stamp::parse(&row.enrolled_at)?,
                last_seen_at: optional(row.last_seen_at.as_deref())?,
                last_error: row.last_error,
                node_id: row.node_id,
                offline_since: optional(row.offline_since.as_deref())?,
                revoked_at: optional(row.revoked_at.as_deref())?,
                protocol_version: row.protocol_version,
                compose_cli_version: None,
                compose_capability: row.compose_capability,
                compose_capability_session: row.compose_capability_session,
                compose_capability_at: None,
                agent_version: row.agent_version,
            })
        })
        .collect()
}

/// An optional stored stamp; NULL stays `None` (`parseNullTime`).
fn optional(text: Option<&str>) -> Result<Option<Timestamp>, StampError> {
    text.map(stamp::parse).transpose()
}

/// Withdraws the agent's credential (`RevokeAgent`): `revoked_at` is stamped and the token hash
/// overwritten with a sentinel that is not a digest, so no token can verify against the row again
/// even where a reader forgot to check `revoked_at`. The row stays, for its history and audit
/// references. Guarded on not being revoked already, so `false` means nothing changed: a second
/// revoke, or no such agent.
///
/// # Errors
///
/// When the statement fails.
pub async fn revoke_agent(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    revoked_at: Timestamp,
) -> Result<bool, sqlx::Error> {
    let revoked_at = stamp::rfc3339(revoked_at);
    let changed = sqlx::query!(
        "UPDATE agents
         SET revoked_at = ?,
             token_hash = '!revoked'
         WHERE agent_id = ? AND revoked_at IS NULL",
        revoked_at,
        agent_id,
    )
    .execute(db)
    .await?
    .rows_affected();
    Ok(changed > 0)
}

/// How many live agents are in each status, keyed by that status (`CountAgentsByStatus`).
/// Revoked agents are not counted here at all: their status still reads `offline`, but they are
/// no longer part of the fleet an operator watches ([`count_revoked_agents`] counts them).
///
/// # Errors
///
/// When the statement fails.
pub async fn count_agents_by_status(
    db: impl SqliteExecutor<'_>,
) -> Result<BTreeMap<String, i64>, sqlx::Error> {
    let rows = sqlx::query!(
        r#"SELECT status, COUNT(*) AS "count!: i64"
           FROM agents
           WHERE revoked_at IS NULL
           GROUP BY status"#,
    )
    .fetch_all(db)
    .await?;
    Ok(rows
        .into_iter()
        .map(|row| (row.status, row.count))
        .collect())
}

/// How many enrolled rows have had their credential withdrawn (`CountRevokedAgents`): the fact
/// [`count_agents_by_status`] leaves out.
///
/// # Errors
///
/// When the statement fails.
pub async fn count_revoked_agents(db: impl SqliteExecutor<'_>) -> Result<i64, sqlx::Error> {
    sqlx::query_scalar!(
        r#"SELECT COUNT(*) AS "count!: i64" FROM agents WHERE revoked_at IS NOT NULL"#,
    )
    .fetch_one(db)
    .await
}

/// Gives the revoked agent enrolled under `agent.hostname` a fresh token and clears its
/// revocation, in one statement that matches only while the row is still revoked: of concurrent
/// re-enrollments exactly one gets the agent's ID back.
///
/// # Errors
///
/// When the statement fails. `Ok(None)` when no revoked row has that hostname.
pub async fn reenroll_revoked_agent(
    db: impl SqliteExecutor<'_>,
    agent: &ReenrollAgent<'_>,
) -> Result<Option<String>, sqlx::Error> {
    let enrolled_at = stamp::rfc3339(agent.enrolled_at);
    sqlx::query_scalar!(
        r#"UPDATE agents
           SET token_hash     = ?,
               os             = ?,
               arch           = ?,
               engine_version = ?,
               swarm_role     = ?,
               enrolled_at    = ?,
               status         = 'offline',
               last_error     = NULL,
               revoked_at     = NULL
           WHERE hostname = ? AND revoked_at IS NOT NULL
           RETURNING agent_id AS "agent_id!""#,
        agent.token_hash,
        agent.os,
        agent.arch,
        agent.engine_version,
        agent.swarm_role,
        enrolled_at,
        agent.hostname,
    )
    .fetch_optional(db)
    .await
}

/// Sets the agent's status and last error, and keeps `offline_since` in step: stamped once (a
/// second `offline` keeps the first stamp) when the status becomes `offline`, cleared otherwise.
/// An empty `last_error` clears the column.
///
/// # Errors
///
/// When the statement fails.
pub async fn update_agent_status(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    status: &str,
    last_error: &str,
    now: Timestamp,
) -> Result<(), sqlx::Error> {
    let last_error = (!last_error.is_empty()).then_some(last_error);
    let now = stamp::rfc3339(now);
    sqlx::query!(
        "UPDATE agents
         SET status = ?,
             last_error = ?,
             offline_since = CASE WHEN ? = 'offline' THEN COALESCE(offline_since, ?) ELSE NULL END
         WHERE agent_id = ?",
        status,
        last_error,
        status,
        now,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Sets the agent's last error alone, keeping its status: a refused hello's reason (M7 decision
/// 1), written once the refused socket has closed.
///
/// # Errors
///
/// When the statement fails.
pub async fn set_agent_last_error(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    last_error: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents SET last_error = ? WHERE agent_id = ?",
        last_error,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Refreshes the engine metadata of an enrolled agent, from a hello whose engine answered.
///
/// # Errors
///
/// When the statement fails.
pub async fn update_agent_engine_info(
    db: impl SqliteExecutor<'_>,
    info: &EngineInfo<'_>,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents SET hostname = ?, os = ?, arch = ?, engine_version = ?, swarm_role = ?
         WHERE agent_id = ?",
        info.hostname,
        info.os,
        info.arch,
        info.engine_version,
        info.swarm_role,
        info.agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Sets `last_seen_at`, from a heartbeat.
///
/// # Errors
///
/// When the statement fails.
pub async fn update_agent_last_seen(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    seen_at: Timestamp,
) -> Result<(), sqlx::Error> {
    let seen_at = stamp::rfc3339(seen_at);
    sqlx::query!(
        "UPDATE agents SET last_seen_at = ? WHERE agent_id = ?",
        seen_at,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Marks every agent not already durably offline as offline as of `now`, stamping
/// `offline_since` only where it is missing, and returns how many rows changed. Run once at
/// startup, before the listener accepts an agent: a controller that stopped without its
/// disconnect handlers leaves agents `online`, which the 30-minute binding handoff would read as
/// healthy forever.
///
/// # Errors
///
/// When the statement fails.
pub async fn reconcile_agent_liveness(
    db: impl SqliteExecutor<'_>,
    now: Timestamp,
) -> Result<u64, sqlx::Error> {
    let now = stamp::rfc3339(now);
    let done = sqlx::query!(
        "UPDATE agents
         SET status        = 'offline',
             offline_since = COALESCE(offline_since, ?)
         WHERE status <> 'offline' OR offline_since IS NULL",
        now,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Sets `offline_since` directly, past [`update_agent_status`]'s own stamping: a test seam for a
/// given continuous-offline duration (the 30-minute handoff), as Go's `SetAgentOfflineSince`.
///
/// # Errors
///
/// When the statement fails.
pub async fn set_agent_offline_since(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    offline_since: Timestamp,
) -> Result<(), sqlx::Error> {
    let offline_since = stamp::rfc3339(offline_since);
    sqlx::query!(
        "UPDATE agents SET offline_since = ? WHERE agent_id = ?",
        offline_since,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Names an agent nobody has named, from its hello's hostname; a name already set is kept.
///
/// # Errors
///
/// When the statement fails.
pub async fn set_agent_display_name_if_empty(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    display_name: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents SET display_name = ? WHERE agent_id = ? AND display_name = ''",
        display_name,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Records the protocol version the agent's hello advertised.
///
/// # Errors
///
/// When the statement fails.
pub async fn set_agent_protocol_version(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    version: i64,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents SET protocol_version = ? WHERE agent_id = ?",
        version,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Records the Runhold build the agent's hello reported; an empty one clears it.
///
/// # Errors
///
/// When the statement fails.
pub async fn set_agent_version(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    version: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents SET agent_version = ? WHERE agent_id = ?",
        version,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Records what the agent says it runs as, in its stored form
/// ([`runhold_protocol::selfid::SelfIdentity::to_column`]); `None` clears it to unknown. A
/// value equal to the stored one writes nothing, since every heartbeat repeats it.
///
/// # Errors
///
/// When the statement fails.
pub async fn set_agent_self_identity(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    self_identity: Option<&str>,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents SET self_identity = ? WHERE agent_id = ? AND self_identity IS NOT ?",
        self_identity,
        agent_id,
        self_identity,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// One enrolled agent's stored identity, for resolving Runhold's own services.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AgentSelfIdentity {
    /// The agent.
    pub agent_id: String,
    /// Its status: `online`, `degraded` or `offline`.
    pub status: String,
    /// What it last said it runs as, in its stored form; `None` is unknown.
    pub self_identity: Option<String>,
}

/// Every agent that is not revoked, with its stored identity, by agent ID.
///
/// # Errors
///
/// When the query fails.
pub async fn list_agent_self_identities(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<AgentSelfIdentity>, sqlx::Error> {
    sqlx::query_as!(
        AgentSelfIdentity,
        r#"SELECT agent_id AS "agent_id!", status, self_identity FROM agents
         WHERE revoked_at IS NULL ORDER BY agent_id"#
    )
    .fetch_all(db)
    .await
}

/// Drops the capability a previous session reported, on every connect and disconnect.
///
/// # Errors
///
/// When the statement fails.
pub async fn clear_agent_compose_capability(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE agents
         SET compose_capability         = NULL,
             compose_capability_session = NULL,
             compose_capability_at      = NULL,
             compose_cli_version        = NULL
         WHERE agent_id = ?",
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Accepts one capability report, stamped with the session that sent it.
///
/// # Errors
///
/// When the statement fails.
pub async fn update_agent_compose_capability(
    db: impl SqliteExecutor<'_>,
    report: &ComposeCapabilityReport<'_>,
) -> Result<(), sqlx::Error> {
    let reported_at = stamp::rfc3339(report.reported_at);
    sqlx::query!(
        "UPDATE agents
         SET compose_capability         = ?,
             compose_capability_session = ?,
             compose_capability_at      = ?,
             compose_cli_version        = ?
         WHERE agent_id = ?",
        report.capability_json,
        report.session_id,
        reported_at,
        report.cli_version,
        report.agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}
