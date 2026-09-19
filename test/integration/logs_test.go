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
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

// TestLogs_Basic verifies that a container log stream is started, delivers at
// least one logs.chunk via the browser event stream WebSocket, and is cleanly
// stopped via the DELETE /api/streams/{streamId} endpoint.
func TestLogs_Basic(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	// A global service guarantees a running task on the manager node,
	// which the manager agent will collect into inventory.
	totalNodes := cluster.Spec.Managers + cluster.Spec.Workers
	_ = fixtures.DeployNginxGlobal(t, cluster, totalNodes)

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Wait for at least one container to appear in inventory.
	var containerID string

	containerUp := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		if len(result.Items) > 0 {
			containerID = result.Items[0].ContainerID

			return true
		}

		return false
	})
	require.True(
		t,
		containerUp,
		"containers must appear in /api/containers within %s",
		inventoryWait,
	)

	// Connect to the browser event stream.
	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	wsCtx, wsCancel := context.WithTimeout(t.Context(), inventoryWait)
	defer wsCancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial WS event stream")

	defer conn.CloseNow()

	// Start a container log stream; nginx emits startup lines that arrive immediately.
	var streamResp struct {
		StreamID string `json:"streamId"`
	}

	fix.mustPost(t, "/api/containers/"+containerID+"/logs", nil, http.StatusOK, &streamResp)
	require.NotEmpty(t, streamResp.StreamID, "log streamId must be set")

	// Drain WS messages until a logs.chunk for our stream arrives.
	found := false

	for {
		var msg struct {
			Type    string `json:"type"`
			Payload struct {
				StreamID string `json:"streamId"`
			} `json:"payload"`
		}

		readErr := wsjson.Read(wsCtx, conn, &msg)
		if readErr != nil {
			break
		}

		if msg.Type == "logs.chunk" && msg.Payload.StreamID == streamResp.StreamID {
			found = true

			break
		}
	}

	assert.True(t, found, "expected logs.chunk for stream %s on WS", streamResp.StreamID)

	// Stop the log stream.
	stopStatus, _ := fix.request(t, http.MethodDelete, "/api/streams/"+streamResp.StreamID, nil)
	assert.Equal(t, http.StatusNoContent, stopStatus, "DELETE /api/streams/%s", streamResp.StreamID)
}

