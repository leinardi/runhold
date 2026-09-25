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
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/moby/moby/api/pkg/stdcopy"
	rawdocker "github.com/moby/moby/client"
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

// serviceLogsSetup deploys a service pinned to the manager, starts a controller with an agent on
// the manager, and dials the browser event stream.
type serviceLogsSetup struct {
	fix   *ctrlFixture
	svcID string
	conn  *websocket.Conn
}

func newServiceLogsSetup(t *testing.T, baseName string, opts deployOpts) *serviceLogsSetup {
	t.Helper()

	svcID := deployService(t, cluster, baseName, alpineImage, opts)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})
	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	// The controller sends servicelogs.start only to a session that advertised protocol 4. The
	// Compose declarations that version also promises are not read by anything these tests check.
	launchAgentAtProtocol(
		t,
		fix.baseURL,
		agentID,
		rawToken,
		cluster.Manager.DockerHost,
		wire.ProtocolVersionServiceLogs,
	)

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

	dialCtx, dialCancel := context.WithTimeout(t.Context(), inventoryWait)
	defer dialCancel()

	conn, wsResp, dialErr := websocket.Dial(dialCtx, withTicket(dialCtx, t, wsURL), nil)
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}

	require.NoError(t, dialErr, "dial WS event stream")
	t.Cleanup(func() { conn.CloseNow() })

	return &serviceLogsSetup{fix: fix, svcID: svcID, conn: conn}
}

// start asks for the service's logs. The service reaches the controller's inventory, and the
// manager agent becomes the leader claimant, only with its first leader snapshot — a read does not
// wait for the second snapshot that confirms the claim — so a 404 or a 502 no_manager is retried
// until neither is the answer, as a guard for that first snapshot not having arrived yet.
func (setup *serviceLogsSetup) start(t *testing.T, body map[string]any) string {
	t.Helper()

	var (
		status int
		raw    []byte
	)

	started := poll(t, containerRegisterWait, func() bool {
		status, raw = setup.fix.request(
			t,
			http.MethodPost,
			"/api/services/"+setup.svcID+"/logs",
			body,
		)

		if status == http.StatusNotFound {
			return false
		}

		return status != http.StatusBadGateway || !strings.Contains(string(raw), "no_manager")
	})
	require.True(t, started, "service logs never got past 404 / 502 no_manager: %d %s", status, raw)
	require.Equal(t, http.StatusOK, status, "start service logs: %s", raw)

	var resp struct {
		StreamID string `json:"streamId"`
	}

	require.NoError(t, json.Unmarshal(raw, &resp))
	require.NotEmpty(t, resp.StreamID)

	return resp.StreamID
}

func (setup *serviceLogsSetup) drain(
	t *testing.T,
	body map[string]any,
) ([]wire.LogLine, wire.LogsEndPayload) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 2*containerRegisterWait)
	defer cancel()

	return drainLogsStream(t, ctx, setup.conn, setup.start(t, body))
}

// waitServiceLogsContain waits, through the manager's own engine, until every running task of
// svcID has written substr, so a non-following read is sure to find it.
func waitServiceLogsContain(t *testing.T, svcID, substr string, tasks int) {
	t.Helper()

	cli := clusterClient(t)

	ok := poll(t, containerRegisterWait, func() bool {
		reader, err := cli.ServiceLogs(t.Context(), svcID, rawdocker.ServiceLogsOptions{
			ShowStdout: true, Tail: "all", Details: true,
		})
		if err != nil {
			return false
		}
		defer func() { _ = reader.Close() }()

		var out bytes.Buffer

		_, err = stdcopy.StdCopy(&out, io.Discard, reader)
		if err != nil {
			return false
		}

		seen := map[string]bool{}

		for line := range strings.SplitSeq(out.String(), "\n") {
			if !strings.Contains(line, substr) {
				continue
			}

			for pair := range strings.SplitSeq(strings.SplitN(line, " ", 2)[0], ",") {
				if taskID, found := strings.CutPrefix(pair, "com.docker.swarm.task.id="); found {
					seen[taskID] = true
				}
			}
		}

		return len(seen) >= tasks
	})
	require.True(
		t,
		ok,
		"service %s: %d tasks did not all log %q within %s",
		svcID,
		tasks,
		substr,
		containerRegisterWait,
	)
}

