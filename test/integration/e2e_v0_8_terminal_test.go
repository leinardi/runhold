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
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// Two admin API tokens, not passthrough admin: ownership is per identity, and the not_owner path
// cannot be exercised at all with a single fixed identity. Both are admins — terminal access is
// admin-only to begin with, so what separates them here is who owns the session, not their role.
const (
	v8OwnerToken = "v8-term-owner-tok"
	v8OtherToken = "v8-term-other-tok"
	v8OwnerActor = "term-owner"
	v8OtherActor = "term-other"
)

const (
	// v8WSTimeout bounds one subtest's socket traffic. Generous: every read here is expected to
	// be answered by a real exec on a DinD node.
	v8WSTimeout = 60 * time.Second

	// v8IdleTimeout is the max_idle a real deployment would set in minutes, shortened so the
	// timeout is observable inside a test.
	v8IdleTimeout = 5 * time.Second

	// v8InspectInterval paces the unrelated action driven against the agent while a terminal
	// reader is stuck. Frequent enough to overlap the stall, slow enough not to be a busy loop.
	v8InspectInterval = 100 * time.Millisecond

	// v8AckSettle covers the gap between the handler writing a frame to the socket and
	// acknowledging it. A displaced attachment is told why it was displaced only when it is
	// caught up, so a takeover racing that acknowledgement would abort the socket silently and
	// prove nothing about the reason the browser is supposed to receive.
	v8AckSettle = 250 * time.Millisecond
)

// v8TerminalConfig is the shared terminal policy: no idle timeout (sessions survive a detach for
// the whole test), a lifetime long enough to outlast the suite, and limits high enough that no
// subtest trips them.
func v8TerminalConfig() config.TerminalConfig {
	return config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/sh"},
		MaxSessionLifetime:  10 * time.Minute,
		MaxSessions:         8,
		MaxSessionsPerOwner: 8,
		MaxSessionsPerAgent: 8,
	}
}

// newV8Controller builds a controller with two admin API tokens and returns the server itself
// alongside the fixture: the shutdown subtest needs StopTerminal, which no HTTP route exposes.
//
//nolint:gocritic // hugeParam: by-value config mirrors server.New and every other test fixture
func newV8Controller(t *testing.T, termCfg config.TerminalConfig) (*ctrlFixture, *server.Server) {
	t.Helper()

	ownerFile := filepath.Join(t.TempDir(), "owner.token")
	otherFile := filepath.Join(t.TempDir(), "other.token")
	require.NoError(t, os.WriteFile(ownerFile, []byte(v8OwnerToken), 0o600))
	require.NoError(t, os.WriteFile(otherFile, []byte(v8OtherToken), 0o600))

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.Migrate(t.Context(), sqlDB), "migrate DB")

	queries := db.New(sqlDB)
	authCfg := config.AuthConfig{
		BootstrapToken: testBootstrapToken,
		Mode:           config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: v8OwnerActor, Role: "admin", TokenFile: ownerFile},
			{Name: v8OtherActor, Role: "admin", TokenFile: otherFile},
		},
	}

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
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}, srv
}

// setupV8Terminal builds a controller+agent pair and waits until containerID is in inventory.
//
//nolint:gocritic // hugeParam: see newV8Controller
func setupV8Terminal(
	t *testing.T,
	termCfg config.TerminalConfig,
	containerID string,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	fix, srv := newV8Controller(t, termCfg)
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	ok := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		if v8Do(t, fix, http.MethodGet, "/api/containers", v8OwnerToken, &result) != http.StatusOK {
			return false
		}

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
		"container %s must reach inventory within %s",
		containerID,
		containerRegisterWait,
	)

	return fix, srv
}

// v8Do performs a request as the given API-token identity and returns its status code, decoding a
// 200 response into out when one is wanted.
func v8Do(t *testing.T, fix *ctrlFixture, method, path, token string, out any) int {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, fix.baseURL+path, http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := fix.client.Do(req)
	require.NoError(t, err, "%s %s", method, path)

	defer func() { _ = resp.Body.Close() }()

	if out != nil && resp.StatusCode == http.StatusOK {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(out), "decode %s %s", method, path)
	}

	return resp.StatusCode
}

