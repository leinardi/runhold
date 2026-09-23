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
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// setupTerminalController builds a controller+agent pair for a terminal test and waits until
// containerID has been collected into inventory.
func setupTerminalController(
	t *testing.T,
	termCfg *config.TerminalConfig,
	containerID string,
) *ctrlFixture {
	t.Helper()

	fix, _ := newController(t, &controllerOpts{terminal: *termCfg})
	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)
	waitControllerHasContainer(t, fix, containerID)

	return fix
}

// terminalWSURL builds the /api/stream/terminal URL for containerID with the given extra query
// params (e.g. "cmd"). A "token" param names the API token withTicket requests the ticket as; it
// never reaches the upgrade.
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
	Tried           []termProbe     `json:"tried,omitempty"`
	Custom          bool            `json:"custom,omitempty"`
	Data            []byte          `json:"data,omitempty"`
	Reason          string          `json:"reason,omitempty"`
	Code            json.RawMessage `json:"code,omitempty"`
	Message         string          `json:"message,omitempty"`
	ReplayTruncated bool            `json:"replayTruncated,omitempty"`
}

// termProbe is one entry of a frame's shell probe trace.
type termProbe struct {
	Path  string `json:"path"`
	Found bool   `json:"found"`
}

func (f *termFrame) exitCode() *int {
	if len(f.Code) == 0 || string(f.Code) == "null" {
		return nil
	}

	var code int

	err := json.Unmarshal(f.Code, &code)
	if err != nil {
		return nil
	}

	return &code
}

func (f *termFrame) errorCode() string {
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

// TestTerminal_Session covers the v0.3 browser terminal end to end: happy-path exec (stdout,
// exit code, resize), shell-probe exhaustion falling back to a custom command, RBAC and
// enabled-flag gating, and content-free audit records.
func TestTerminal_Session(t *testing.T) {
	requireCluster(t)

	svcID := deployService(
		t,
		cluster,
		"v3-term-sleep",
		alpineImage,
		deployOpts{cmd: []string{"sleep", "3600"}},
	)
	containerID := waitContainerID(t, cluster, svcID)

	// happy_path, resize, and audit_records_no_io share one controller+agent: none of them need
	// a distinct TerminalConfig, and enrolling a fresh agent per subtest against the same DinD
	// manager under heavy Swarm churn measurably slows (and can starve) inventory registration.
	fix := setupTerminalController(t, &config.TerminalConfig{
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
		conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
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
		conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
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
			distrolessImage,
			deployOpts{},
		)
		distrolessContainerID := waitContainerID(subT, cluster, distrolessSvcID)

		distrolessFix := setupTerminalController(subT, &config.TerminalConfig{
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
		probeConn, _, dialErr := websocket.Dial(probeCtx, withTicket(probeCtx, subT, probeURL), nil)
		require.NoError(subT, dialErr, "dial terminal WS")

		defer probeConn.CloseNow()

		var errFrame termFrame
		require.NoError(subT, wsjson.Read(probeCtx, probeConn, &errFrame))
		assert.Equal(subT, "error", errFrame.Type)
		assert.Equal(subT, string(wire.ErrorCodeShellNotFound), errFrame.errorCode())
		// Every configured candidate was probed and none was found, in probe order.
		assert.Equal(subT, []termProbe{
			{Path: "/bin/bash", Found: false},
			{Path: "/bin/sh", Found: false},
		}, errFrame.Tried)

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
		cmdConn, _, dialErr2 := websocket.Dial(cmdCtx, withTicket(cmdCtx, subT, cmdURL), nil)
		require.NoError(subT, dialErr2, "dial terminal WS with custom command")

		defer cmdConn.CloseNow()

		var started termFrame
		require.NoError(subT, wsjson.Read(cmdCtx, cmdConn, &started))
		assert.Equal(subT, "started", started.Type)
		assert.Equal(subT, "/pause", started.Shell)
		assert.True(subT, started.Custom, "a custom command start is marked custom")
		assert.Empty(subT, started.Tried, "a custom command is not probed")
	})

	t.Run("viewer_forbidden", func(subT *testing.T) {
		viewerTokFile := subT.TempDir() + "/viewer.token"
		adminTokFile := subT.TempDir() + "/admin.token"
		require.NoError(subT, os.WriteFile(viewerTokFile, []byte("term-viewer-tok"), 0o600))
		require.NoError(subT, os.WriteFile(adminTokFile, []byte("term-admin-tok"), 0o600))

		viewerFix, _ := newController(subT, &controllerOpts{
			auth: &config.AuthConfig{
				BootstrapToken: testBootstrapToken,
				Mode:           config.AuthModeAPITokens,
				APITokens: []config.APITokenAuthConfig{
					{Name: "viewer", Role: "viewer", TokenFile: viewerTokFile},
					{Name: "admin", Role: "admin", TokenFile: adminTokFile},
				},
			},
			terminal: config.TerminalConfig{
				Enabled:             true,
				DefaultShells:       []string{"/bin/sh"},
				MaxSessions:         8,
				MaxSessionsPerOwner: 8,
				MaxSessionsPerAgent: 8,
			},
		})

		wsURL := terminalWSURL(
			viewerFix.baseURL,
			"irrelevant",
			url.Values{"token": {"term-viewer-tok"}},
		)

		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 10*time.Second)
		defer wsCancel()

		//nolint:bodyclose // resp is inspected directly on dial failure
		conn, resp, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
		require.Error(subT, dialErr, "viewer must be rejected before upgrade")

		if conn != nil {
			conn.CloseNow()
		}

		require.NotNil(subT, resp)
		assert.Equal(subT, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("disabled_forbidden", func(subT *testing.T) {
		disabledFix, _ := newController(
			subT,
			&controllerOpts{terminal: config.TerminalConfig{Enabled: false}},
		)

		wsURL := terminalWSURL(disabledFix.baseURL, "irrelevant", nil)

		wsCtx, wsCancel := context.WithTimeout(subT.Context(), 10*time.Second)
		defer wsCancel()

		//nolint:bodyclose // resp is inspected directly on dial failure
		conn, resp, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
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
		conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, subT, wsURL), nil)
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
