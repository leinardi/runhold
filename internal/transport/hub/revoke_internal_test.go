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

package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestHandleMessage_RevokedSessionWritesNothing drives the revoked flag directly, which the
// end-to-end path cannot: a revocation evicts the session in the same locked region as it sets the
// flag, so a blocked message is turned away by the currency check first and the flag never decides
// anything. It is the second of the two guards (see tearDownRevokedSession), and a guard nothing
// exercises is one a refactor of the first can quietly remove.
func TestHandleMessage_RevokedSessionWritesNothing(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	agentHub := New(queries, nil)

	const agentID = "agent-revoked-flag"

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     "not-a-real-hash",
		Hostname:      "flag-test-host",
		DisplayName:   "flag-test-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	sess := &session{agentID: agentID, sessionID: "session-revoked-flag"}
	sess.revoked.Store(true)

	handleErr := agentHub.handleMessage(context.Background(), sess, &wire.Envelope{
		Type:    wire.TypeHeartbeat,
		ID:      "heartbeat-from-a-revoked-session",
		Payload: []byte(`{}`),
	})
	if !errors.Is(handleErr, errSessionRevoked) {
		t.Fatalf("handleMessage on a revoked session = %v, want %v", handleErr, errSessionRevoked)
	}

	agentRec, err := queries.GetAgentByID(context.Background(), agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.LastSeenAt.Valid {
		t.Errorf("last_seen_at = %v, want nothing written for a revoked session",
			agentRec.LastSeenAt.Time)
	}
}