// v8DialStart opens a new session on containerID as the owning identity.
func v8DialStart(
	t *testing.T,
	ctx context.Context,
	fix *ctrlFixture,
	containerID string,
) *websocket.Conn {
	t.Helper()

	wsURL := terminalWSURL(fix.baseURL, containerID, url.Values{"token": {v8OwnerToken}})

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(ctx, wsURL, nil)
	require.NoError(t, dialErr, "dial terminal WS")

	return conn
}

// v8DialAttach re-attaches to sessionID. previousAttachmentID names the attachment the caller
// believes it held; takeover claims a live attachment that belongs to someone else's socket.
func v8DialAttach(
	t *testing.T,
	ctx context.Context,
	fix *ctrlFixture,
	token, sessionID, previousAttachmentID string,
	takeover bool,
) *websocket.Conn {
	t.Helper()

	params := url.Values{"token": {token}, "sessionId": {sessionID}}
	if previousAttachmentID != "" {
		params.Set("previousAttachmentId", previousAttachmentID)
	}

	if takeover {
		params.Set("takeover", "true")
	}

	wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") +
		"/api/stream/terminal?" + params.Encode()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(ctx, wsURL, nil)
	require.NoError(t, dialErr, "dial terminal WS in attach mode")

	return conn
}

func v8ReadFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) termFrame {
	t.Helper()

	var frame termFrame

	require.NoError(t, wsjson.Read(ctx, conn, &frame), "read terminal frame")

	return frame
}

// v8ExpectFrame reads until a frame of type want arrives. A session that ends or fails on the way
// is a test failure reported with the reason it carried, rather than a read timeout.
func v8ExpectFrame(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	want string,
) termFrame {
	t.Helper()

	for {
		frame := v8ReadFrame(t, ctx, conn)
		if frame.Type == want {
			return frame
		}

		if frame.Type == "exit" || frame.Type == "error" {
			require.FailNowf(t, "terminal session ended early",
				"waiting for %q, got %q (reason=%q code=%q message=%q)",
				want, frame.Type, frame.Reason, frame.errorCode(), frame.Message)
		}
	}
}

// v8Type sends one stdin chunk, exactly as a browser does.
func v8Type(t *testing.T, ctx context.Context, conn *websocket.Conn, input string) {
	t.Helper()

	writeErr := wsjson.Write(ctx, conn, termClientFrame{Type: "stdin", Data: []byte(input)})
	require.NoError(t, writeErr, "send stdin frame")
}

// v8WaitOutput accumulates stdout until substr shows up.
func v8WaitOutput(t *testing.T, ctx context.Context, conn *websocket.Conn, substr string) string {
	t.Helper()

	var out strings.Builder

	for !strings.Contains(out.String(), substr) {
		frame := v8ReadFrame(t, ctx, conn)
		require.NotEqual(t, "exit", frame.Type, "session ended before %q appeared", substr)
		require.NotEqual(t, "error", frame.Type, "session failed before %q appeared", substr)

		out.Write(frame.Data)
	}

	return out.String()
}

// v8InspectOnce dispatches one inspect.container through the agent and reports what went wrong,
// or "" when it completed. It reports rather than asserts because it runs off the test goroutine.
func v8InspectOnce(ctx context.Context, fix *ctrlFixture, containerID string) string {
	path := fix.baseURL + "/api/containers/" + containerID + "/inspect"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, http.NoBody)
	if err != nil {
		return "build inspect request: " + err.Error()
	}

	req.Header.Set("Authorization", "Bearer "+v8OwnerToken)

	resp, err := fix.client.Do(req)
	if err != nil {
		return "inspect container: " + err.Error()
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "inspect container status " + strconv.Itoa(resp.StatusCode)
	}

	return ""
}

