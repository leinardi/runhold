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
 */

package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// ErrNoBinding is returned by GetAgentNodeBinding/GetNodeBindingOwner when no matching row exists
// — a normal, expected outcome (an agent that has never reported, or a node no agent has ever
// claimed), not a fault.
var ErrNoBinding = errors.New("no agent_node_bindings row")

// agent_node_bindings.state values — see migration 029's CHECK constraint.
const (
	// AgentNodeBindingStateUnknown means Docker was unreachable when last reported. Never
	// conflated with AgentNodeBindingStateNonSwarm.
	AgentNodeBindingStateUnknown = "unknown"
	// AgentNodeBindingStateNonSwarm means a confirmed non-Swarm host.
	AgentNodeBindingStateNonSwarm = "non_swarm"
	// AgentNodeBindingStateSwarmNode means the agent is bound to the Swarm node named by NodeID.
	AgentNodeBindingStateSwarmNode = "swarm_node"
)

// ListAgentNodeBindings returns every binding row, ordered by agent_id.
//
// The consumer projection reads the whole set once: it has to map each current Swarm member node to
// the agent expected to report that node's containers, and equally to notice a member node that no
// agent claims — an uncovered hole, which is not the same as a node whose agent reported nothing.
func (qrs *Queries) ListAgentNodeBindings(ctx context.Context) ([]AgentNodeBinding, error) {
	rows, err := qrs.generated.ListAgentNodeBindings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agent node bindings: %w", err)
	}

	bindings := make([]AgentNodeBinding, 0, len(rows))
	for idx := range rows {
		bindings = append(bindings, agentNodeBindingFromRow(&rows[idx]))
	}

	return bindings, nil
}

// GetAgentNodeBinding returns agentID's own binding row, or ErrNoBinding if it has never reported
// one (see internal/transport/hub/node_binding.go).
func (qrs *Queries) GetAgentNodeBinding(
	ctx context.Context,
	agentID string,
) (AgentNodeBinding, error) {
	row, err := qrs.generated.GetAgentNodeBinding(ctx, agentID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AgentNodeBinding{}, ErrNoBinding
		}

		return AgentNodeBinding{}, fmt.Errorf("get agent node binding %q: %w", agentID, err)
	}

	return agentNodeBindingFromRow(&row), nil
}

// GetNodeBindingOwner returns the current holder (if any) of nodeID's swarm_node binding, or
// ErrNoBinding if no agent currently claims it.
func (qrs *Queries) GetNodeBindingOwner(
	ctx context.Context,
	nodeID string,
) (AgentNodeBinding, error) {
	row, err := qrs.generated.GetNodeBindingOwner(ctx, sql.NullString{String: nodeID, Valid: true})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AgentNodeBinding{}, ErrNoBinding
		}

		return AgentNodeBinding{}, fmt.Errorf("get node binding owner %q: %w", nodeID, err)
	}

	return agentNodeBindingFromRow(&row), nil
}

// ApplyAgentNodeBindingParams holds the parameters for ApplyAgentNodeBinding.
type ApplyAgentNodeBindingParams struct {
	AgentID    string
	State      string // AgentNodeBindingState{Unknown,NonSwarm,SwarmNode} — the agent's own self-report
	NodeID     string // "" unless State == AgentNodeBindingStateSwarmNode
	SessionID  string
	ObservedAt string // RFC 3339 UTC

	// OfflineHandoffCutoff is only consulted when State is AgentNodeBindingStateSwarmNode and
	// NodeID is already bound to a different agent: that incumbent's binding is released (and
	// this claim proceeds) only if the incumbent's persisted offline_since is non-NULL and at or
	// before this cutoff. The zero value refuses every competing claim unconditionally (no
	// handoff possible).
	OfflineHandoffCutoff time.Time
}

// ApplyAgentNodeBindingResult reports what ApplyAgentNodeBinding actually did, since the request
// is not always applied verbatim.
type ApplyAgentNodeBindingResult struct {
	// Preserved is true when an existing AgentNodeBindingStateSwarmNode binding for this same
	// agent was left completely untouched because the request was AgentNodeBindingStateUnknown —
	// a transient "Docker unreachable" self-report must not downgrade (and thereby release) a
	// binding this agent already holds; only a stronger, definitive claim (this agent's own
	// AgentNodeBindingStateNonSwarm, or a competing agent's eligible handoff claim) may do that.
	Preserved bool
	// RefusedByAgentID is set when the request was AgentNodeBindingStateSwarmNode but NodeID was
	// already bound to a different, still-ineligible-for-handoff agent: the request was not
	// applied, and this agent's own row was written AgentNodeBindingStateUnknown instead.
	RefusedByAgentID string
}

