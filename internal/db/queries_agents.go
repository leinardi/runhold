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
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// InsertAgentParams holds the parameters for InsertAgent.
type InsertAgentParams struct {
	AgentID   string
	TokenHash string
	Hostname  string
	// DisplayName is what the agent is called in the console. Enrollment passes the hostname: an
	// agent nobody has named is shown by the name its host answers to.
	DisplayName   string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
	EnrolledAt    time.Time
}

// ErrAgentHostnameTaken is returned by InsertAgent when another agent row already has the hostname.
var ErrAgentHostnameTaken = errors.New("agent hostname already enrolled")

// InsertAgent writes a newly enrolled agent row. A hostname that is already enrolled — including by
// an insert that won a concurrent race — fails with ErrAgentHostnameTaken (migration 041's unique
// index).
func (qrs *Queries) InsertAgent(ctx context.Context, params *InsertAgentParams) error {
	err := qrs.generated.InsertAgent(ctx, sqlcgen.InsertAgentParams{
		AgentID:       params.AgentID,
		TokenHash:     params.TokenHash,
		Hostname:      params.Hostname,
		DisplayName:   params.DisplayName,
		Os:            params.OS,
		Arch:          params.Arch,
		EngineVersion: params.EngineVersion,
		SwarmRole:     params.SwarmRole,
		EnrolledAt:    params.EnrolledAt.UTC().Format(time.RFC3339),
	})
	if isUniqueViolation(err) && strings.Contains(err.Error(), "agents.hostname") {
		return fmt.Errorf("insert agent %q: %w: %w", params.Hostname, ErrAgentHostnameTaken, err)
	}

	if err != nil {
		return fmt.Errorf("insert agent: %w", err)
	}

	return nil
}

// GetAgentByHostname returns the agent with the given hostname, or sql.ErrNoRows if not found.
func (qrs *Queries) GetAgentByHostname(ctx context.Context, hostname string) (*Agent, error) {
	// The full column set, because the row is handed to the shared agentFromRow: selecting less
	// would return an Agent that silently reports protocol version 0 and no capability whatever the
	// stored row says.
	const query = `SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role,
	status, last_error, enrolled_at, last_seen_at, offline_since, protocol_version,
	compose_cli_version, compose_capability, compose_capability_session, compose_capability_at,
	display_name, agent_version, revoked_at
	FROM agents WHERE hostname = ? LIMIT 1`

	row := qrs.raw().QueryRowContext(ctx, query, hostname)

	var gen sqlcgen.Agent

	err := row.Scan(
		&gen.AgentID, &gen.TokenHash, &gen.Hostname, &gen.Os, &gen.Arch,
		&gen.EngineVersion, &gen.SwarmRole, &gen.Status, &gen.LastError,
		&gen.EnrolledAt, &gen.LastSeenAt, &gen.OfflineSince, &gen.ProtocolVersion,
		&gen.ComposeCliVersion, &gen.ComposeCapability, &gen.ComposeCapabilitySession,
		&gen.ComposeCapabilityAt, &gen.DisplayName, &gen.AgentVersion, &gen.RevokedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get agent by hostname %q: %w", hostname, err)
	}

	agent, err := agentFromRow(&gen)
	if err != nil {
		return nil, fmt.Errorf("convert agent %q: %w", hostname, err)
	}

	return &agent, nil
}

// GetAgentByID returns the agent with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetAgentByID(ctx context.Context, agentID string) (*Agent, error) {
	row, err := qrs.generated.GetAgentByID(ctx, agentID)
	if err != nil {
		return nil, fmt.Errorf("get agent %q: %w", agentID, err)
	}

	agent, err := agentFromRow(&row)
	if err != nil {
		return nil, fmt.Errorf("convert agent %q: %w", agentID, err)
	}

	return &agent, nil
}

// ReenrollAgentParams holds the parameters for ReenrollRevokedAgent.
type ReenrollAgentParams struct {
	Hostname      string
	TokenHash     string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
	EnrolledAt    time.Time
}