// v8Sessions lists the controller's live sessions as the given identity.
func v8Sessions(t *testing.T, fix *ctrlFixture, token string) []v8SessionJSON {
	t.Helper()

	var list struct {
		Items []v8SessionJSON `json:"items"`
	}

	require.Equal(t, http.StatusOK,
		v8Do(t, fix, http.MethodGet, "/api/terminal/sessions", token, &list),
		"list terminal sessions")

	return list.Items
}

// v8SessionJSON is the subset of a listed session this file asserts on.
type v8SessionJSON struct {
	SessionID string `json:"sessionId"`
	State     string `json:"state"`
}

// v8SessionState returns the listed state of sessionID, or "" when it is no longer live.
func v8SessionState(t *testing.T, fix *ctrlFixture, sessionID string) string {
	t.Helper()

	for _, item := range v8Sessions(t, fix, v8OwnerToken) {
		if item.SessionID == sessionID {
			return item.State
		}
	}

	return ""
}

// v8WaitSessionState polls until sessionID reports want ("" for gone).
func v8WaitSessionState(t *testing.T, fix *ctrlFixture, sessionID, want string) {
	t.Helper()

	var last string

	ok := poll(t, inventoryWait, func() bool {
		last = v8SessionState(t, fix, sessionID)

		return last == want
	})
	require.True(t, ok, "session %s state = %q, want %q", sessionID, last, want)
}

// v8EndSession ends a session over the REST endpoint, as the Settings list and the drawer's
// "End session" button do, and does not return until the controller has finished with it.
//
// Waiting matters for more than tidiness: every subtest shares one container and one fixture, and
// terminal.end is written asynchronously through the manager's audit queue. A subtest that
// returned while its own end record was still in flight would leak that record into the next
// subtest's audit window, where nothing distinguishes it — terminal.end records no session ID.
func v8EndSession(t *testing.T, fix *ctrlFixture, token, containerID, sessionID string) {
	t.Helper()

	since := time.Now().UTC()

	status := v8Do(t, fix, http.MethodDelete, "/api/terminal/sessions/"+sessionID, token, nil)
	require.Equal(t, http.StatusNoContent, status, "end terminal session %s", sessionID)

	v8WaitSessionState(t, fix, sessionID, "")

	ok := poll(t, inventoryWait, func() bool {
		return len(v8AuditEvents(t, fix, containerID, "terminal.end", since)) > 0
	})
	require.True(
		t,
		ok,
		"terminal.end for session %s must land before the subtest returns",
		sessionID,
	)
}

// v8AuditEvents returns the recorded events for one terminal action against containerID.
func v8AuditEvents(
	t *testing.T,
	fix *ctrlFixture,
	containerID, action string,
	since time.Time,
) []db.AuditEvent {
	t.Helper()

	events, err := fix.queries.ListAuditEventsFiltered(t.Context(), &db.AuditFilterParams{
		Action:   action,
		TargetID: containerID,
		Since:    since,
		Limit:    50,
	})
	require.NoError(t, err, "list %s audit events", action)

	return events
}

// v8SessionAuditEvents narrows v8AuditEvents to the records one session produced. Every terminal
// action except terminal.end names its session in the details, and the container is shared by
// every subtest, so the session ID is what makes an assertion about this session.
func v8SessionAuditEvents(
	t *testing.T,
	fix *ctrlFixture,
	containerID, action, sessionID string,
	since time.Time,
) []db.AuditEvent {
	t.Helper()

	events := v8AuditEvents(t, fix, containerID, action, since)
	matched := make([]db.AuditEvent, 0, len(events))

	for idx := range events {
		details := v8AuditDetails(t, &events[idx])
		if recorded, _ := details["sessionId"].(string); recorded == sessionID {
			matched = append(matched, events[idx])
		}
	}

	return matched
}

// v8AuditDetails parses one event's recorded details.
func v8AuditDetails(t *testing.T, evt *db.AuditEvent) map[string]any {
	t.Helper()

	require.True(t, evt.PrevState.Valid, "details must be recorded for %s", evt.Action)

	var details map[string]any

	require.NoError(t, json.Unmarshal([]byte(evt.PrevState.String), &details))

	return details
}

