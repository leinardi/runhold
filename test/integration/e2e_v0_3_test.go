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
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/testenv"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const v3AlpineImage = "alpine:3.19"

// v3DistrolessImage is a genuinely shell-less image (FROM scratch, single static binary) used to
// test the real distroless/no-shell terminal path. Its default entrypoint blocks forever with no
// config needed, so it works as a deploy target with no Command override.
const v3DistrolessImage = "registry.k8s.io/pause:3.9"

// containerRegisterWait bounds how long a freshly (re-)enrolled agent's inventory snapshot takes
// to reach the controller. It's more generous than the shared inventoryWait because this file
// enrolls a fresh agent per subtest (one per TerminalConfig variant), and repeated Swarm
// service/task churn against a single DinD manager measurably slows each subsequent snapshot.
const containerRegisterWait = 60 * time.Second

// deployService creates a single-replica service running image with cmd, optionally with a
// non-default log driver. When cmd is set it is expected to end in a long sleep so the task
// stays Running for the duration of the test regardless of Swarm's restart policy.
func deployService(
	t *testing.T,
	cl *testenv.Cluster,
	baseName, image string,
	cmd []string,
	logDriver string,
) string {
	t.Helper()

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cl.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create Docker client for %s", cl.Manager.DockerHost)
	t.Cleanup(func() { _ = cli.Close() })

	replicas := uint64(1)
	taskSpec := swarm.TaskSpec{
		ContainerSpec: &swarm.ContainerSpec{Image: image, Command: cmd},
		// Every v0.3 test enrolls its agent against cluster.Manager.DockerHost only (see
		// setupTerminalController/launchAgent below), so a task scheduled onto a worker node
		// is invisible to that agent's local container list — it never appears in
		// /api/containers no matter how long waitControllerHasContainer polls. Pin to the
		// manager so scheduling is deterministic instead of failing ~2/3 of the time on this
		// 1-manager/2-worker test cluster.
		Placement: &swarm.Placement{Constraints: []string{"node.role==manager"}},
	}

	if logDriver != "" {
		taskSpec.LogDriver = &swarm.Driver{Name: logDriver}
	}

	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   testenv.ResourceName(cl.Spec.EnvID, baseName),
			Labels: map[string]string{testenv.LabelEnvID: cl.Spec.EnvID},
		},
		TaskTemplate: taskSpec,
		Mode: swarm.ServiceMode{
			Replicated: &swarm.ReplicatedService{Replicas: &replicas},
		},
	}

	resp, err := cli.ServiceCreate(t.Context(), spec, swarm.ServiceCreateOptions{})
	require.NoError(t, err, "create service %q", spec.Name)

	svcID := resp.ID
	t.Cleanup(func() {
		rmErr := cli.ServiceRemove(context.Background(), svcID)
		if rmErr != nil {
			t.Logf("cleanup: remove service %s: %v", svcID, rmErr)

			return
		}

		// Wait for Swarm to fully reap the service's tasks before returning: a task lingering
		// past ServiceRemove references a service row that will never exist in the next
		// subtest's fresh DB, which fails inventory-snapshot FK validation (tasks upsert before
		// containers — see hub.snapshotSteps) and can starve that subtest's container lookup.
		removeDeadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(removeDeadline) {
			tasks, listErr := cli.TaskList(context.Background(), swarm.TaskListOptions{
				Filters: filters.NewArgs(filters.Arg("service", svcID)),
			})
			if listErr == nil && len(tasks) == 0 {
				return
			}

			time.Sleep(300 * time.Millisecond)
		}

		t.Logf("cleanup: tasks for service %s did not clear within 20s", svcID)
	})

	return svcID
}