// UpdateAgentStatusParams holds the parameters for UpdateAgentStatus.
type UpdateAgentStatusParams struct {
	AgentID   string
	Status    string
	LastError string // empty string clears last_error in the DB
}

// UpdateAgentStatus sets the status and last_error columns for the given agent, and manages
// offline_since to match: stamped (once, via COALESCE — a second "offline" write while already
// offline must not reset the clock) whenever status becomes "offline", cleared for every other
// status ("online", "degraded"). See migration 029 for why offline_since exists — the 30-minute
// conflict-quarantine handoff check (internal/transport/hub.incumbentOfflineLongEnough) needs the
// real continuous-offline duration, not last_seen_at (merely the last successful heartbeat) as a
// proxy for it.
func (qrs *Queries) UpdateAgentStatus(ctx context.Context, params UpdateAgentStatusParams) error {
	const updateStatusQuery = `
		UPDATE agents
		SET status = ?,
		    last_error = ?,
		    offline_since = CASE WHEN ? = 'offline' THEN COALESCE(offline_since, ?) ELSE NULL END
		WHERE agent_id = ?`

	var lastErr sql.NullString
	if params.LastError != "" {
		lastErr = sql.NullString{String: params.LastError, Valid: true}
	}

	now := time.Now().UTC().Format(time.RFC3339)

	_, err := qrs.raw().ExecContext(
		ctx, updateStatusQuery, params.Status, lastErr, params.Status, now, params.AgentID,
	)
	if err != nil {
		return fmt.Errorf("update agent status %q: %w", params.AgentID, err)
	}

	return nil
}

// UpdateAgentEngineInfoParams holds the parameters for UpdateAgentEngineInfo.
type UpdateAgentEngineInfoParams struct {
	AgentID       string
	Hostname      string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
}

// UpdateAgentEngineInfo refreshes the engine metadata for an enrolled agent.
// Called when the hub receives a hello with DockerAvailable=true.
func (qrs *Queries) UpdateAgentEngineInfo(
	ctx context.Context,
	params *UpdateAgentEngineInfoParams,
) error {
	const query = `UPDATE agents SET hostname = ?, os = ?, arch = ?, engine_version = ?, swarm_role = ? WHERE agent_id = ?`

	_, err := qrs.raw().ExecContext(ctx, query,
		params.Hostname, params.OS, params.Arch, params.EngineVersion, params.SwarmRole,
		params.AgentID,
	)
	if err != nil {
		return fmt.Errorf("update agent engine info %q: %w", params.AgentID, err)
	}

	return nil
}

// UpdateAgentLastSeenParams holds the parameters for UpdateAgentLastSeen.
type UpdateAgentLastSeenParams struct {
	AgentID    string
	LastSeenAt time.Time
}

// UpdateAgentLastSeen sets the last_seen_at timestamp for the given agent.
func (qrs *Queries) UpdateAgentLastSeen(
	ctx context.Context,
	params UpdateAgentLastSeenParams,
) error {
	err := qrs.generated.UpdateAgentLastSeen(ctx, sqlcgen.UpdateAgentLastSeenParams{
		LastSeenAt: sql.NullString{
			String: params.LastSeenAt.UTC().Format(time.RFC3339),
			Valid:  true,
		},
		AgentID: params.AgentID,
	})
	if err != nil {
		return fmt.Errorf("update agent last_seen_at %q: %w", params.AgentID, err)
	}

	return nil
}