// TestLogs_Service streams a two-replica service's logs from the manager and checks each line
// names the task, slot and node that wrote it.
func TestLogs_Service(t *testing.T) {
	requireCluster(t)

	setup := newServiceLogsSetup(t, "svc-logs-attr", deployOpts{
		cmd:      []string{"/bin/sh", "-c", "echo svc-logs-marker; sleep 3600"},
		replicas: 2,
	})

	waitServiceLogsContain(t, setup.svcID, "svc-logs-marker", 2)

	lines, end := setup.drain(t, map[string]any{"tail": "all", "follow": false})
	assert.Equal(t, "eof", end.Reason)

	cli := clusterClient(t)

	tasks, err := cli.TaskList(t.Context(), rawdocker.TaskListOptions{
		Filters: make(rawdocker.Filters).Add("service", setup.svcID),
	})
	require.NoError(t, err)

	taskIDs := map[string]bool{}
	for idx := range tasks.Items {
		taskIDs[tasks.Items[idx].ID] = true
	}

	info, err := cli.Info(t.Context(), rawdocker.InfoOptions{})
	require.NoError(t, err)

	inspected, err := cli.NodeInspect(
		t.Context(),
		info.Info.Swarm.NodeID,
		rawdocker.NodeInspectOptions{},
	)
	require.NoError(t, err)

	managerNode := &inspected.Node

	markers := 0

	for _, line := range lines {
		assert.True(t, taskIDs[line.Task], "line %+v names a task that is not the service's", line)
		assert.Contains(t, []int{1, 2}, line.Slot, "line %+v", line)
		assert.Equal(t, managerNode.Description.Hostname, line.Node, "line %+v", line)
		assert.NotContains(t, line.Line, "com.docker.swarm", "a details token reached the line")

		if strings.TrimSpace(line.Line) == "svc-logs-marker" {
			markers++
		}
	}

	assert.Equal(t, 2, markers, "want the marker once from each replica")
}

// TestLogs_ServiceSinceUntil is the service twin of TestLogs_TailSinceUntilAndDriver: the
// Engine ignores until for a service, so the window, and the end of a followed stream, are
// the agent's doing.
func TestLogs_ServiceSinceUntil(t *testing.T) {
	requireCluster(t)

	script := `echo before; sleep 3; echo marker; sleep 3; echo after; ` +
		`i=1; while [ "$i" -le 20 ]; do echo "tail-$i"; i=$((i+1)); done; sleep 3600`
	setup := newServiceLogsSetup(
		t,
		"svc-logs-window",
		deployOpts{cmd: []string{"/bin/sh", "-c", script}},
	)

	waitServiceLogsContain(t, setup.svcID, "tail-20", 1)

	fullLines, _ := setup.drain(t, map[string]any{"tail": "all", "follow": false})

	var markerTS string

	for _, line := range fullLines {
		if strings.TrimSpace(line.Line) == "marker" {
			markerTS = line.TS

			break
		}
	}

	require.NotEmpty(t, markerTS, "expected a timestamped marker line")

	markerTime, err := time.Parse(time.RFC3339Nano, markerTS)
	require.NoError(t, err)

	windowLines, end := setup.drain(t, map[string]any{
		"tail": "all", "follow": false,
		"since": markerTime.Format(time.RFC3339Nano),
		"until": markerTime.Add(1500 * time.Millisecond).Format(time.RFC3339Nano),
	})
	assert.Equal(t, "eof", end.Reason)

	texts := make([]string, 0, len(windowLines))
	for _, line := range windowLines {
		texts = append(texts, strings.TrimSpace(line.Line))
	}

	assert.Contains(t, texts, "marker")
	assert.NotContains(t, texts, "before")
	assert.NotContains(t, texts, "after")

	tailLines, _ := setup.drain(t, map[string]any{"tail": "5", "follow": false})
	assert.Len(t, tailLines, 5, "tail must cap a one-task service at 5 lines")

	// A followed stream with until a few seconds ahead ends by itself: nothing stops it but the
	// agent's own deadline.
	followStart := time.Now()
	_, followEnd := setup.drain(t, map[string]any{
		"tail":   "1",
		"follow": true,
		"until":  time.Now().Add(3 * time.Second).Format(time.RFC3339Nano),
	})
	assert.Equal(t, "eof", followEnd.Reason)
	assert.Empty(t, followEnd.Code)
	assert.GreaterOrEqual(
		t,
		time.Since(followStart),
		3*time.Second,
		"the stream ended before until",
	)
}

// TestLogs_ServiceUnreadableDriver: a service whose explicit driver cannot be read back is
// refused before any line, as the container path does.
func TestLogs_ServiceUnreadableDriver(t *testing.T) {
	requireCluster(t)

	setup := newServiceLogsSetup(t, "svc-logs-nodriver", deployOpts{
		cmd: []string{"sleep", "3600"}, logDriver: "none",
	})

	_, end := setup.drain(t, nil)
	assert.Equal(t, "unsupported", end.Reason)
	assert.Equal(t, string(wire.ErrorCodeLogDriverUnsupported), string(end.Code))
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
