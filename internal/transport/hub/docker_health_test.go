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

package hub_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestHello_DockerUnavailableStoresRedactedError: the agent's Docker error embeds its DOCKER_HOST
// verbatim, so a credentialed tcp://user:password@host must be redacted before it reaches
// agents.last_error — the database never holds the secret, so no reader of the row can leak it.
func TestHello_DockerUnavailableStoresRedactedError(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)
	t.Cleanup(func() { conn.CloseNow() })

	sendEnvelope(ctx, t, conn, wire.TypeHello, wire.HelloPayload{
		DockerAvailable: false,
		DockerError:     `Get "tcp://admin:hunter2@docker.internal:2376/v1.47/_ping": dial tcp: connection refused`,
		Hostname:        "hub-test-host",
		ProtocolVersion: wire.ProtocolVersion,
	})

	var agent *db.Agent

	testsync.WaitFor(t, sessionWait, "the agent to be marked degraded", func() bool {
		var err error

		agent, err = queries.GetAgentByID(ctx, agentID)
		if err != nil {
			t.Fatalf("get agent: %v", err)
		}

		return agent.Status == "degraded"
	})

	if strings.Contains(agent.LastError.String, "hunter2") ||
		strings.Contains(agent.LastError.String, "admin:") {
		t.Fatalf("last_error stores credentials: %q", agent.LastError.String)
	}

	if !strings.Contains(agent.LastError.String, "tcp://***@docker.internal:2376") {
		t.Fatalf(
			"last_error = %q, want the host kept with userinfo redacted",
			agent.LastError.String,
		)
	}
}