// v8WaitAuditReason waits for an audit event of the given action whose recorded reason matches,
// and returns its details. terminal.detach and terminal.end go through the manager's audit queue,
// so they land shortly after the socket has already seen the outcome.
//
// sessionID narrows the search to one session's records; pass "" for terminal.end, which by design
// records no session ID. That is safe only because v8EndSession does not return until the ended
// session's record has landed, so no earlier subtest's end can still be in flight.
func v8WaitAuditReason(
	t *testing.T,
	fix *ctrlFixture,
	containerID, action, sessionID, wantReason string,
	since time.Time,
) map[string]any {
	t.Helper()

	var found map[string]any

	ok := poll(t, inventoryWait, func() bool {
		var events []db.AuditEvent
		if sessionID == "" {
			events = v8AuditEvents(t, fix, containerID, action, since)
		} else {
			events = v8SessionAuditEvents(t, fix, containerID, action, sessionID, since)
		}

		for idx := range events {
			details := v8AuditDetails(t, &events[idx])
			if reason, _ := details["reason"].(string); reason == wantReason {
				found = details

				return true
			}
		}

		return false
	})
	require.True(t, ok, "expected a %s audit record with reason %q", action, wantReason)

	return found
}

// TestE2E_V0_8_Terminal covers resumable terminal sessions end to end: detach and resume with
// replay, attach fencing and takeover, ownership, the operator end action, the audit contract, a
// browser that stops reading, the idle timeout, and controller shutdown.
func TestE2E_V0_8_Terminal(t *testing.T) {
	requireCluster(t)

	svcID := deployService(
		t,
		cluster,
		"v8-term-sleep",
		v3AlpineImage,
		[]string{"sleep", "3600"},
		"",
	)
	containerID := waitContainerID(t, cluster, svcID)

	// One controller+agent for every subtest that shares a policy: enrolling a fresh agent per
	// subtest against the same DinD manager measurably slows inventory registration (see the
	// same note in e2e_v0_3_test.go).
	fix, srv := setupV8Terminal(t, v8TerminalConfig(), containerID)

	t.Run("detach_and_resume_replays_recent_output", func(subT *testing.T) {
		v8TestDetachResume(subT, fix, containerID)
	})

	t.Run("takeover_supersedes_the_live_attachment", func(subT *testing.T) {
		v8TestTakeover(subT, fix, containerID)
	})

	t.Run("another_identity_cannot_attach", func(subT *testing.T) {
		v8TestNotOwner(subT, fix, containerID)
	})

	t.Run("end_session_exits_the_socket_and_records_the_stop", func(subT *testing.T) {
		v8TestEndSession(subT, fix, containerID)
	})

	t.Run("audit_trail_covers_every_step_without_pty_contents", func(subT *testing.T) {
		v8TestAuditTrail(subT, fix, containerID)
	})

	t.Run("slow_reader_detaches_without_blocking_the_agent", func(subT *testing.T) {
		v8TestSlowReader(subT, fix, containerID)
	})

	t.Run("idle_timeout_ends_the_session", func(subT *testing.T) {
		v8TestIdleTimeout(subT, containerID)
	})

	// Last on purpose: it closes the shared controller's terminal manager, after which no other
	// subtest could start a session on this fixture.
	t.Run("controller_shutdown_ends_live_sessions", func(subT *testing.T) {
		v8TestControllerShutdown(subT, fix, srv, containerID)
	})
}

