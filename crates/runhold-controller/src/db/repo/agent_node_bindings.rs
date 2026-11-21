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

//! The `agent_node_bindings` table (`internal/db/queries/agent_node_bindings.sql`,
//! `internal/db/queries_agent_node_bindings.go`): which Swarm node each agent runs on, with the
//! conflict refusal, the 30-minute offline handoff and `nodes.agent_id` kept in step, all in one
//! transaction (docs/features/data-model.md, Inventory completeness).

use jiff::Timestamp;
use sqlx::{SqliteConnection, SqliteExecutor, SqlitePool};

use super::agents::{self, AgentError};

#[cfg(test)]
mod tests;

/// Docker was unreachable when last reported; never read as a non-Swarm host.
pub const STATE_UNKNOWN: &str = "unknown";
/// A confirmed non-Swarm host.
pub const STATE_NON_SWARM: &str = "non_swarm";
/// Bound to the Swarm node the binding names.
pub const STATE_SWARM_NODE: &str = "swarm_node";

/// One agent's binding row (`db.AgentNodeBinding`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct AgentNodeBinding {
    /// The agent.
    pub agent_id: String,
    /// [`STATE_UNKNOWN`], [`STATE_NON_SWARM`] or [`STATE_SWARM_NODE`].
    pub state: String,
    /// The Swarm node, set exactly when the state is [`STATE_SWARM_NODE`].
    pub node_id: Option<String>,
    /// The hub session that reported it.
    pub session_id: String,
    /// When it was reported, RFC 3339 UTC.
    pub observed_at: String,
}

/// A binding to apply (`ApplyAgentNodeBindingParams`).
#[derive(Debug, Clone, Copy)]
pub struct ApplyBinding<'a> {
    /// The reporting agent.
    pub agent_id: &'a str,
    /// The agent's own report: one of the three states.
    pub state: &'a str,
    /// Empty unless the state is [`STATE_SWARM_NODE`].
    pub node_id: &'a str,
    /// The hub session that reported it.
    pub session_id: &'a str,
    /// When it was reported, RFC 3339 UTC.
    pub observed_at: &'a str,
    /// Consulted only for a Swarm claim on a node another agent holds: that incumbent is released
    /// when its `offline_since` is set and not after this cutoff. `None` (Go's zero time) refuses
    /// every competing claim.
    pub offline_handoff_cutoff: Option<Timestamp>,
}

/// What [`apply_agent_node_binding`] did (`ApplyAgentNodeBindingResult`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Applied {
    /// An `unknown` report left this agent's Swarm binding untouched: a transient "Docker
    /// unreachable" must not release a node.
    pub preserved: bool,
    /// The Swarm claim was refused because this agent holds the node and is not eligible for a
    /// handoff; this agent's own row was written `unknown` instead.
    pub refused_by_agent_id: Option<String>,
}

/// Why a binding could not be applied.
#[derive(Debug, thiserror::Error)]
pub enum BindingError {
    /// A node ID without the Swarm state, or the Swarm state without one: a programming error.
    #[error(
        "apply agent node binding {agent_id:?}: state {state:?} requires a non-empty node_id if \
         and only if it is \"swarm_node\""
    )]
    Invalid {
        /// The agent.
        agent_id: String,
        /// The state it named.
        state: String,
    },
    /// A statement failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// The incumbent agent's row could not be read.
    #[error("get incumbent agent: {0}")]
    Incumbent(#[from] AgentError),
    /// The incumbent's binding outlived its agent row.
    #[error("get incumbent agent {0:?}: no such agent")]
    MissingIncumbent(String),
}