// TestLogs_TailSinceUntilAndDriver covers the v0.3 log-stream improvements: tail=all beyond the default
// 100-line window, since/until range filtering, and unsupported-log-driver detection.
func TestLogs_TailSinceUntilAndDriver(t *testing.T) {
	requireCluster(t)

	t.Run("tail_all_returns_more_than_default_100_lines", func(subT *testing.T) {
		script := `i=1; while [ "$i" -le 150 ]; do echo "line-$i"; i=$((i+1)); done; sleep 3600`
		svcID := deployService(
			subT,
			cluster,
			"v3-logs-tailall",
			alpineImage,
			deployOpts{cmd: []string{"/bin/sh", "-c", script}},
		)
		containerID := waitContainerID(subT, cluster, svcID)

		fix, _ := newController(subT, &controllerOpts{debugEndpoints: true})
		agentID, rawToken := fix.enroll(subT, cluster.Manager.Name)
		launchAgent(subT, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
		waitControllerHasContainer(subT, fix, containerID)

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

		wsCtx, wsCancel := context.WithTimeout(subT.Context(), inventoryWait)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
		require.NoError(subT, dialErr, "dial WS event stream")

		defer conn.CloseNow()

		var streamResp struct {
			StreamID string `json:"streamId"`
		}
		fix.mustPost(
			subT,
			"/api/containers/"+containerID+"/logs",
			map[string]any{"tail": "all", "follow": false},
			http.StatusOK,
			&streamResp,
		)
		require.NotEmpty(subT, streamResp.StreamID)

		lines, end := drainLogsStream(subT, wsCtx, conn, streamResp.StreamID)
		assert.Equal(subT, "eof", end.Reason)
		assert.Empty(subT, end.Code)
		assert.Greater(
			subT,
			len(lines),
			100,
			"tail=all must return more than the default 100-line tail",
		)

		found150 := false

		for _, ln := range lines {
			if strings.TrimSpace(ln.Line) == "line-150" {
				found150 = true

				break
			}
		}

		assert.True(subT, found150, "expected line-150 to be present with tail=all")
	})

	t.Run("since_until_window_bounds_returned_lines", func(subT *testing.T) {
		script := `echo before; sleep 3; echo marker; sleep 3; echo after; sleep 3600`
		svcID := deployService(
			subT,
			cluster,
			"v3-logs-window",
			alpineImage,
			deployOpts{cmd: []string{"/bin/sh", "-c", script}},
		)
		containerID := waitContainerID(subT, cluster, svcID)

		waitDockerLogsContain(subT, cluster, containerID, "after")

		fix, _ := newController(subT, &controllerOpts{debugEndpoints: true})
		agentID, rawToken := fix.enroll(subT, cluster.Manager.Name)
		launchAgent(subT, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
		waitControllerHasContainer(subT, fix, containerID)

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

		wsCtx, wsCancel := context.WithTimeout(subT.Context(), inventoryWait)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
		require.NoError(subT, dialErr, "dial WS event stream")

		defer conn.CloseNow()

		var fullResp struct {
			StreamID string `json:"streamId"`
		}
		fix.mustPost(
			subT,
			"/api/containers/"+containerID+"/logs",
			map[string]any{"tail": "all", "follow": false},
			http.StatusOK,
			&fullResp,
		)

		fullLines, _ := drainLogsStream(subT, wsCtx, conn, fullResp.StreamID)

		var markerTS string

		for _, ln := range fullLines {
			if strings.TrimSpace(ln.Line) == "marker" {
				markerTS = ln.TS

				break
			}
		}

		require.NotEmpty(subT, markerTS, "expected a timestamped marker line")

		markerTime, parseErr := time.Parse(time.RFC3339Nano, markerTS)
		require.NoError(subT, parseErr)

		since := markerTime.Format(time.RFC3339Nano)
		until := markerTime.Add(1500 * time.Millisecond).Format(time.RFC3339Nano)

		var windowResp struct {
			StreamID string `json:"streamId"`
		}
		fix.mustPost(
			subT,
			"/api/containers/"+containerID+"/logs",
			map[string]any{"tail": "all", "follow": false, "since": since, "until": until},
			http.StatusOK,
			&windowResp,
		)

		windowLines, _ := drainLogsStream(subT, wsCtx, conn, windowResp.StreamID)

		texts := make([]string, 0, len(windowLines))
		for _, ln := range windowLines {
			texts = append(texts, strings.TrimSpace(ln.Line))
		}

		assert.Contains(subT, texts, "marker")
		assert.NotContains(subT, texts, "before")
		assert.NotContains(subT, texts, "after")
	})

	t.Run("unsupported_log_driver_returns_log_driver_unsupported", func(subT *testing.T) {
		svcID := deployService(
			subT,
			cluster,
			"v3-logs-nodriver",
			alpineImage,
			deployOpts{cmd: []string{"sleep", "3600"}, logDriver: "none"},
		)
		containerID := waitContainerID(subT, cluster, svcID)

		fix, _ := newController(subT, &controllerOpts{debugEndpoints: true})
		agentID, rawToken := fix.enroll(subT, cluster.Manager.Name)
		launchAgent(subT, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
		waitControllerHasContainer(subT, fix, containerID)

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

		wsCtx, wsCancel := context.WithTimeout(subT.Context(), inventoryWait)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
		require.NoError(subT, dialErr, "dial WS event stream")

		defer conn.CloseNow()

		var streamResp struct {
			StreamID string `json:"streamId"`
		}
		fix.mustPost(subT, "/api/containers/"+containerID+"/logs", nil, http.StatusOK, &streamResp)
		require.NotEmpty(subT, streamResp.StreamID)

		_, end := drainLogsStream(subT, wsCtx, conn, streamResp.StreamID)
		assert.Equal(subT, "unsupported", end.Reason)
		assert.Equal(subT, string(wire.ErrorCodeLogDriverUnsupported), string(end.Code))
	})
}

// drainLogsStream reads browser event-stream frames until a logs.end for streamID arrives,
// collecting every logs.chunk line seen for that stream along the way.
func drainLogsStream(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	streamID string,
) (lines []wire.LogLine, end wire.LogsEndPayload) {
	t.Helper()

	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}

		readErr := wsjson.Read(ctx, conn, &msg)
		require.NoError(t, readErr, "read event stream frame")

		switch msg.Type {
		case "logs.chunk":
			var chunk wire.LogsChunkPayload

			require.NoError(t, json.Unmarshal(msg.Payload, &chunk))

			if chunk.StreamID == streamID {
				lines = append(lines, chunk.Lines...)
			}
		case "logs.end":
			var endPayload wire.LogsEndPayload

			require.NoError(t, json.Unmarshal(msg.Payload, &endPayload))

			if endPayload.StreamID == streamID {
				return lines, endPayload
			}
		}
	}
}