// ReconcileAgentLiveness marks every agent that is not already durably offline as offline as of
// now, stamping offline_since only where it is missing, and returns how many rows it changed. It
// must run once at controller startup, before the HTTP listener accepts any agent connection —
// see queries/agents.sql's ReconcileAgentLiveness for the full rationale, and
// internal/server.Server.ReconcileAgentLiveness for the call site.
//
// Without it, agents.status is only ever corrected by a live session transition: a controller that
// dies without running its disconnect handlers leaves every then-connected agent recorded as
// "online" with a NULL offline_since, which the 30-minute binding handoff reads as "the incumbent
// is healthy" forever — so a node whose agent host is permanently gone could never be re-claimed.
func (qrs *Queries) ReconcileAgentLiveness(ctx context.Context, now time.Time) (int64, error) {
	rows, err := qrs.generated.ReconcileAgentLiveness(ctx, sql.NullString{
		String: now.UTC().Format(time.RFC3339),
		Valid:  true,
	})
	if err != nil {
		return 0, fmt.Errorf("reconcile agent liveness: %w", err)
	}

	return rows, nil
}

// SetAgentOfflineSince directly sets an agent's offline_since column, bypassing UpdateAgentStatus's
// own now-or-NULL stamping. UpdateAgentStatus is the only production writer of this column; this
// exists for tests that need to simulate a specific continuous-offline duration (for the 30-minute
// conflict-quarantine handoff check) without waiting for real time to pass.
func (qrs *Queries) SetAgentOfflineSince(
	ctx context.Context,
	agentID string,
	offlineSince time.Time,
) error {
	_, err := qrs.raw().ExecContext(ctx,
		"UPDATE agents SET offline_since = ? WHERE agent_id = ?",
		offlineSince.UTC().Format(time.RFC3339), agentID,
	)
	if err != nil {
		return fmt.Errorf("set agent %q offline_since: %w", agentID, err)
	}

	return nil
}

// ListAgents returns all agents ordered by enrolled_at DESC.
func (qrs *Queries) ListAgents(ctx context.Context) ([]Agent, error) {
	const query = `
		SELECT a.agent_id, a.token_hash, a.hostname, a.display_name, a.os, a.arch,
		       a.engine_version, a.swarm_role, a.status, a.enrolled_at, a.last_seen_at,
		       a.last_error, a.offline_since, a.protocol_version, a.compose_capability,
		       a.compose_capability_session, a.agent_version, a.revoked_at, n.node_id
		FROM agents a
		LEFT JOIN nodes n ON n.agent_id = a.agent_id
		ORDER BY a.enrolled_at DESC`

	rows, err := qrs.raw().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	defer rows.Close()

	var agents []Agent

	for rows.Next() {
		agent, scanErr := agentFromJoinRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("convert agent row: %w", scanErr)
		}

		agents = append(agents, agent)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate agent rows: %w", err)
	}

	return agents, nil
}

// SetAgentDisplayNameIfEmpty names an agent that has never been named.
//
// Guarded on empty rather than written on every hello: display_name is the operator's answer to
// what this host is called, and a hello arriving after a rename must not overwrite it with the
// machine's own idea. There is no endpoint to set it to anything else yet — see data-model.md.
func (qrs *Queries) SetAgentDisplayNameIfEmpty(
	ctx context.Context,
	agentID, displayName string,
) error {
	err := qrs.generated.SetAgentDisplayNameIfEmpty(ctx, sqlcgen.SetAgentDisplayNameIfEmptyParams{
		DisplayName: displayName,
		AgentID:     agentID,
	})
	if err != nil {
		return fmt.Errorf("set agent display name %q: %w", agentID, err)
	}

	return nil
}

// SetAgentProtocolVersion records what the agent advertises about itself.
func (qrs *Queries) SetAgentProtocolVersion(
	ctx context.Context,
	agentID string,
	version int,
) error {
	err := qrs.generated.SetAgentProtocolVersion(ctx, sqlcgen.SetAgentProtocolVersionParams{
		AgentID:         agentID,
		ProtocolVersion: int64(version),
	})
	if err != nil {
		return fmt.Errorf("set agent protocol version: %w", err)
	}

	return nil
}

// SetAgentVersion records the Runhold build the agent reported in its hello. An empty version is
// written too: it clears what an earlier build said.
func (qrs *Queries) SetAgentVersion(ctx context.Context, agentID, version string) error {
	err := qrs.generated.SetAgentVersion(ctx, sqlcgen.SetAgentVersionParams{
		AgentVersion: version,
		AgentID:      agentID,
	})
	if err != nil {
		return fmt.Errorf("set agent version: %w", err)
	}

	return nil
}

