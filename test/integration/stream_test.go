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
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/moby/moby/api/types/container"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/testenv"
)

// TestStream_InventoryEvents verifies that the browser WebSocket event stream delivers
// audit.event messages when an audit row is written via the debug endpoint.
func TestStream_InventoryEvents(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	wsCtx, wsCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial WS event stream")

	defer conn.CloseNow()

	// POST a debug audit event; the busAuditor wrapping publishes it on the event bus.
	debugStatus, _ := fix.request(t, http.MethodPost, "/api/_debug/audit", nil)
	require.Equal(t, http.StatusCreated, debugStatus, "debug audit write")

	// Drain WS messages until we find an audit.event notification.
	found := false

	for {
		var msg struct {
			Type string `json:"type"`
		}

		readErr := wsjson.Read(wsCtx, conn, &msg)
		if readErr != nil {
			break
		}

		if msg.Type == "audit.event" {
			found = true

			break
		}
	}

	assert.True(t, found, "expected audit.event on WS stream after debug audit write")
}

// TestStream_DockerEvents covers the live Docker event stream end-to-end (roadmap
// §16.5): the agent forwards each raw daemon event as a docker.event wire message, the hub
// persists it to docker_events and republishes it to browsers on /api/stream/events. The
// assertion deliberately reads the browser stream rather than the DB, since that is the
// contract the UI consumes.
func TestStream_DockerEvents(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	wsCtx, wsCancel := context.WithTimeout(t.Context(), containerRegisterWait)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial WS event stream")

	defer conn.CloseNow()

	// Deploying after the stream is open guarantees the resulting daemon events are observed
	// live rather than raced against the subscription.
	_ = deployService(
		t,
		cluster,
		"wi4-docker-events",
		alpineImage,
		deployOpts{cmd: []string{"sleep", "3600"}},
	)

	var observed struct {
		Type    string `json:"type"`
		Payload struct {
			AgentID string `json:"agentId"`
			Type    string `json:"type"`
			Action  string `json:"action"`
			ActorID string `json:"actorId"`
		} `json:"payload"`
	}

	found := false

	for !found {
		readErr := wsjson.Read(wsCtx, conn, &observed)
		if readErr != nil {
			break
		}

		found = observed.Type == "docker.event"
	}

	require.True(t, found, "expected a docker.event on the WS stream within %s",
		containerRegisterWait)
	require.Equal(t, agentID, observed.Payload.AgentID, "event must name the observing agent")
	require.NotEmpty(t, observed.Payload.Action, "event must carry a daemon action")
	require.NotEmpty(t, observed.Payload.ActorID, "event must carry an actor id")
}

const (
	// healthcheckInterval is the probe cadence of the container TestStream_ExecEventsAreNotForwarded
	// creates. Each probe makes the daemon emit exec_create, exec_start and exec_die.
	healthcheckInterval = time.Second
	// execNegativeWindow is how long the test watches the stream for an exec action that must never
	// arrive. It is a negative assertion (go-style-guide §19): there is nothing to wait for, so the
	// wrong behavior is given a bounded chance to appear, expressed as a multiple of the cadence
	// that would produce it.
	execNegativeWindow = 10 * healthcheckInterval
	// minProbesInWindow is how many probe results the container's health log must carry for the
	// negative window to mean anything. Docker keeps only the last five, and at one probe a second
	// the window produces far more than that — a log with fewer says the daemon was not probing,
	// which would make "no exec events arrived" a vacuous pass.
	minProbesInWindow = 3
	// execStreamBudget bounds the whole exchange: reaching the first health status, the negative
	// window, and the container's die afterwards.
	execStreamBudget = containerRegisterWait + execNegativeWindow + 60*time.Second
)