// waitContainerID polls the Docker engine directly until serviceID has a Running task with a
// container ID, and returns that container ID.
func waitContainerID(t *testing.T, cl *testenv.Cluster, serviceID string) string {
	t.Helper()

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cl.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err)
	defer func() { _ = cli.Close() }()

	var containerID string

	ok := poll(t, containerRegisterWait, func() bool {
		tasks, listErr := cli.TaskList(t.Context(), swarm.TaskListOptions{
			Filters: filters.NewArgs(filters.Arg("service", serviceID)),
		})
		if listErr != nil {
			return false
		}

		for _, task := range tasks {
			if task.Status.State == swarm.TaskStateRunning &&
				task.Status.ContainerStatus != nil &&
				task.Status.ContainerStatus.ContainerID != "" {
				containerID = task.Status.ContainerStatus.ContainerID

				return true
			}
		}

		return false
	})
	require.True(
		t,
		ok,
		"service %s: container did not reach running state within %s",
		serviceID,
		containerRegisterWait,
	)

	return containerID
}

// waitDockerLogsContain polls the container's raw Docker logs directly (bypassing Runhold)
// until substr appears, confirming the container has actually written the expected output.
func waitDockerLogsContain(t *testing.T, cl *testenv.Cluster, containerID, substr string) {
	t.Helper()

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cl.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err)
	defer func() { _ = cli.Close() }()

	ok := poll(t, containerRegisterWait, func() bool {
		reader, logErr := cli.ContainerLogs(t.Context(), containerID, container.LogsOptions{
			ShowStdout: true,
			Tail:       "all",
		})
		if logErr != nil {
			return false
		}
		defer func() { _ = reader.Close() }()

		data, readErr := io.ReadAll(reader)

		return readErr == nil && strings.Contains(string(data), substr)
	})
	require.True(
		t,
		ok,
		"container %s logs did not contain %q within %s",
		containerID,
		substr,
		containerRegisterWait,
	)
}

// waitControllerHasContainer polls the controller's own inventory until containerID has been
// collected by the agent.
func waitControllerHasContainer(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	ok := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		for _, item := range result.Items {
			if item.ContainerID == containerID {
				return true
			}
		}

		return false
	})
	require.True(
		t,
		ok,
		"container %s must appear in /api/containers within %s",
		containerID,
		containerRegisterWait,
	)
}

// newControllerWithTerminal spins up an in-process controller with passthrough-admin auth
// (like newController) but an explicit TerminalConfig, since newController hardcodes a
// disabled/zero-value one.
func newControllerWithTerminal(t *testing.T, termCfg config.TerminalConfig) *ctrlFixture {
	t.Helper()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{BootstrapToken: testBootstrapToken}
	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		termCfg,
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}
}

// setupTerminalController builds a controller+agent pair for a terminal test and waits until
// containerID has been collected into inventory.
func setupTerminalController(
	t *testing.T,
	termCfg config.TerminalConfig,
	containerID string,
) *ctrlFixture {
	t.Helper()

	fix := newControllerWithTerminal(t, termCfg)
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
	waitControllerHasContainer(t, fix, containerID)

	return fix
}

// terminalWSURL builds the /api/stream/terminal URL for containerID with the given extra query
// params (e.g. "cmd", "token").
func terminalWSURL(baseURL, containerID string, params url.Values) string {
	if params == nil {
		params = url.Values{}
	}

	params.Set("containerId", containerID)

	return "ws" + strings.TrimPrefix(baseURL, "http") + "/api/stream/terminal?" + params.Encode()
}

// termFrame mirrors the browser-facing terminal WS frame shapes (started/attached/stdout/exit/
// error/pong). Code is left raw since its JSON type differs between exit (number) and error
// (string).
type termFrame struct {
	Type            string          `json:"type"`
	SessionID       string          `json:"sessionId,omitempty"`
	AttachmentID    string          `json:"attachmentId,omitempty"`
	Shell           string          `json:"shell,omitempty"`
	Data            []byte          `json:"data,omitempty"`
	Reason          string          `json:"reason,omitempty"`
	Code            json.RawMessage `json:"code,omitempty"`
	Message         string          `json:"message,omitempty"`
	ReplayTruncated bool            `json:"replayTruncated,omitempty"`
}