// ClearAgentComposeCapability drops any capability reported by a previous session.
func (qrs *Queries) ClearAgentComposeCapability(ctx context.Context, agentID string) error {
	err := qrs.generated.ClearAgentComposeCapability(ctx, agentID)
	if err != nil {
		return fmt.Errorf("clear agent compose capability: %w", err)
	}

	return nil
}

// UpdateAgentComposeCapabilityParams holds the parameters for UpdateAgentComposeCapability.
type UpdateAgentComposeCapabilityParams struct {
	AgentID string
	// SessionID is the hub session that reported this, and is what fences the row to one connection.
	SessionID string
	// CapabilityJSON is the sanitized report. It carries registry host names and never a credential.
	CapabilityJSON string
	CLIVersion     string
	ReportedAt     time.Time
}

// UpdateAgentComposeCapability accepts one capability report for one session.
func (qrs *Queries) UpdateAgentComposeCapability(
	ctx context.Context,
	params *UpdateAgentComposeCapabilityParams,
) error {
	err := qrs.generated.UpdateAgentComposeCapability(ctx,
		sqlcgen.UpdateAgentComposeCapabilityParams{
			AgentID:                  params.AgentID,
			ComposeCapability:        sql.NullString{String: params.CapabilityJSON, Valid: true},
			ComposeCapabilitySession: sql.NullString{String: params.SessionID, Valid: true},
			ComposeCapabilityAt: sql.NullString{
				String: params.ReportedAt.UTC().Format(time.RFC3339),
				Valid:  true,
			},
			ComposeCliVersion: sql.NullString{String: params.CLIVersion, Valid: true},
		})
	if err != nil {
		return fmt.Errorf("update agent compose capability: %w", err)
	}

	return nil
}

func agentFromRow(row *sqlcgen.Agent) (Agent, error) {
	enrolledAt, err := time.Parse(time.RFC3339, row.EnrolledAt)
	if err != nil {
		return Agent{}, fmt.Errorf("parse enrolled_at %q: %w", row.EnrolledAt, err)
	}

	agent := Agent{
		AgentID:                  row.AgentID,
		TokenHash:                row.TokenHash,
		Hostname:                 row.Hostname,
		DisplayName:              row.DisplayName,
		OS:                       row.Os,
		Arch:                     row.Arch,
		EngineVersion:            row.EngineVersion,
		SwarmRole:                row.SwarmRole,
		Status:                   row.Status,
		EnrolledAt:               enrolledAt,
		LastError:                row.LastError,
		ProtocolVersion:          int(row.ProtocolVersion),
		ComposeCLIVersion:        row.ComposeCliVersion,
		ComposeCapability:        row.ComposeCapability,
		ComposeCapabilitySession: row.ComposeCapabilitySession,
		AgentVersion:             row.AgentVersion,
	}

	if row.ComposeCapabilityAt.Valid {
		var reportedAt time.Time

		reportedAt, err = time.Parse(time.RFC3339, row.ComposeCapabilityAt.String)
		if err != nil {
			return Agent{}, fmt.Errorf("parse compose_capability_at %q: %w",
				row.ComposeCapabilityAt.String, err)
		}

		agent.ComposeCapabilityAt = sql.NullTime{Time: reportedAt, Valid: true}
	}

	if row.LastSeenAt.Valid {
		var lastSeen time.Time

		lastSeen, err = time.Parse(time.RFC3339, row.LastSeenAt.String)
		if err != nil {
			return Agent{}, fmt.Errorf("parse last_seen_at %q: %w", row.LastSeenAt.String, err)
		}

		agent.LastSeenAt = sql.NullTime{Time: lastSeen, Valid: true}
	}

	if row.OfflineSince.Valid {
		var offSince time.Time

		offSince, err = time.Parse(time.RFC3339, row.OfflineSince.String)
		if err != nil {
			return Agent{}, fmt.Errorf("parse offline_since %q: %w", row.OfflineSince.String, err)
		}

		agent.OfflineSince = sql.NullTime{Time: offSince, Valid: true}
	}

	agent.RevokedAt, err = parseNullTime("revoked_at", row.RevokedAt)
	if err != nil {
		return Agent{}, err
	}

	return agent, nil
}