// v8TestDetachResume covers the core promise: closing the socket detaches rather than kills, and
// reattaching with the previous attachment ID replays what the terminal missed.
func v8TestDetachResume(t *testing.T, fix *ctrlFixture, containerID string) {
	const marker = "v8-resume-marker"

	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	conn := v8DialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")
	require.NotEmpty(t, started.SessionID)
	require.NotEmpty(t, started.AttachmentID)
	assert.Equal(t, "/bin/sh", started.Shell)

	v8Type(t, ctx, conn, "echo "+marker+"\n")
	v8WaitOutput(t, ctx, conn, marker)

	require.NoError(t, conn.Close(websocket.StatusNormalClosure, "detach"))

	resumed := v8DialAttach(
		t,
		ctx,
		fix,
		v8OwnerToken,
		started.SessionID,
		started.AttachmentID,
		false,
	)
	defer resumed.CloseNow()

	attached := v8ExpectFrame(t, ctx, resumed, "attached")
	assert.Equal(t, started.SessionID, attached.SessionID, "resume must keep the same session")
	assert.NotEqual(
		t,
		started.AttachmentID,
		attached.AttachmentID,
		"each attach is a new attachment",
	)
	assert.Equal(t, "/bin/sh", attached.Shell)
	assert.False(t, attached.ReplayTruncated, "a few lines cannot overrun the 256 KiB log")

	replay := v8WaitOutput(t, ctx, resumed, marker)
	assert.Contains(t, replay, marker, "the resumed attachment must replay the buffered output")

	v8EndSession(t, fix, v8OwnerToken, containerID, started.SessionID)
}

// v8TestTakeover covers attach fencing: a second connection is refused unless it says takeover,
// the displaced socket is told why, and a retry naming the aborted attachment learns the reason
// instead of silently attaching.
func v8TestTakeover(t *testing.T, fix *ctrlFixture, containerID string) {
	const marker = "v8-takeover-ready"

	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	first := v8DialStart(t, ctx, fix, containerID)
	defer first.CloseNow()

	started := v8ExpectFrame(t, ctx, first, "started")

	// Quiesce the stream before displacing this attachment: the exit reason reaches a displaced
	// reader only while it is caught up with what the session has already sent.
	v8Type(t, ctx, first, "echo "+marker+"\n")
	v8WaitOutput(t, ctx, first, marker)
	time.Sleep(v8AckSettle)

	blocked := v8DialAttach(t, ctx, fix, v8OwnerToken, started.SessionID, "", false)
	defer blocked.CloseNow()

	refused := v8ExpectFrame(t, ctx, blocked, "error")
	assert.Equal(t, "already_attached", refused.errorCode())

	taker := v8DialAttach(t, ctx, fix, v8OwnerToken, started.SessionID, "", true)
	defer taker.CloseNow()

	attached := v8ExpectFrame(t, ctx, taker, "attached")
	assert.Equal(t, started.SessionID, attached.SessionID)

	superseded := v8ExpectFrame(t, ctx, first, "exit")
	assert.Equal(t, "superseded", superseded.Reason, "the displaced socket must be told why")

	stale := v8DialAttach(t, ctx, fix, v8OwnerToken, started.SessionID, started.AttachmentID, false)
	defer stale.CloseNow()

	staleErr := v8ExpectFrame(t, ctx, stale, "error")
	assert.Equal(t, "superseded", staleErr.errorCode(),
		"a retry with the aborted attachment must learn why it was aborted")

	v8EndSession(t, fix, v8OwnerToken, containerID, started.SessionID)
}

// v8TestNotOwner covers ownership: another admin sees the session and may end it, but cannot
// attach to it, not even with takeover.
func v8TestNotOwner(t *testing.T, fix *ctrlFixture, containerID string) {
	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	conn := v8DialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")

	other := v8DialAttach(t, ctx, fix, v8OtherToken, started.SessionID, "", true)
	defer other.CloseNow()

	refused := v8ExpectFrame(t, ctx, other, "error")
	assert.Equal(t, "not_owner", refused.errorCode(),
		"takeover must not cross identities")

	visible := false

	for _, item := range v8Sessions(t, fix, v8OtherToken) {
		if item.SessionID == started.SessionID {
			visible = true
		}
	}

	assert.True(t, visible, "ownership limits who may attach, not who may see the session")

	// And ending is the other half of that contract: any admin may end a session they cannot
	// attach to, which is what makes an abandoned session recoverable.
	v8EndSession(t, fix, v8OtherToken, containerID, started.SessionID)

	exit := v8ExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "ended_by_operator", exit.Reason)
}

