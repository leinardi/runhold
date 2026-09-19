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

package db_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/db"
)

// insertRevocationAgent inserts agent-1, enrolled as castor with tokenHash.
func insertRevocationAgent(t *testing.T, queries *db.Queries, tokenHash string) {
	t.Helper()

	const (
		agentID  = "agent-1"
		hostname = "castor"
	)

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      hostname,
		DisplayName:   hostname,
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.4.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("insert agent %s: %v", agentID, err)
	}
}

func reenrollParams(hostname, tokenHash string) *db.ReenrollAgentParams {
	return &db.ReenrollAgentParams{
		Hostname:      hostname,
		TokenHash:     tokenHash,
		OS:            "linux",
		Arch:          "arm64",
		EngineVersion: "28.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestRevokeAgent_TokenCanNeverVerifyAgain(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	rawToken, hash, err := agenttoken.Generate()
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	insertRevocationAgent(t, queries, hash)

	revokedAt := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)

	changed, err := queries.RevokeAgent(ctx, "agent-1", revokedAt)
	if err != nil || !changed {
		t.Fatalf("RevokeAgent = (%v, %v), want (true, nil)", changed, err)
	}

	changed, err = queries.RevokeAgent(ctx, "agent-1", revokedAt.Add(time.Hour))
	if err != nil || changed {
		t.Errorf("second RevokeAgent = (%v, %v), want (false, nil)", changed, err)
	}

	changed, err = queries.RevokeAgent(ctx, "no-such-agent", revokedAt)
	if err != nil || changed {
		t.Errorf("RevokeAgent of an unknown agent = (%v, %v), want (false, nil)", changed, err)
	}

	byID, err := queries.GetAgentByID(ctx, "agent-1")
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if !byID.RevokedAt.Valid || !byID.RevokedAt.Time.Equal(revokedAt) {
		t.Errorf("RevokedAt = %v, want %v (the first revoke's time)", byID.RevokedAt, revokedAt)
	}

	if agenttoken.Verify(rawToken, byID.TokenHash) {
		t.Error("the agent's old token still verifies against the revoked row")
	}

	// Every read path reports the revocation.
	byHostname, err := queries.GetAgentByHostname(ctx, "castor")
	if err != nil || !byHostname.RevokedAt.Valid {
		t.Errorf("GetAgentByHostname RevokedAt = %v (err %v), want set", byHostname.RevokedAt, err)
	}

	listed, err := queries.ListAgents(ctx)
	if err != nil || len(listed) != 1 || !listed[0].RevokedAt.Valid {
		t.Errorf("ListAgents = %+v (err %v), want the one agent, revoked", listed, err)
	}
}

func TestReenrollRevokedAgent_ReusesTheAgentID(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	insertRevocationAgent(t, queries, "old-hash")

	_, err := queries.RevokeAgent(ctx, "agent-1", time.Now())
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}

	rawToken, hash, err := agenttoken.Generate()
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	agentID, err := queries.ReenrollRevokedAgent(ctx, reenrollParams("castor", hash))
	if err != nil {
		t.Fatalf("ReenrollRevokedAgent: %v", err)
	}

	if agentID != "agent-1" {
		t.Errorf("agent ID = %q, want the revoked row's own agent-1", agentID)
	}

	agent, err := queries.GetAgentByID(ctx, "agent-1")
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agent.RevokedAt.Valid {
		t.Error("RevokedAt still set after re-enrollment")
	}

	if !agenttoken.Verify(rawToken, agent.TokenHash) || agent.Arch != "arm64" ||
		agent.Status != "offline" {
		t.Errorf("re-enrolled row = %+v, want the new token, arch arm64 and status offline", agent)
	}
}

func TestReenrollRevokedAgent_OnlyMatchesARevokedRow(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	insertRevocationAgent(t, queries, "live-hash")

	for _, hostname := range []string{"castor", "unknown-host"} {
		_, err := queries.ReenrollRevokedAgent(ctx, reenrollParams(hostname, "new-hash"))
		if !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("ReenrollRevokedAgent(%q) err = %v, want sql.ErrNoRows", hostname, err)
		}
	}

	agent, err := queries.GetAgentByID(ctx, "agent-1")
	if err != nil || agent.TokenHash != "live-hash" {
		t.Errorf("live agent's hash = %q (err %v), want it untouched", agent.TokenHash, err)
	}
}

func TestReenrollRevokedAgent_ConcurrentReclaimsExactlyOneWins(t *testing.T) {
	t.Parallel()

	const attempts = 16

	queries := migratedDB(t)
	ctx := context.Background()

	insertRevocationAgent(t, queries, "old-hash")

	_, err := queries.RevokeAgent(ctx, "agent-1", time.Now())
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}

	var (
		wins  atomic.Int32
		start sync.WaitGroup
		done  sync.WaitGroup
	)

	start.Add(1)

	for range attempts {
		done.Go(func() {
			start.Wait()

			_, reenrollErr := queries.ReenrollRevokedAgent(
				ctx,
				reenrollParams("castor", "new-hash"),
			)
			if reenrollErr == nil {
				wins.Add(1)
			} else if !errors.Is(reenrollErr, sql.ErrNoRows) {
				t.Errorf("unexpected error: %v", reenrollErr)
			}
		})
	}

	start.Done()
	done.Wait()

	if got := wins.Load(); got != 1 {
		t.Errorf("%d concurrent re-enrollments succeeded, want exactly 1", got)
	}
}

func TestInsertAgent_DuplicateHostnameIsRefused(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)

	insertRevocationAgent(t, queries, "hash")

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:     "agent-2",
		TokenHash:   "hash",
		Hostname:    "castor",
		DisplayName: "castor",
		EnrolledAt:  time.Now(),
	})
	if err == nil {
		t.Error(
			"a second agent with hostname castor was inserted, want the unique index to refuse it",
		)
	}
}