// ApplyAgentNodeBinding resolves and applies params as a single agent_node_bindings write, all
// within one transaction: preserving an existing binding against a transient "unknown" self-report
// (see ApplyAgentNodeBindingResult.Preserved), the conflict-refusal and offline-handoff decision
// for a "swarm_node" claim (see ApplyAgentNodeBindingResult.RefusedByAgentID), and synchronizing
// nodes.agent_id to match — all in the same transaction, so a concurrent claim on the same node_id
// can never observe (or leave behind) a half-applied state: the lookup, eligibility check,
// incumbent release, and claimant write cannot interleave with a second call for the same node_id,
// since SQLite is configured single-connection (db.Open: maxOpenConns=1) and this method holds that
// connection's one transaction for its entire duration.
//
// docs/features/data-model.md "Inventory completeness" is the full specification this implements.
func (qrs *Queries) ApplyAgentNodeBinding(
	ctx context.Context,
	params *ApplyAgentNodeBindingParams,
) (ApplyAgentNodeBindingResult, error) {
	if (params.State == AgentNodeBindingStateSwarmNode) != (params.NodeID != "") {
		return ApplyAgentNodeBindingResult{}, fmt.Errorf( //nolint:err113 // programming error
			"apply agent node binding %q: state %q requires a non-empty node_id if and only if it is %q",
			params.AgentID,
			params.State,
			AgentNodeBindingStateSwarmNode,
		)
	}

	bindTx, qtx, err := qrs.BeginTx(ctx)
	if err != nil {
		return ApplyAgentNodeBindingResult{}, fmt.Errorf(
			"begin agent node binding transaction: %w",
			err,
		)
	}
	defer func() { _ = bindTx.Rollback() }() // no-op once Commit has succeeded

	previous, err := qtx.GetAgentNodeBinding(ctx, params.AgentID)
	if err != nil && !errors.Is(err, ErrNoBinding) {
		return ApplyAgentNodeBindingResult{}, err
	}

	// A transient "Docker unreachable" self-report must never downgrade a binding this agent
	// already holds — see ApplyAgentNodeBindingResult.Preserved's doc. Only this agent's own
	// definitive non_swarm report, or a competing agent's eligible handoff claim below, may
	// release it.
	if params.State == AgentNodeBindingStateUnknown &&
		previous.State == AgentNodeBindingStateSwarmNode {
		return ApplyAgentNodeBindingResult{Preserved: true}, nil
	}

	state, nodeID := params.State, params.NodeID

	var refusedBy string

	if state == AgentNodeBindingStateSwarmNode {
		state, nodeID, refusedBy, err = qtx.resolveNodeBindingClaimLocked(ctx, params)
		if err != nil {
			return ApplyAgentNodeBindingResult{}, err
		}
	}

	err = qtx.writeResolvedNodeBinding(ctx, bindTx, params, state, nodeID, &previous)
	if err != nil {
		return ApplyAgentNodeBindingResult{}, err
	}

	err = bindTx.Commit()
	if err != nil {
		return ApplyAgentNodeBindingResult{}, fmt.Errorf("commit agent node binding: %w", err)
	}

	return ApplyAgentNodeBindingResult{RefusedByAgentID: refusedBy}, nil
}