// v8TestEndSession covers the operator end action: the attached socket exits with
// ended_by_operator, and the audit trail records both the request and the end the agent confirmed.
func v8TestEndSession(t *testing.T, fix *ctrlFixture, containerID string) {
	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	conn := v8DialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")

	v8EndSession(t, fix, v8OwnerToken, containerID, started.SessionID)

	exit := v8ExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "ended_by_operator", exit.Reason)

	details := v8WaitAuditReason(
		t,
		fix,
		containerID,
		"terminal.end",
		"",
		"ended_by_operator",
		since,
	)
	stopped, _ := details["agentReportedStopped"].(bool)
	assert.True(t, stopped, "the agent confirmed the stop, so the record must say so")

	requests := v8SessionAuditEvents(
		t,
		fix,
		containerID,
		"terminal.end_requested",
		started.SessionID,
		since,
	)
	require.Len(t, requests, 1, "the caller who asked must be recorded, once")
	assert.Equal(t, v8OwnerActor, requests[0].Actor)
}

// v8TestAuditTrail covers the audit contract for a whole session life: every step is recorded, and
// nothing that traveled over the PTY is.
func v8TestAuditTrail(t *testing.T, fix *ctrlFixture, containerID string) {
	// The marker travels only over stdin/stdout, never through the terminal.start params that
	// legitimately are recorded — which is what makes it a real test of "no PTY contents".
	const marker = "v8-audit-secret-marker"

	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	conn := v8DialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")

	v8Type(t, ctx, conn, "echo "+marker+"\n")
	v8WaitOutput(t, ctx, conn, marker)
	require.NoError(t, conn.Close(websocket.StatusNormalClosure, "detach"))

	// The detach has to be applied before the resume is dialed. A resume that overtakes it is
	// admitted as the same client replacing its own attachment, which is one attach event and no
	// terminal.detach at all — a correct outcome, but not the sequence this subtest is about.
	v8WaitSessionState(t, fix, started.SessionID, "detached")

	resumed := v8DialAttach(
		t,
		ctx,
		fix,
		v8OwnerToken,
		started.SessionID,
		started.AttachmentID,
		false,
	)
	defer resumed.CloseNow()

	v8ExpectFrame(t, ctx, resumed, "attached")
	v8EndSession(t, fix, v8OwnerToken, containerID, started.SessionID)

	// Presence, not order: terminal.detach and terminal.end are written through the manager's
	// audit queue while terminal.start, terminal.attach and terminal.end_requested are written
	// synchronously, so the rows can land interleaved even though the events did not.
	//
	// Every step except terminal.end names its session, and the container is shared with every
	// other subtest, so the ones that can be attributed are.
	steps := []string{
		"terminal.start",
		"terminal.detach",
		"terminal.attach",
		"terminal.end_requested",
		"terminal.end",
	}

	for _, action := range steps {
		v8AssertAuditStep(t, fix, containerID, action, started.SessionID, since, marker)
	}
}

// v8AssertAuditStep waits for one recorded step of a session and checks it carries no PTY
// contents. sessionID scopes the search wherever the record names its session.
func v8AssertAuditStep(
	t *testing.T,
	fix *ctrlFixture,
	containerID, action, sessionID string,
	since time.Time,
	marker string,
) {
	t.Helper()

	scope := sessionID
	if action == "terminal.end" {
		// terminal.end records no session ID by design; v8EndSession has already waited for this
		// session's row, and every earlier subtest waited for its own, so the window is this
		// session's alone.
		scope = ""
	}

	var events []db.AuditEvent

	ok := poll(t, inventoryWait, func() bool {
		if scope == "" {
			events = v8AuditEvents(t, fix, containerID, action, since)
		} else {
			events = v8SessionAuditEvents(t, fix, containerID, action, scope, since)
		}

		return len(events) > 0
	})
	require.True(t, ok, "expected at least one %s audit record for session %s", action, sessionID)

	for idx := range events {
		evt := &events[idx]
		assert.NotContains(t, evt.PrevState.String, marker,
			"%s details must not contain session output", action)

		details := v8AuditDetails(t, evt)
		_, hasData := details["data"]
		assert.False(t, hasData, "%s details must not carry a raw data field", action)
	}
}

