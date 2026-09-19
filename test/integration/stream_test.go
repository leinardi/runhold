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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