func (f termFrame) exitCode() *int {
	if len(f.Code) == 0 || string(f.Code) == "null" {
		return nil
	}

	var code int
	if err := json.Unmarshal(f.Code, &code); err != nil {
		return nil
	}

	return &code
}

func (f termFrame) errorCode() string {
	var code string

	_ = json.Unmarshal(f.Code, &code)

	return code
}

// termClientFrame is a message the test sends to the terminal WS: stdin{data} or resize{cols,rows}.
type termClientFrame struct {
	Type string `json:"type"`
	Data []byte `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

// drainTerminalSession reads frames until an exit or error frame arrives, returning every frame
// seen and the concatenated stdout output.
func drainTerminalSession(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
) (frames []termFrame, output string) {
	t.Helper()

	for {
		var frame termFrame

		readErr := wsjson.Read(ctx, conn, &frame)
		require.NoError(t, readErr, "read terminal frame")

		frames = append(frames, frame)
		if len(frame.Data) > 0 {
			output += string(frame.Data)
		}

		if frame.Type == "exit" || frame.Type == "error" {
			return frames, output
		}
	}
}

// TestE2E_V0_3_Terminal covers the v0.3 browser terminal end to end: happy-path exec (stdout,
// exit code, resize), shell-probe exhaustion falling back to a custom command, RBAC and
// enabled-flag gating, and content-free audit records.
func TestE2E_V0_3_Terminal(t *testing.T) {
	requireCluster(t)

	svcID := deployService(
		t,
		cluster,
		"v3-term-sleep",
		v3AlpineImage,
		[]string{"sleep", "3600"},
		"",
	)
	containerID := waitContainerID(t, cluster, svcID)

	// happy_path, resize, and audit_records_no_io share one controller+agent: none of them need
	// a distinct TerminalConfig, and enrolling a fresh agent per subtest against the same DinD
	// manager under heavy Swarm churn measurably slows (and can starve) inventory registration.
	fix := setupTerminalController(t, config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/sh"},
		MaxSessionLifetime:  2 * time.Minute,
		MaxSessions:         8,
		MaxSessionsPerOwner: 8,
		MaxSessionsPerAgent: 8,
	}, containerID)

	t.Run("happy_path_echo_stdout_and_exit", func(subT *testing.T) {
		wsURL := terminalWSURL(fix.baseURL, containerID, url.Values{"cmd": {"/bin/echo hello"}})
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 15*time.Second)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
		require.NoError(subT, dialErr, "dial terminal WS")
		defer conn.CloseNow()

		frames, output := drainTerminalSession(subT, wsCtx, conn)
		require.NotEmpty(subT, frames)
		assert.Equal(subT, "started", frames[0].Type)
		assert.Equal(subT, "/bin/echo hello", frames[0].Shell)
		assert.Contains(subT, output, "hello")

		last := frames[len(frames)-1]
		assert.Equal(subT, "exit", last.Type)

		if assert.NotNil(subT, last.exitCode(), "exit code must be set") {
			assert.Equal(subT, 0, *last.exitCode())
		}
	})

	t.Run("resize_mid_session_does_not_break_stream", func(subT *testing.T) {
		wsURL := terminalWSURL(fix.baseURL, containerID, url.Values{"cmd": {"/bin/sleep 2"}})
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 15*time.Second)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
		require.NoError(subT, dialErr, "dial terminal WS")
		defer conn.CloseNow()

		var started termFrame
		require.NoError(subT, wsjson.Read(wsCtx, conn, &started))
		require.Equal(subT, "started", started.Type)

		writeErr := wsjson.Write(wsCtx, conn, termClientFrame{Type: "resize", Cols: 120, Rows: 40})
		require.NoError(subT, writeErr, "send resize frame")

		var exit termFrame

		for {
			var frame termFrame

			require.NoError(subT, wsjson.Read(wsCtx, conn, &frame))

			if frame.Type == "exit" {
				exit = frame

				break
			}
		}

		assert.Equal(subT, "exit", exit.Type)

		if assert.NotNil(subT, exit.exitCode(), "exit code must be set") {
			assert.Equal(subT, 0, *exit.exitCode())
		}
	})

	t.Run("shell_probe_exhausted_falls_back_to_custom_command", func(subT *testing.T) {
		// A genuinely shell-less image (registry.k8s.io/pause: FROM scratch, single static
		// binary, no /bin/sh at all) — the real distroless/no-shell case, not a simulation.
		distrolessSvcID := deployService(
			subT,
			cluster,
			"v3-term-distroless",
			v3DistrolessImage,
			nil,
			"",
		)
		distrolessContainerID := waitContainerID(subT, cluster, distrolessSvcID)

		distrolessFix := setupTerminalController(subT, config.TerminalConfig{
			Enabled:             true,
			DefaultShells:       []string{"/bin/bash", "/bin/sh"},
			MaxSessionLifetime:  2 * time.Minute,
			MaxSessions:         8,
			MaxSessionsPerOwner: 8,
			MaxSessionsPerAgent: 8,
		}, distrolessContainerID)

		probeURL := terminalWSURL(distrolessFix.baseURL, distrolessContainerID, nil)
		probeCtx, probeCancel := context.WithTimeout(subT.Context(), 15*time.Second)
		defer probeCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		probeConn, _, dialErr := websocket.Dial(probeCtx, probeURL, nil)
		require.NoError(subT, dialErr, "dial terminal WS")
		defer probeConn.CloseNow()

		var errFrame termFrame
		require.NoError(subT, wsjson.Read(probeCtx, probeConn, &errFrame))
		assert.Equal(subT, "error", errFrame.Type)
		assert.Equal(subT, string(wire.ErrorCodeShellNotFound), errFrame.errorCode())

		// The only binary present in this image is its own entrypoint. Recovering a session
		// here can't produce interesting stdout, but proves the custom-command path starts a
		// real exec process by literal path where every shell candidate just failed.
		cmdURL := terminalWSURL(
			distrolessFix.baseURL,
			distrolessContainerID,
			url.Values{"cmd": {"/pause"}},
		)
		cmdCtx, cmdCancel := context.WithTimeout(subT.Context(), 15*time.Second)
		defer cmdCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		cmdConn, _, dialErr2 := websocket.Dial(cmdCtx, cmdURL, nil)
		require.NoError(subT, dialErr2, "dial terminal WS with custom command")
		defer cmdConn.CloseNow()

		var started termFrame
		require.NoError(subT, wsjson.Read(cmdCtx, cmdConn, &started))
		assert.Equal(subT, "started", started.Type)
		assert.Equal(subT, "/pause", started.Shell)
	})

	t.Run("viewer_forbidden", func(subT *testing.T) {
		viewerTokFile := subT.TempDir() + "/viewer.token"
		adminTokFile := subT.TempDir() + "/admin.token"
		require.NoError(subT, os.WriteFile(viewerTokFile, []byte("term-viewer-tok"), 0o600))
		require.NoError(subT, os.WriteFile(adminTokFile, []byte("term-admin-tok"), 0o600))

		sqlDB, err := db.Open(subT.Context(), ":memory:")
		require.NoError(subT, err)
		subT.Cleanup(func() { _ = sqlDB.Close() })
		require.NoError(subT, db.Migrate(subT.Context(), sqlDB))

		queries := db.New(sqlDB)
		auditor := audit.New(queries)

		authCfg := config.AuthConfig{
			BootstrapToken: testBootstrapToken,
			Mode:           config.AuthModeAPITokens,
			APITokens: []config.APITokenAuthConfig{
				{Name: "viewer", Role: "viewer", TokenFile: viewerTokFile},
				{Name: "admin", Role: "admin", TokenFile: adminTokFile},
			},
		}

		srv := server.New(
			config.ServerConfig{},
			authCfg,
			config.ImageConfig{},
			config.TerminalConfig{
				Enabled:             true,
				DefaultShells:       []string{"/bin/sh"},
				MaxSessions:         8,
				MaxSessionsPerOwner: 8,
				MaxSessionsPerAgent: 8,
			},
			config.MaintenanceConfig{},
			config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
			config.NotificationsConfig{},
			config.MetricsConfig{},
			config.AgentsConfig{},
			config.TelemetryConfig{},
			nil,
			auditor,
			queries,
			registry.New(nil, 0),
		)
		testSrv := httptest.NewServer(srv.Handler())
		subT.Cleanup(testSrv.Close)

		wsURL := terminalWSURL(testSrv.URL, "irrelevant", url.Values{"token": {"term-viewer-tok"}})
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 10*time.Second)
		defer wsCancel()

		//nolint:bodyclose // resp is inspected directly on dial failure
		conn, resp, dialErr := websocket.Dial(wsCtx, wsURL, nil)
		require.Error(subT, dialErr, "viewer must be rejected before upgrade")

		if conn != nil {
			conn.CloseNow()
		}

		require.NotNil(subT, resp)
		assert.Equal(subT, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("disabled_forbidden", func(subT *testing.T) {
		fix := newControllerWithTerminal(subT, config.TerminalConfig{Enabled: false})

		wsURL := terminalWSURL(fix.baseURL, "irrelevant", nil)
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 10*time.Second)
		defer wsCancel()

		//nolint:bodyclose // resp is inspected directly on dial failure
		conn, resp, dialErr := websocket.Dial(wsCtx, wsURL, nil)
		require.Error(subT, dialErr, "disabled terminal must reject before upgrade")

		if conn != nil {
			conn.CloseNow()
		}

		require.NotNil(subT, resp)
		assert.Equal(subT, http.StatusForbidden, resp.StatusCode)

		body, readErr := io.ReadAll(resp.Body)
		require.NoError(subT, readErr)

		var errResp map[string]any
		require.NoError(subT, json.Unmarshal(body, &errResp))
		assert.Equal(subT, string(wire.ErrorCodeTerminalDisabled), errResp["code"])
	})

	t.Run("audit_records_no_io", func(subT *testing.T) {
		// The marker travels only over stdin/stdout (typed interactively), never through the
		// terminal.start Cmd/Candidates params that legitimately do get recorded as audit
		// metadata — this is what actually exercises D5's "never record PTY contents" guarantee.
		//
		// happy_path and resize (above) already opened their own terminal.start/terminal.end
		// pairs against this same shared fix/containerID, so "exactly one" must be scoped to
		// events created from this point on rather than counted across the whole fixture.
		sessionStart := time.Now().UTC()

		wsURL := terminalWSURL(fix.baseURL, containerID, nil)
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 15*time.Second)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
		require.NoError(subT, dialErr, "dial terminal WS")
		defer conn.CloseNow()

		var started termFrame
		require.NoError(subT, wsjson.Read(wsCtx, conn, &started))
		require.Equal(subT, "started", started.Type)
		require.Equal(subT, "/bin/sh", started.Shell)

		writeErr := wsjson.Write(
			wsCtx,
			conn,
			termClientFrame{Type: "stdin", Data: []byte("echo audit-secret-marker\n")},
		)
		require.NoError(subT, writeErr, "send stdin frame")

		var output string

		for !strings.Contains(output, "audit-secret-marker") {
			var frame termFrame
			require.NoError(subT, wsjson.Read(wsCtx, conn, &frame))
			require.Equal(subT, "stdout", frame.Type)
			output += string(frame.Data)
		}

		writeErr = wsjson.Write(wsCtx, conn, termClientFrame{Type: "stdin", Data: []byte("exit\n")})
		require.NoError(subT, writeErr, "send exit stdin frame")

		for {
			var frame termFrame
			require.NoError(subT, wsjson.Read(wsCtx, conn, &frame))

			if frame.Type == "exit" {
				break
			}
		}

		var startEvents, endEvents []db.AuditEvent

		ok := poll(subT, inventoryWait, func() bool {
			var listErr error

			startEvents, listErr = fix.queries.ListAuditEventsFiltered(
				subT.Context(),
				&db.AuditFilterParams{
					Action: "terminal.start",
					Since:  sessionStart,
					Limit:  10,
				},
			)
			if listErr != nil {
				return false
			}

			endEvents, listErr = fix.queries.ListAuditEventsFiltered(
				subT.Context(),
				&db.AuditFilterParams{
					Action: "terminal.end",
					Since:  sessionStart,
					Limit:  10,
				},
			)

			return listErr == nil && len(startEvents) == 1 && len(endEvents) == 1
		})
		require.True(
			subT,
			ok,
			"expected exactly one terminal.start and one terminal.end audit event",
		)

		allEvents := append(append([]db.AuditEvent{}, startEvents...), endEvents...)
		for _, evt := range allEvents {
			require.True(
				subT,
				evt.PrevState.Valid,
				"prev_state must be recorded for %s",
				evt.Action,
			)
			assert.NotContains(
				subT,
				evt.PrevState.String,
				"audit-secret-marker",
				"%s audit details must not contain session output",
				evt.Action,
			)

			var details map[string]any

			require.NoError(subT, json.Unmarshal([]byte(evt.PrevState.String), &details))

			_, hasData := details["data"]
			assert.False(
				subT,
				hasData,
				"%s audit details must not carry a raw data field",
				evt.Action,
			)
		}
	})
}

// TestE2E_V0_3_Logs covers the v0.3 log-stream improvements: tail=all beyond the default
// 100-line window, since/until range filtering, and unsupported-log-driver detection.
func TestE2E_V0_3_Logs(t *testing.T) {
	requireCluster(t)

	t.Run("tail_all_returns_more_than_default_100_lines", func(subT *testing.T) {
		script := `i=1; while [ "$i" -le 150 ]; do echo "line-$i"; i=$((i+1)); done; sleep 3600`
		svcID := deployService(
			subT,
			cluster,
			"v3-logs-tailall",
			v3AlpineImage,
			[]string{"/bin/sh", "-c", script},
			"",
		)
		containerID := waitContainerID(subT, cluster, svcID)

		fix := newController(subT, testBootstrapToken)
		agentID, rawToken := fix.enroll(subT, testBootstrapToken, cluster.Manager.Name)
		launchAgent(subT, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
		waitControllerHasContainer(subT, fix, containerID)

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), inventoryWait)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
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
			v3AlpineImage,
			[]string{"/bin/sh", "-c", script},
			"",
		)
		containerID := waitContainerID(subT, cluster, svcID)

		waitDockerLogsContain(subT, cluster, containerID, "after")

		fix := newController(subT, testBootstrapToken)
		agentID, rawToken := fix.enroll(subT, testBootstrapToken, cluster.Manager.Name)
		launchAgent(subT, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
		waitControllerHasContainer(subT, fix, containerID)

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), inventoryWait)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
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
			v3AlpineImage,
			[]string{"sleep", "3600"},
			"none",
		)
		containerID := waitContainerID(subT, cluster, svcID)

		fix := newController(subT, testBootstrapToken)
		agentID, rawToken := fix.enroll(subT, testBootstrapToken, cluster.Manager.Name)
		launchAgent(subT, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
		waitControllerHasContainer(subT, fix, containerID)

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"
		wsCtx, wsCancel := context.WithTimeout(subT.Context(), inventoryWait)
		defer wsCancel()

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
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