// v8TestSlowReader covers the case the non-blocking hub routing exists for: a browser that stops
// reading while output floods must cost its own attachment and nothing else on that agent.
func v8TestSlowReader(t *testing.T, fix *ctrlFixture, containerID string) {
	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	conn := v8DialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")

	// From here the test never reads this socket again: yes(1) outruns the 256 KiB output log
	// within seconds, so the attachment falls out of the replay window.
	v8Type(t, ctx, conn, "yes v8-slow-reader\n")

	// Unrelated work through the same agent, driven for as long as the reader is stuck rather
	// than once before and once after: the claim is that a saturated terminal sink never delays
	// another action on that agent's socket, and only an overlapping call can show it.
	stopInspect := make(chan struct{})
	inspectDone := make(chan struct{})
	inspectFailure := make(chan string, 1)

	go func() {
		defer close(inspectDone)

		// Plain requests rather than the v8Do helper: a require failure inside this goroutine
		// would abandon it mid-flight instead of failing the test cleanly.
		for {
			select {
			case <-stopInspect:
				return
			case <-time.After(v8InspectInterval):
			}

			failure := v8InspectOnce(ctx, fix, containerID)
			if failure != "" {
				select {
				case inspectFailure <- failure:
				default:
				}

				return
			}
		}
	}()

	details := v8WaitAuditReason(
		t,
		fix,
		containerID,
		"terminal.detach",
		started.SessionID,
		"slow_client",
		since,
	)
	assert.Equal(t, started.SessionID, details["sessionId"])

	close(stopInspect)
	<-inspectDone

	select {
	case failure := <-inspectFailure:
		assert.Empty(t, failure,
			"an unrelated action must keep completing while a terminal reader is stuck")
	default:
	}

	assert.Equal(t, "detached", v8SessionState(t, fix, started.SessionID),
		"a dropped reader detaches its session, it does not end it")

	v8EndSession(t, fix, v8OwnerToken, containerID, started.SessionID)
}

// v8TestIdleTimeout covers max_idle on its own controller: the policy is load-time configuration,
// so it cannot be varied on the shared fixture.
func v8TestIdleTimeout(t *testing.T, containerID string) {
	cfg := v8TerminalConfig()
	cfg.MaxIdle = v8IdleTimeout

	idleFix, _ := setupV8Terminal(t, cfg, containerID)

	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	since := time.Now().UTC()

	conn := v8DialStart(t, ctx, idleFix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")
	require.NotEmpty(t, started.SessionID)

	// Nothing is typed: idle is measured from the attach, so the session ends on its own.
	exit := v8ExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "idle_timeout", exit.Reason)

	v8WaitAuditReason(t, idleFix, containerID, "terminal.end", "", "idle_timeout", since)
}

// v8TestControllerShutdown covers the shutdown path: every live session is ended through the agent
// before the controller forgets it, and the record says the agent confirmed the stop.
func v8TestControllerShutdown(
	t *testing.T,
	fix *ctrlFixture,
	srv *server.Server,
	containerID string,
) {
	ctx, cancel := context.WithTimeout(t.Context(), v8WSTimeout)
	defer cancel()

	conn := v8DialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := v8ExpectFrame(t, ctx, conn, "started")
	require.NotEmpty(t, started.SessionID)

	since := time.Now().UTC()

	// The same budget cmd/controller gives it during shutdownServer.
	stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer stopCancel()

	srv.StopTerminal(stopCtx)

	exit := v8ExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "controller_shutdown", exit.Reason)

	details := v8WaitAuditReason(
		t,
		fix,
		containerID,
		"terminal.end",
		"",
		"controller_shutdown",
		since,
	)
	stopped, _ := details["agentReportedStopped"].(bool)
	assert.True(t, stopped, "the agent confirmed the stop, so the record must say so")
}
