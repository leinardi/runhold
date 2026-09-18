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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestHello_PersistsTheAgentVersionAndAVersionlessReconnectClearsIt: the build is what the agent
// says in each hello. An agent replaced by a build that does not report one must not keep showing
// the version of the build it replaced.
func TestHello_PersistsTheAgentVersionAndAVersionlessReconnectClearsIt(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	first := dialAgent(ctx, t, srv.URL, agentID)

	sendEnvelope(ctx, t, first, wire.TypeHello, wire.HelloPayload{
		DockerAvailable: true,
		EngineVersion:   "27.0.0",
		Hostname:        "hub-test-host",
		ProtocolVersion: wire.ProtocolVersion,
		Version:         "v0.9.0",
	})

	waitForAgentVersion(ctx, t, queries, agentID, "v0.9.0")

	first.CloseNow()

	second := dialAgent(ctx, t, srv.URL, agentID)
	defer second.CloseNow()

	sendEnvelope(ctx, t, second, wire.TypeHello, wire.HelloPayload{
		DockerAvailable: true,
		EngineVersion:   "27.0.0",
		Hostname:        "hub-test-host",
		ProtocolVersion: wire.ProtocolVersion,
	})

	waitForAgentVersion(ctx, t, queries, agentID, "")
}

func waitForAgentVersion(
	ctx context.Context,
	t *testing.T,
	queries *db.Queries,
	agentID, want string,
) {
	t.Helper()

	var got string

	for ctx.Err() == nil {
		got = readAgent(ctx, t, queries, agentID).AgentVersion
		if got == want {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("agent version = %q, want %q", got, want)
}