// parseNullTime parses an optional RFC 3339 column; NULL stays NULL.
func parseNullTime(column string, value sql.NullString) (sql.NullTime, error) {
	if !value.Valid {
		return sql.NullTime{}, nil
	}

	parsed, err := time.Parse(time.RFC3339, value.String)
	if err != nil {
		return sql.NullTime{}, fmt.Errorf("parse %s %q: %w", column, value.String, err)
	}

	return sql.NullTime{Time: parsed, Valid: true}, nil
}

func agentFromJoinRow(row *sql.Rows) (Agent, error) {
	var (
		agentID   string
		tokenHash string
		hostname  string
		// displayName is what an operator calls this host; empty when nobody has named it, which
		// every reader answers with the hostname instead. Selected here because the console lists
		// agents to label nodes, and a list that dropped the name would show the machine's own
		// everywhere the operator's should be.
		displayName   string
		agentOS       string
		arch          string
		engineVersion string
		swarmRole     string
		status        string
		enrolledAtStr string
		lastSeenAt    sql.NullString
		lastError     sql.NullString
		offlineSince  sql.NullString
		// protocolVersion is what the agent advertises about itself. Selected here, not only in
		// the single-agent reads, because a caller that lists agents to decide what an agent can
		// be expected to report -- the consumer projection does -- would otherwise see every agent
		// claiming to speak nothing.
		protocolVersion int64
		// composeCapability is the sanitized report for the agent's current session, NULL when it
		// has not reported one. Selected here for the same reason protocolVersion is: a caller
		// listing agents to decide what a node can be asked to do -- whether a Compose refresh may
		// be offered at all -- would otherwise see every agent as having reported nothing.
		composeCapability sql.NullString
		// composeCapabilitySession is the hub session the report was made on. Selected with the
		// report itself, because a report that cannot be tied to the agent's live session is not
		// evidence about now -- and a reader that had the report but not its session would have to
		// treat the fence as someone else's problem.
		composeCapabilitySession sql.NullString
		// agentVersion is the build the agent reported, listed because Settings -> Agents compares
		// every agent's build with the controller's.
		agentVersion string
		// revokedAt is listed so every agent list can show a revoked agent as revoked.
		revokedAt sql.NullString
		nodeID    sql.NullString
	)

	err := row.Scan(
		&agentID, &tokenHash, &hostname, &displayName, &agentOS, &arch, &engineVersion,
		&swarmRole, &status, &enrolledAtStr, &lastSeenAt, &lastError, &offlineSince,
		&protocolVersion, &composeCapability, &composeCapabilitySession, &agentVersion, &revokedAt,
		&nodeID,
	)
	if err != nil {
		return Agent{}, fmt.Errorf("scan agent join row: %w", err)
	}

	enrolledAt, err := time.Parse(time.RFC3339, enrolledAtStr)
	if err != nil {
		return Agent{}, fmt.Errorf("parse enrolled_at %q: %w", enrolledAtStr, err)
	}

	agent := Agent{
		AgentID:                  agentID,
		TokenHash:                tokenHash,
		Hostname:                 hostname,
		DisplayName:              displayName,
		OS:                       agentOS,
		Arch:                     arch,
		EngineVersion:            engineVersion,
		SwarmRole:                swarmRole,
		Status:                   status,
		EnrolledAt:               enrolledAt,
		LastError:                lastError,
		ProtocolVersion:          int(protocolVersion),
		ComposeCapability:        composeCapability,
		ComposeCapabilitySession: composeCapabilitySession,
		AgentVersion:             agentVersion,
		NodeID:                   nodeID,
	}

	if lastSeenAt.Valid {
		var lastSeen time.Time

		lastSeen, err = time.Parse(time.RFC3339, lastSeenAt.String)
		if err != nil {
			return Agent{}, fmt.Errorf("parse last_seen_at %q: %w", lastSeenAt.String, err)
		}

		agent.LastSeenAt = sql.NullTime{Time: lastSeen, Valid: true}
	}

	if offlineSince.Valid {
		var offSince time.Time

		offSince, err = time.Parse(time.RFC3339, offlineSince.String)
		if err != nil {
			return Agent{}, fmt.Errorf("parse offline_since %q: %w", offlineSince.String, err)
		}

		agent.OfflineSince = sql.NullTime{Time: offSince, Valid: true}
	}

	agent.RevokedAt, err = parseNullTime("revoked_at", revokedAt)
	if err != nil {
		return Agent{}, err
	}

	return agent, nil
}

