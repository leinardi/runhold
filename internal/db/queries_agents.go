/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

const (
	sqlInsertAgent = `
INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status, enrolled_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?)`

	sqlGetAgentByID = `
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error
FROM agents
WHERE agent_id = ?`

	sqlUpdateAgentLastSeen = `
UPDATE agents SET last_seen_at = ? WHERE agent_id = ?`

	sqlListAgents = `
SELECT agent_id, token_hash, hostname, os, arch, engine_version, swarm_role, status,
       enrolled_at, last_seen_at, last_error
FROM agents
ORDER BY enrolled_at DESC`
)

// InsertAgentParams holds the parameters for InsertAgent.
type InsertAgentParams struct {
	AgentID       string
	TokenHash     string
	Hostname      string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
	EnrolledAt    time.Time
}

// InsertAgent writes a newly enrolled agent row.
func (qrs *Queries) InsertAgent(ctx context.Context, params *InsertAgentParams) error {
	_, err := qrs.db.ExecContext(
		ctx,
		sqlInsertAgent,
		params.AgentID,
		params.TokenHash,
		params.Hostname,
		params.OS,
		params.Arch,
		params.EngineVersion,
		params.SwarmRole,
		params.EnrolledAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert agent: %w", err)
	}

	return nil
}

// GetAgentByID returns the agent with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetAgentByID(ctx context.Context, agentID string) (*Agent, error) {
	row := qrs.db.QueryRowContext(ctx, sqlGetAgentByID, agentID)

	var (
		agent         Agent
		enrolledAtStr string
		lastSeenStr   sql.NullString
	)

	err := row.Scan(
		&agent.AgentID,
		&agent.TokenHash,
		&agent.Hostname,
		&agent.OS,
		&agent.Arch,
		&agent.EngineVersion,
		&agent.SwarmRole,
		&agent.Status,
		&enrolledAtStr,
		&lastSeenStr,
		&agent.LastError,
	)
	if err != nil {
		return nil, fmt.Errorf("get agent %q: %w", agentID, err)
	}

	agent.EnrolledAt, err = time.Parse(time.RFC3339, enrolledAtStr)
	if err != nil {
		return nil, fmt.Errorf("parse enrolled_at %q: %w", enrolledAtStr, err)
	}

	if lastSeenStr.Valid {
		lastSeen, parseErr := time.Parse(time.RFC3339, lastSeenStr.String)
		if parseErr != nil {
			return nil, fmt.Errorf("parse last_seen_at %q: %w", lastSeenStr.String, parseErr)
		}

		agent.LastSeenAt = sql.NullTime{Time: lastSeen, Valid: true}
	}

	return &agent, nil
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
	_, err := qrs.db.ExecContext(
		ctx,
		sqlUpdateAgentLastSeen,
		params.LastSeenAt.UTC().Format(time.RFC3339),
		params.AgentID,
	)
	if err != nil {
		return fmt.Errorf("update agent last_seen_at %q: %w", params.AgentID, err)
	}

	return nil
}

// ListAgents returns all agents ordered by enrolled_at DESC.
func (qrs *Queries) ListAgents(ctx context.Context) ([]Agent, error) {
	rows, err := qrs.db.QueryContext(ctx, sqlListAgents)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	defer rows.Close()

	var agents []Agent

	for rows.Next() {
		var (
			agent         Agent
			enrolledAtStr string
			lastSeenStr   sql.NullString
		)

		err = rows.Scan(
			&agent.AgentID,
			&agent.TokenHash,
			&agent.Hostname,
			&agent.OS,
			&agent.Arch,
			&agent.EngineVersion,
			&agent.SwarmRole,
			&agent.Status,
			&enrolledAtStr,
			&lastSeenStr,
			&agent.LastError,
		)
		if err != nil {
			return nil, fmt.Errorf("scan agent row: %w", err)
		}

		agent.EnrolledAt, err = time.Parse(time.RFC3339, enrolledAtStr)
		if err != nil {
			return nil, fmt.Errorf("parse enrolled_at %q: %w", enrolledAtStr, err)
		}

		if lastSeenStr.Valid {
			lastSeen, parseErr := time.Parse(time.RFC3339, lastSeenStr.String)
			if parseErr != nil {
				return nil, fmt.Errorf("parse last_seen_at %q: %w", lastSeenStr.String, parseErr)
			}

			agent.LastSeenAt = sql.NullTime{Time: lastSeen, Valid: true}
		}

		agents = append(agents, agent)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate agents: %w", err)
	}

	return agents, nil
}
