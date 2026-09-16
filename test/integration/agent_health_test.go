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
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	agentTransport "github.com/leinardi/runhold/internal/transport/agent"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	degradedWait = 10 * time.Second
	degradedTick = 200 * time.Millisecond
)

// TestAgent_DockerUnavailableAtStartup verifies that when the agent starts
// with an unreachable Docker daemon:
//
//   - The agent still enrolls and connects to the controller.
//   - The controller marks the agent as "degraded" within degradedWait.
//   - GET /api/problems reports it as an agent_degraded row carrying the Docker error.
//   - No inventory rows are created or pruned (containers list stays empty).
//
// Recovery (daemon becoming reachable) is exercised in
// TestAgent_DockerUnavailableAtRuntime which requires stopping dockerd inside
// DinD and is covered by manual verification (docs/verification.md) until the
// testenv exposes a DaemonStop/DaemonStart API.
func TestAgent_DockerUnavailableAtStartup(t *testing.T) {
	// This test does NOT need a real cluster — it uses a fake Docker host.
	// Skip only if the cluster variable indicates we're in a restricted env.
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	// In-process controller.
	fix, _ := newController(t, nil)

	// Enroll using a hostname that has no real Docker daemon behind it.
	hostname := "docker-unavailable-host"
	agentID, rawToken := enrollDockerUnavailable(t, fix, hostname)

	// Point the docker client at a non-existent socket so Info() always fails.
	unavailHost := "tcp://127.0.0.1:1" // port 1 is reserved; connection always refused
	if dockerSock := os.Getenv("DOCKER_HOST"); dockerSock != "" {
		unavailHost = "tcp://127.0.0.1:1"
	}

	dockerCli, cliErr := dockerclient.NewWithHost(unavailHost)
	require.NoError(t, cliErr, "create fake docker client")
	t.Cleanup(func() { _ = dockerCli.Close() })

	hello := &wire.HelloPayload{
		Hostname:        hostname,
		DockerAvailable: false,
		DockerError:     "connection refused",
	}

	probe := dockerhealth.New(dockerCli)

	// Check once before the client starts, so its hello already carries the real connection error.
	// The hub stores last_error only when the status changes, so an empty error sent while the probe's
	// first check was still in flight would stay stored for the whole session.
	snap := probe.Recheck(ctx)
	require.False(t, snap.Available, "the fake Docker host must be unreachable")
	require.NotEmpty(t, snap.ErrMsg, "the probe must have recorded the connection error")

	go probe.Run(ctx)

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh)
	logMgr := logstream.New(dockerCli)
	termMgr := termsession.New(dockerCli)

	agentClient := agentTransport.New(
		fix.baseURL,
		agentID,
		rawToken,
		hello,
		probe,
		coll,
		exec,
		logMgr,
		termMgr,
		nil,
	)
	go agentClient.Run(ctx)

	// Wait for the controller to reflect "degraded".
	degraded := poll(t, degradedWait, func() bool {
		var result []struct {
			AgentID string `json:"agentId"`
			Status  string `json:"status"`
		}
		fix.get(t, "/api/agents", &result)

		for _, item := range result {
			if item.AgentID == agentID && item.Status == "degraded" {
				return true
			}
		}

		return false
	})
	assert.True(t, degraded, "agent must reach 'degraded' status within %s", degradedWait)

	// The API surface is what regressed before, so the degraded agent must also surface as its own
	// problem row: agent-targeted, carrying the Docker error, and — on this cold start, where Docker
	// was never reachable — with no node to point at.
	type problemItem struct {
		Kind       string `json:"kind"`
		TargetType string `json:"targetType"`
		TargetID   string `json:"targetId"`
		Detail     string `json:"detail"`
		NodeID     string `json:"nodeId"`
	}

	var degradedProblem problemItem

	surfaced := poll(t, degradedWait, func() bool {
		var problems struct {
			Items []problemItem `json:"items"`
		}
		fix.get(t, "/api/problems", &problems)

		for _, item := range problems.Items {
			if item.Kind == "agent_degraded" && item.TargetID == agentID {
				degradedProblem = item

				return true
			}
		}

		return false
	})
	require.True(t, surfaced, "an agent_degraded problem must appear within %s", degradedWait)
	assert.Equal(t, "agent", degradedProblem.TargetType)
	assert.Equal(t, agentID, degradedProblem.TargetID)
	// The client's hello takes its error from the probe (checked above) rather than from the
	// placeholder in the payload, so the stored error names the unreachable daemon.
	assert.Contains(
		t,
		degradedProblem.Detail,
		"Cannot connect to the Docker daemon at "+unavailHost,
	)
	assert.Empty(t, degradedProblem.NodeID, "a cold-start degraded agent has no node binding")

	// No inventory snapshot should have been sent — containers list must be empty.
	var containers struct {
		Items []any `json:"items"`
		Total int   `json:"total"`
	}
	fix.get(t, "/api/containers", &containers)
	assert.Zero(t, containers.Total, "no containers should be pruned-in from a degraded agent")
}

// enrollDockerUnavailable enrolls an agent whose Docker info is unknown at startup.
func enrollDockerUnavailable(
	t *testing.T,
	fix *ctrlFixture,
	hostname string,
) (agentID, rawToken string) {
	t.Helper()

	body := map[string]string{
		"bootstrapToken": testBootstrapToken,
		"hostname":       hostname,
		"os":             "linux",
		"arch":           "amd64",
		"engineVersion":  "",
		"swarmRole":      "none",
	}

	var resp struct {
		AgentID string `json:"agentId"`
		Token   string `json:"token"`
	}

	fix.mustPost(t, "/api/agents/enroll", body, http.StatusCreated, &resp)

	return resp.AgentID, resp.Token
}

// TestAgent_PingPongKeepsSessionOnline drives the controller's liveness probe against a
// real agent over a real WebSocket, at a cadence fast enough to observe within a test.
//
// The hub closes a session after two unanswered probes, so the failure this guards against is not
// subtle: an agent that did not answer — a missing pong handler, a pong the hub does not recognize,
// a reply that never reaches the read loop — would have its session closed and reconnected several
// times over during the observation window. Sampling the status throughout (rather than only at the
// end) is what makes that visible: a reconnect flips the agent offline for about a backoff second
// before it comes back, and a single check at the end would miss it entirely.
func TestAgent_PingPongKeepsSessionOnline(t *testing.T) {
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

	fix, _ := newController(t, &controllerOpts{
		debugEndpoints: true,
		agents: config.AgentsConfig{
			PingInterval: pingInterval,
			PingTimeout:  pingTimeout,
		},
	})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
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