// RevokeAgent revokes agentID's credential at revokedAt: the row is stamped and its token hash
// replaced by a sentinel that no token verifies against (see migration 041). It reports whether a
// row changed — false when the agent does not exist or is already revoked.
func (qrs *Queries) RevokeAgent(
	ctx context.Context,
	agentID string,
	revokedAt time.Time,
) (bool, error) {
	affected, err := qrs.generated.RevokeAgent(ctx, sqlcgen.RevokeAgentParams{
		RevokedAt: sql.NullString{String: revokedAt.UTC().Format(time.RFC3339), Valid: true},
		AgentID:   agentID,
	})
	if err != nil {
		return false, fmt.Errorf("revoke agent %q: %w", agentID, err)
	}

	return affected > 0, nil
}

// ReenrollRevokedAgent gives the revoked agent enrolled under params.Hostname a fresh token and
// clears its revocation, in one statement that only matches while the row is still revoked. It
// returns the agent's existing ID, or an error wrapping sql.ErrNoRows when no revoked row has that
// hostname — including when a concurrent enrollment reclaimed it first.
func (qrs *Queries) ReenrollRevokedAgent(
	ctx context.Context,
	params *ReenrollAgentParams,
) (string, error) {
	agentID, err := qrs.generated.ReenrollRevokedAgent(ctx, sqlcgen.ReenrollRevokedAgentParams{
		TokenHash:     params.TokenHash,
		Os:            params.OS,
		Arch:          params.Arch,
		EngineVersion: params.EngineVersion,
		SwarmRole:     params.SwarmRole,
		EnrolledAt:    params.EnrolledAt.UTC().Format(time.RFC3339),
		Hostname:      params.Hostname,
	})
	if err != nil {
		return "", fmt.Errorf("reenroll revoked agent %q: %w", params.Hostname, err)
	}

	return agentID, nil
}

// CountAgentsByStatus returns how many live agents are in each status, keyed by that status.
// Revoked agents are not counted here at all — see CountRevokedAgents.
//
// Counted in SQL rather than over ListAgents because the caller wants a handful of numbers, and
// ListAgents carries every agent's token hash and capability record to produce them.
func (qrs *Queries) CountAgentsByStatus(ctx context.Context) (map[string]int64, error) {
	rows, err := qrs.generated.CountAgentsByStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("count agents by status: %w", err)
	}

	counts := make(map[string]int64, len(rows))
	for idx := range rows {
		counts[rows[idx].Status] = rows[idx].Count
	}

	return counts, nil
}

// CountRevokedAgents returns how many enrolled rows have had their credential withdrawn. Revoked
// is a fact of its own rather than a status (see CountAgentsByStatus), so the summary reports it
// as its own number.
func (qrs *Queries) CountRevokedAgents(ctx context.Context) (int64, error) {
	count, err := qrs.generated.CountRevokedAgents(ctx)
	if err != nil {
		return 0, fmt.Errorf("count revoked agents: %w", err)
	}

	return count, nil
}