/// The agent's own binding; `None` when it never reported one.
///
/// # Errors
///
/// When the query fails.
pub async fn get_agent_node_binding(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Option<AgentNodeBinding>, sqlx::Error> {
    sqlx::query_as!(
        AgentNodeBinding,
        r#"SELECT agent_id AS "agent_id!", state, node_id, session_id, observed_at
           FROM agent_node_bindings
           WHERE agent_id = ?"#,
        agent_id,
    )
    .fetch_optional(db)
    .await
}

/// Every binding, by agent (`ListAgentNodeBindings`), for the consumer projection's coverage:
/// each current member node is mapped to the agent expected to report its containers.
///
/// # Errors
///
/// When the query fails.
pub async fn list_agent_node_bindings(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<AgentNodeBinding>, sqlx::Error> {
    sqlx::query_as!(
        AgentNodeBinding,
        r#"SELECT agent_id AS "agent_id!", state, node_id, session_id, observed_at
           FROM agent_node_bindings
           ORDER BY agent_id ASC"#,
    )
    .fetch_all(db)
    .await
}

/// The current holder of `node_id`'s Swarm binding; `None` when no agent claims it.
///
/// # Errors
///
/// When the query fails.
pub async fn get_node_binding_owner(
    db: impl SqliteExecutor<'_>,
    node_id: &str,
) -> Result<Option<AgentNodeBinding>, sqlx::Error> {
    sqlx::query_as!(
        AgentNodeBinding,
        r#"SELECT agent_id AS "agent_id!", state, node_id, session_id, observed_at
           FROM agent_node_bindings
           WHERE node_id = ?"#,
        node_id,
    )
    .fetch_optional(db)
    .await
}

/// Resolves and applies `binding` in one transaction: an `unknown` report never downgrades this
/// agent's Swarm binding, a Swarm claim on a node another agent holds is refused unless that
/// incumbent has been offline since the cutoff (then it is released), and `nodes.agent_id`
/// follows. The pool's one connection holds the transaction throughout, so a concurrent claim on
/// the same node cannot interleave.
///
/// # Errors
///
/// [`BindingError`]; nothing is written then.
pub async fn apply_agent_node_binding(
    pool: &SqlitePool,
    binding: &ApplyBinding<'_>,
) -> Result<Applied, BindingError> {
    if (binding.state == STATE_SWARM_NODE) == binding.node_id.is_empty() {
        return Err(BindingError::Invalid {
            agent_id: binding.agent_id.to_owned(),
            state: binding.state.to_owned(),
        });
    }
    let mut tx = pool.begin().await?;
    let previous = get_agent_node_binding(&mut *tx, binding.agent_id)
        .await?
        .unwrap_or_default();
    if binding.state == STATE_UNKNOWN && previous.state == STATE_SWARM_NODE {
        return Ok(Applied {
            preserved: true,
            refused_by_agent_id: None,
        });
    }
    let (state, node_id, refused_by) = if binding.state == STATE_SWARM_NODE {
        resolve_claim(&mut tx, binding).await?
    } else {
        (binding.state, binding.node_id, None)
    };
    write_resolved(&mut tx, binding, state, node_id, &previous).await?;
    tx.commit().await?;
    Ok(Applied {
        preserved: false,
        refused_by_agent_id: refused_by,
    })
}

/// The conflict refusal and offline handoff of a Swarm claim (`resolveNodeBindingClaimLocked`):
/// the state and node to apply, and the incumbent when refused.
async fn resolve_claim<'a>(
    conn: &mut SqliteConnection,
    binding: &ApplyBinding<'a>,
) -> Result<(&'a str, &'a str, Option<String>), BindingError> {
    let owner = match get_node_binding_owner(&mut *conn, binding.node_id).await? {
        Some(owner) if owner.agent_id != binding.agent_id => owner,
        // Unclaimed, or already this agent's own claim.
        _ => return Ok((binding.state, binding.node_id, None)),
    };
    let incumbent = agents::get_agent_by_id(&mut *conn, &owner.agent_id)
        .await?
        .ok_or_else(|| BindingError::MissingIncumbent(owner.agent_id.clone()))?;
    let eligible = incumbent.status == "offline"
        && match (incumbent.offline_since, binding.offline_handoff_cutoff) {
            (Some(since), Some(cutoff)) => since <= cutoff,
            _ => false,
        };
    if !eligible {
        return Ok((STATE_UNKNOWN, "", Some(owner.agent_id)));
    }
    // node_id is UNIQUE, so the incumbent lets go before the claimant's upsert.
    upsert(
        &mut *conn,
        &owner.agent_id,
        STATE_UNKNOWN,
        None,
        &owner.session_id,
        binding.observed_at,
    )
    .await?;
    Ok((binding.state, binding.node_id, None))
}

/// Upserts this agent's resolved row and keeps `nodes.agent_id` in step: cleared on a node it is
/// giving up, set on the node it now holds (`writeResolvedNodeBinding`). A node with no row yet is
/// left alone; its upsert derives the column from this table.
async fn write_resolved(
    conn: &mut SqliteConnection,
    binding: &ApplyBinding<'_>,
    state: &str,
    node_id: &str,
    previous: &AgentNodeBinding,
) -> Result<(), BindingError> {
    let held = (state == STATE_SWARM_NODE).then_some(node_id);
    upsert(
        &mut *conn,
        binding.agent_id,
        state,
        held,
        binding.session_id,
        binding.observed_at,
    )
    .await?;
    if let Some(released) = previous.node_id.as_deref()
        && released != node_id
    {
        set_node_agent_id(&mut *conn, released, None).await?;
    }
    if let Some(claimed) = held {
        set_node_agent_id(&mut *conn, claimed, Some(binding.agent_id)).await?;
    }
    Ok(())
}

async fn upsert(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    state: &str,
    node_id: Option<&str>,
    session_id: &str,
    observed_at: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO agent_node_bindings (agent_id, state, node_id, session_id, observed_at)
         VALUES (?, ?, ?, ?, ?)
         ON CONFLICT(agent_id) DO UPDATE SET
             state       = excluded.state,
             node_id     = excluded.node_id,
             session_id  = excluded.session_id,
             observed_at = excluded.observed_at",
        agent_id,
        state,
        node_id,
        session_id,
        observed_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

async fn set_node_agent_id(
    db: impl SqliteExecutor<'_>,
    node_id: &str,
    agent_id: Option<&str>,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE nodes SET agent_id = ? WHERE node_id = ?",
        agent_id,
        node_id,
    )
    .execute(db)
    .await?;
    Ok(())
}