// writeResolvedNodeBinding upserts params.AgentID's binding row as (state, nodeID) — already
// resolved by the caller — and synchronizes nodes.agent_id: clearing it for a node this agent is
// giving up (previous.NodeID, if different from nodeID) and setting it for a node newly claimed
// (nodeID, when state is "swarm_node"). Called from within ApplyAgentNodeBinding's transaction.
func (qtx *Queries) writeResolvedNodeBinding(
	ctx context.Context,
	bindTx *sql.Tx,
	params *ApplyAgentNodeBindingParams,
	state, nodeID string,
	previous *AgentNodeBinding,
) error {
	nullNodeID := sql.NullString{}
	if state == AgentNodeBindingStateSwarmNode {
		nullNodeID = sql.NullString{String: nodeID, Valid: true}
	}

	err := qtx.generated.UpsertAgentNodeBinding(ctx, sqlcgen.UpsertAgentNodeBindingParams{
		AgentID:    params.AgentID,
		State:      state,
		NodeID:     nullNodeID,
		SessionID:  params.SessionID,
		ObservedAt: params.ObservedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert agent node binding %q: %w", params.AgentID, err)
	}

	if previous.NodeID.Valid && previous.NodeID.String != nodeID {
		err = setNodeAgentID(ctx, bindTx, previous.NodeID.String, sql.NullString{})
		if err != nil {
			return fmt.Errorf("clear released node agent_id: %w", err)
		}
	}

	if state == AgentNodeBindingStateSwarmNode {
		err = setNodeAgentID(
			ctx,
			bindTx,
			nodeID,
			sql.NullString{String: params.AgentID, Valid: true},
		)
		if err != nil {
			return fmt.Errorf("sync claimed node agent_id: %w", err)
		}
	}

	return nil
}

// resolveNodeBindingClaimLocked implements the conflict-refusal and offline-handoff decision for a
// "swarm_node" claim, called (via qtx, the transaction-bound Queries) from inside
// ApplyAgentNodeBinding's single transaction — see its doc for why this must stay atomic with the
// lookup and the eventual write. Returns the state/nodeID to actually apply (params' own, unless
// refused) and, if refused, the incumbent's agent_id.
func (qtx *Queries) resolveNodeBindingClaimLocked(
	ctx context.Context,
	params *ApplyAgentNodeBindingParams,
) (state, nodeID, refusedBy string, err error) {
	owner, err := qtx.GetNodeBindingOwner(ctx, params.NodeID)

	switch {
	case err != nil && !errors.Is(err, ErrNoBinding):
		return "", "", "", fmt.Errorf("get node binding owner %q: %w", params.NodeID, err)
	case err != nil, owner.AgentID == params.AgentID:
		// ErrNoBinding (unclaimed) or already this agent's own claim: nothing to resolve.
		return params.State, params.NodeID, "", nil //nolint:nilerr // ErrNoBinding is expected, not a fault
	}

	incumbent, err := qtx.GetAgentByID(ctx, owner.AgentID)
	if err != nil {
		return "", "", "", fmt.Errorf("get incumbent agent %q: %w", owner.AgentID, err)
	}

	eligible := incumbent.Status == "offline" &&
		incumbent.OfflineSince.Valid &&
		!params.OfflineHandoffCutoff.IsZero() &&
		!incumbent.OfflineSince.Time.After(params.OfflineHandoffCutoff)

	if !eligible {
		return AgentNodeBindingStateUnknown, "", owner.AgentID, nil
	}

	// Handoff granted: release the incumbent's binding within this same transaction — node_id is
	// UNIQUE, so the claimant's upsert below (still inside this one transaction) would otherwise
	// violate that constraint while the incumbent's row still holds it.
	releaseErr := qtx.generated.UpsertAgentNodeBinding(ctx, sqlcgen.UpsertAgentNodeBindingParams{
		AgentID:    owner.AgentID,
		State:      AgentNodeBindingStateUnknown,
		SessionID:  owner.SessionID,
		ObservedAt: params.ObservedAt,
	})
	if releaseErr != nil {
		return "", "", "", fmt.Errorf(
			"release incumbent node binding %q: %w",
			owner.AgentID,
			releaseErr,
		)
	}

	return params.State, params.NodeID, "", nil
}

// setNodeAgentID runs on bindTx, not the shared *sql.DB: SQLite is configured single-connection
// (db.Open: maxOpenConns=1), so issuing this through the pool while bindTx already holds the one
// available connection would deadlock — the pool call blocks waiting for a connection bindTx is
// holding, and bindTx never commits because it's waiting on this call to return. It is a no-op
// when no nodes row exists yet for nodeID — the leader has not yet reported it. hub.upsertNode
// derives agent_id from this table inside the upsert statement itself (see queries/nodes.sql's
// UpsertNode), so a node discovered after its binding already existed still ends up with the right
// agent_id once the leader's next snapshot lands.
func setNodeAgentID(
	ctx context.Context,
	bindTx *sql.Tx,
	nodeID string,
	agentID sql.NullString,
) error {
	_, err := bindTx.ExecContext(
		ctx,
		"UPDATE nodes SET agent_id = ? WHERE node_id = ?",
		agentID,
		nodeID,
	)
	if err != nil {
		return fmt.Errorf("set node %q agent_id: %w", nodeID, err)
	}

	return nil
}

func agentNodeBindingFromRow(row *sqlcgen.AgentNodeBinding) AgentNodeBinding {
	return AgentNodeBinding{
		AgentID:    row.AgentID,
		State:      row.State,
		NodeID:     row.NodeID,
		SessionID:  row.SessionID,
		ObservedAt: row.ObservedAt,
	}
}