// TestStream_ExecEventsAreNotForwarded pins the other half of the contract above: a health-checked
// container makes the daemon emit exec_create, exec_start and exec_die on every probe, and none of
// those may reach the browser stream, while the health_status the daemon derives from them must.
//
// Success is a positive event on the same live socket *after* the negative window — the container's
// die — and never a read that timed out. A socket that died, an agent that stopped and a controller
// that closed the stream all look exactly like "no exec event arrived", so every read error fails
// the test and no error is ever interpreted as success.
func TestStream_ExecEventsAreNotForwarded(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	// One long-lived read context for the whole test. The WebSocket library closes the connection
	// when a read context expires, so a per-read deadline could not be the window's end condition:
	// it would end the stream the test still needs.
	wsCtx, wsCancel := context.WithTimeout(t.Context(), execStreamBudget)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial WS event stream")

	defer conn.CloseNow()

	cli := clusterClient(t)
	containerID := startHealthCheckedContainer(t, cli)

	var observed struct {
		Type    string `json:"type"`
		Payload struct {
			AgentID string `json:"agentId"`
			Type    string `json:"type"`
			Action  string `json:"action"`
			ActorID string `json:"actorId"`
		} `json:"payload"`
	}

	// Phase one: read until the daemon's own health verdict for this container arrives.
	healthy := false

	for !healthy {
		require.NoError(t, wsjson.Read(wsCtx, conn, &observed), "read WS event stream")

		if observed.Type != "docker.event" {
			continue
		}

		// Checked for every actor, not only this test's container: no exec action from anything on
		// this daemon may reach the stream.
		require.NotContains(t, observed.Payload.Action, "exec_",
			"an exec action reached the browser stream")

		healthy = observed.Payload.ActorID == containerID &&
			observed.Payload.Action == "health_status: healthy"
	}

	windowStart := time.Now()

	// Phase two: the negative window, ended by a timer rather than by a read deadline. Stopping the
	// container is what produces the positive event that ends the test.
	stopErrCh := make(chan error, 1)

	timer := time.AfterFunc(execNegativeWindow, func() {
		stopTimeout := 1

		_, stopErr := cli.ContainerStop(
			context.Background(),
			containerID,
			rawdocker.ContainerStopOptions{Timeout: &stopTimeout},
		)
		stopErrCh <- stopErr
	})
	defer timer.Stop()

	died := false

	for !died {
		require.NoError(t, wsjson.Read(wsCtx, conn, &observed), "read WS event stream")

		if observed.Type != "docker.event" {
			continue
		}

		require.NotContains(t, observed.Payload.Action, "exec_",
			"an exec action reached the browser stream")

		died = observed.Payload.ActorID == containerID && observed.Payload.Action == "die"
	}

	require.NoError(t, <-stopErrCh, "stop the health-checked container")

	// The guard against a vacuous pass: the daemon really was probing — and therefore really was
	// emitting exec events — while the stream carried none.
	inspected, err := cli.ContainerInspect(
		t.Context(),
		containerID,
		rawdocker.ContainerInspectOptions{},
	)
	require.NoError(t, err, "inspect the health-checked container")
	require.NotNil(t, inspected.Container.State, "container must have a state")

	health := inspected.Container.State.Health
	require.NotNil(t, health, "container must have a health state")
	require.GreaterOrEqual(t, len(health.Log), minProbesInWindow,
		"the daemon must have run health probes during the window")

	lastProbe := health.Log[len(health.Log)-1]
	require.True(t, lastProbe.Start.After(windowStart),
		"the newest health probe (%s) must fall inside the negative window that started at %s",
		lastProbe.Start, windowStart)
}

// startHealthCheckedContainer runs a container whose only job is to be probed, and removes it when
// the test ends.
func startHealthCheckedContainer(t *testing.T, cli *rawdocker.Client) string {
	t.Helper()

	pullTestImage(t, cli, alpineImage)

	ctx := t.Context()

	resp, err := cli.ContainerCreate(ctx, rawdocker.ContainerCreateOptions{
		Config: &container.Config{
			Image: alpineImage,
			Cmd:   []string{"sleep", "3600"},
			Healthcheck: &container.HealthConfig{
				Test:     []string{"CMD-SHELL", "true"},
				Interval: healthcheckInterval,
				Timeout:  healthcheckInterval,
				Retries:  1,
			},
		},
		Name: testenv.ResourceName(cluster.Spec.EnvID, "wi4-exec-events"),
	})
	require.NoError(t, err, "create the health-checked container")
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(ctx, resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start the health-checked container")

	return resp.ID
}

// TestStream_ContainerStartedAtAgentStartIsCollected covers the ordering the collector's Run loop
// relies on: it subscribes to Docker events before it takes the baseline snapshot, so a container
// started while the agent is coming up is either in that snapshot or seen as an event after it. It
// must appear well inside one resync interval (5 minutes) — before the fix, a container started
// between the snapshot's reads and the subscription stayed invisible until the next resync.
func TestStream_ContainerStartedAtAgentStartIsCollected(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{})

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)

	cli := clusterClient(t)
	pullTestImage(t, cli, alpineImage)

	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Immediately: no wait for the agent's first snapshot, so the start races the baseline.
	resp, err := cli.ContainerCreate(t.Context(), rawdocker.ContainerCreateOptions{
		Config: &container.Config{Image: alpineImage, Cmd: []string{"sleep", "3600"}},
		Name:   testenv.ResourceName(cluster.Spec.EnvID, "collector-order"),
	})
	require.NoError(t, err, "create the container")
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(t.Context(), resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start the container")

	// containerRegisterWait is a minute: far inside the five-minute resync that used to be the
	// only way a container started in the gap was ever collected.
	waitControllerHasContainer(t, fix, resp.ID)
}
