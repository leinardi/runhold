//go:build integration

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

package integration_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestAgentLiveness_PingPongKeepsSessionOnline drives the controller's liveness probe against a
// real agent over a real WebSocket, at a cadence fast enough to observe within a test.
//
// The hub closes a session after two unanswered probes, so the failure this guards against is not
// subtle: an agent that did not answer — a missing pong handler, a pong the hub does not recognize,
// a reply that never reaches the read loop — would have its session closed and reconnected several
// times over during the observation window. Sampling the status throughout (rather than only at the
// end) is what makes that visible: a reconnect flips the agent offline for about a backoff second
// before it comes back, and a single check at the end would miss it entirely.
func TestAgentLiveness_PingPongKeepsSessionOnline(t *testing.T) {
	requireCluster(t)

	const (
		// Seconds rather than the hundreds of milliseconds this could run at: the probe shares the
		// agent's socket with an initial inventory burst, and a cadence tight enough to be sensitive
		// to that would be measuring controller persistence latency instead of liveness.
		pingInterval = 2 * time.Second
		pingTimeout  = 1 * time.Second
		// observeFor spans five probe cycles — well past the two it takes to close a session.
		observeFor  = 10 * time.Second
		sampleEvery = 200 * time.Millisecond
	)

	fix := newControllerWithAgents(t, testBootstrapToken, config.AgentsConfig{
		PingInterval: pingInterval,
		PingTimeout:  pingTimeout,
	})

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	// Advertised explicitly: the shared fixture stays at protocol 0 (it publishes no Compose
	// declarations), and at 0 the controller would never probe this session at all — the test would
	// pass without a single ping being exchanged.
	launchAgentAtProtocol(
		t,
		fix.baseURL,
		agentID,
		rawToken,
		cluster.Manager.DockerHost,
		wire.ProtocolVersion,
	)

	agentStatus := func() string {
		var agents []struct {
			AgentID string `json:"agentId"`
			Status  string `json:"status"`
		}

		fix.get(t, "/api/agents", &agents)

		for _, agent := range agents {
			if agent.AgentID == agentID {
				return agent.Status
			}
		}

		return ""
	}

	online := poll(t, inventoryWait, func() bool {
		return agentStatus() == "online"
	})
	require.True(t, online, "agent must come online within %s", inventoryWait)

	deadline := time.Now().Add(observeFor)
	for time.Now().Before(deadline) {
		status := agentStatus()
		if !assert.Equal(t, "online", status,
			"the agent left online during the probe window, so its session was closed and redialed",
		) {
			return
		}

		time.Sleep(sampleEvery)
	}
}
