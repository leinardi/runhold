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
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Two admin API tokens, not passthrough admin: ownership is per identity, and the not_owner path
// cannot be exercised at all with a single fixed identity. Both are admins — terminal access is
// admin-only to begin with, so what separates them here is who owns the session, not their role.
const (
	sessionOwnerToken = "session-term-owner-tok"
	sessionOtherToken = "session-term-other-tok"
	sessionOwnerActor = "term-owner"
	sessionOtherActor = "term-other"
)

const (
	// sessionWSTimeout bounds one subtest's socket traffic. Generous: every read here is expected to
	// be answered by a real exec on a DinD node.
	sessionWSTimeout = 60 * time.Second

	// sessionIdleTimeout is the max_idle a real deployment would set in minutes, shortened so the
	// timeout is observable inside a test.
	sessionIdleTimeout = 5 * time.Second

	// sessionInspectInterval paces the unrelated action driven against the agent while a terminal
	// reader is stuck. Frequent enough to overlap the stall, slow enough not to be a busy loop.
	sessionInspectInterval = 100 * time.Millisecond

	// sessionAckSettle covers the gap between the handler writing a frame to the socket and
	// acknowledging it. A displaced attachment is told why it was displaced only when it is
	// caught up, so a takeover racing that acknowledgement would abort the socket silently and
	// prove nothing about the reason the browser is supposed to receive.
	sessionAckSettle = 250 * time.Millisecond
)

// sessionTerminalConfig is the shared terminal policy: no idle timeout (sessions survive a detach for
// the whole test), a lifetime long enough to outlast the suite, and limits high enough that no
// subtest trips them.
func sessionTerminalConfig() config.TerminalConfig {
	return config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/sh"},
		MaxSessionLifetime:  10 * time.Minute,
		MaxSessions:         8,
		MaxSessionsPerOwner: 8,
		MaxSessionsPerAgent: 8,
	}
}

// setupSessionTerminal builds a controller+agent pair and waits until containerID is in inventory.
//
//nolint:gocritic // hugeParam: see newSessionController
func setupSessionTerminal(
	t *testing.T,
	termCfg config.TerminalConfig,
	containerID string,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	fix, srv := newSessionController(t, termCfg)
	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	ok := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		if sessionDo(
			t,
			fix,
			http.MethodGet,
			"/api/containers",
			sessionOwnerToken,
			&result,
		) != http.StatusOK {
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

// sessionDo performs a request as the given API-token identity and returns its status code, decoding a
// 200 response into out when one is wanted.
func sessionDo(t *testing.T, fix *ctrlFixture, method, path, token string, out any) int {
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

// sessionDialStart opens a new session on containerID as the owning identity.
func sessionDialStart(
	t *testing.T,
	ctx context.Context,
	fix *ctrlFixture,
	containerID string,
) *websocket.Conn {
	t.Helper()

	wsURL := terminalWSURL(fix.baseURL, containerID, url.Values{"token": {sessionOwnerToken}})

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(ctx, withTicket(ctx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial terminal WS")

	return conn
}

// sessionDialAttach re-attaches to sessionID. previousAttachmentID names the attachment the caller
// believes it held; takeover claims a live attachment that belongs to someone else's socket.
func sessionDialAttach(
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
	conn, _, dialErr := websocket.Dial(ctx, withTicket(ctx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial terminal WS in attach mode")

	return conn
}

func sessionReadFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) termFrame {
	t.Helper()

	var frame termFrame

	require.NoError(t, wsjson.Read(ctx, conn, &frame), "read terminal frame")

	return frame
}

// sessionExpectFrame reads until a frame of type want arrives. A session that ends or fails on the way
// is a test failure reported with the reason it carried, rather than a read timeout.
func sessionExpectFrame(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	want string,
) termFrame {
	t.Helper()

	for {
		frame := sessionReadFrame(t, ctx, conn)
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

// sessionType sends one stdin chunk, exactly as a browser does.
func sessionType(t *testing.T, ctx context.Context, conn *websocket.Conn, input string) {
	t.Helper()

	writeErr := wsjson.Write(ctx, conn, termClientFrame{Type: "stdin", Data: []byte(input)})
	require.NoError(t, writeErr, "send stdin frame")
}

// sessionWaitOutput accumulates stdout until substr shows up.
func sessionWaitOutput(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	substr string,
) string {
	t.Helper()

	var out strings.Builder

	for !strings.Contains(out.String(), substr) {
		frame := sessionReadFrame(t, ctx, conn)
		require.NotEqual(t, "exit", frame.Type, "session ended before %q appeared", substr)
		require.NotEqual(t, "error", frame.Type, "session failed before %q appeared", substr)

		out.Write(frame.Data)
	}

	return out.String()
}

// sessionInspectOnce dispatches one inspect.container through the agent and reports what went wrong,
// or "" when it completed. It reports rather than asserts because it runs off the test goroutine.
func sessionInspectOnce(ctx context.Context, fix *ctrlFixture, containerID string) string {
	path := fix.baseURL + "/api/containers/" + containerID + "/inspect"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, http.NoBody)
	if err != nil {
		return "build inspect request: " + err.Error()
	}

	req.Header.Set("Authorization", "Bearer "+sessionOwnerToken)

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

// listSessions lists the controller's live sessions as the given identity.
func listSessions(t *testing.T, fix *ctrlFixture, token string) []sessionJSON {
	t.Helper()

	var list struct {
		Items []sessionJSON `json:"items"`
	}

	require.Equal(t, http.StatusOK,
		sessionDo(t, fix, http.MethodGet, "/api/terminal/sessions", token, &list),
		"list terminal sessions")

	return list.Items
}

// sessionJSON is the subset of a listed session this file asserts on.
type sessionJSON struct {
	SessionID string `json:"sessionId"`
	State     string `json:"state"`
}

// sessionState returns the listed state of sessionID, or "" when it is no longer live.
func sessionState(t *testing.T, fix *ctrlFixture, sessionID string) string {
	t.Helper()

	for _, item := range listSessions(t, fix, sessionOwnerToken) {
		if item.SessionID == sessionID {
			return item.State
		}
	}

	return ""
}

// waitSessionState polls until sessionID reports want ("" for gone).
func waitSessionState(t *testing.T, fix *ctrlFixture, sessionID, want string) {
	t.Helper()

	var last string

	ok := poll(t, inventoryWait, func() bool {
		last = sessionState(t, fix, sessionID)

		return last == want
	})
	require.True(t, ok, "session %s state = %q, want %q", sessionID, last, want)
}

// endSession ends a session over the REST endpoint, as the Settings list and the drawer's
// "End session" button do, and does not return until the controller has finished with it.
//
// Waiting matters for more than tidiness: every subtest shares one container and one fixture, and
// terminal.end is written asynchronously through the manager's audit queue. A subtest that
// returned while its own end record was still in flight would leak that record into the next
// subtest's audit window, where nothing distinguishes it — terminal.end records no session ID.
func endSession(t *testing.T, fix *ctrlFixture, token, containerID, sessionID string) {
	t.Helper()

	since := time.Now().UTC()

	status := sessionDo(t, fix, http.MethodDelete, "/api/terminal/sessions/"+sessionID, token, nil)
	require.Equal(t, http.StatusNoContent, status, "end terminal session %s", sessionID)

	waitSessionState(t, fix, sessionID, "")

	ok := poll(t, inventoryWait, func() bool {
		return len(terminalAuditEvents(t, fix, containerID, "terminal.end", since)) > 0
	})
	require.True(
		t,
		ok,
		"terminal.end for session %s must land before the subtest returns",
		sessionID,
	)
}

// terminalAuditEvents returns the recorded events for one terminal action against containerID.
func terminalAuditEvents(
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

// sessionAuditEvents narrows terminalAuditEvents to the records one session produced. Every terminal
// action except terminal.end names its session in the details, and the container is shared by
// every subtest, so the session ID is what makes an assertion about this session.
func sessionAuditEvents(
	t *testing.T,
	fix *ctrlFixture,
	containerID, action, sessionID string,
	since time.Time,
) []db.AuditEvent {
	t.Helper()

	events := terminalAuditEvents(t, fix, containerID, action, since)
	matched := make([]db.AuditEvent, 0, len(events))

	for idx := range events {
		details := terminalAuditDetails(t, &events[idx])
		if recorded, _ := details["sessionId"].(string); recorded == sessionID {
			matched = append(matched, events[idx])
		}
	}

	return matched
}

// terminalAuditDetails parses one event's recorded details.
func terminalAuditDetails(t *testing.T, evt *db.AuditEvent) map[string]any {
	t.Helper()

	require.True(t, evt.PrevState.Valid, "details must be recorded for %s", evt.Action)

	var details map[string]any

	require.NoError(t, json.Unmarshal([]byte(evt.PrevState.String), &details))

	return details
}

// waitTerminalAuditReason waits for an audit event of the given action whose recorded reason matches,
// and returns its details. terminal.detach and terminal.end go through the manager's audit queue,
// so they land shortly after the socket has already seen the outcome.
//
// sessionID narrows the search to one session's records; pass "" for terminal.end, which by design
// records no session ID. That is safe only because endSession does not return until the ended
// session's record has landed, so no earlier subtest's end can still be in flight.
func waitTerminalAuditReason(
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
			events = terminalAuditEvents(t, fix, containerID, action, since)
		} else {
			events = sessionAuditEvents(t, fix, containerID, action, sessionID, since)
		}

		for idx := range events {
			details := terminalAuditDetails(t, &events[idx])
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

// TestTerminal_DetachedSessions covers resumable terminal sessions end to end: detach and resume with
// replay, attach fencing and takeover, ownership, the operator end action, the audit contract, a
// browser that stops reading, the idle timeout, and controller shutdown.
func TestTerminal_DetachedSessions(t *testing.T) {
	requireCluster(t)

	svcID := deployService(
		t,
		cluster,
		"session-term-sleep",
		alpineImage,
		deployOpts{cmd: []string{"sleep", "3600"}},
	)
	containerID := waitContainerID(t, cluster, svcID)

	// Created before the agent starts, so its first inventory already lists it, stopped.
	stoppedID := createStoppedContainer(t, clusterClient(t), "session-term-stopped", nil)

	// One controller+agent for every subtest that shares a policy: enrolling a fresh agent per
	// subtest against the same DinD manager measurably slows inventory registration (see the
	// same note in terminal_test.go).
	fix, srv := setupSessionTerminal(t, sessionTerminalConfig(), containerID)

	t.Run("detach_and_resume_replays_recent_output", func(subT *testing.T) {
		sessionDetachResumeCase(subT, fix, containerID)
	})

	t.Run("takeover_supersedes_the_live_attachment", func(subT *testing.T) {
		sessionTakeoverCase(subT, fix, containerID)
	})

	t.Run("another_identity_cannot_attach", func(subT *testing.T) {
		sessionNotOwnerCase(subT, fix, containerID)
	})

	t.Run("end_session_exits_the_socket_and_records_the_stop", func(subT *testing.T) {
		sessionEndSessionCase(subT, fix, containerID)
	})

	t.Run("end_after_the_teardown_budget_reads_exited", func(subT *testing.T) {
		sessionLateEndCase(subT, fix, containerID)
	})

	t.Run("a_stopped_container_is_not_blamed_on_the_image", func(subT *testing.T) {
		sessionStoppedContainerCase(subT, fix, stoppedID)
	})

	t.Run("audit_trail_covers_every_step_without_pty_contents", func(subT *testing.T) {
		sessionAuditTrailCase(subT, fix, containerID)
	})

	t.Run("slow_reader_detaches_without_blocking_the_agent", func(subT *testing.T) {
		sessionSlowReaderCase(subT, fix, containerID)
	})

	t.Run("idle_timeout_ends_the_session", func(subT *testing.T) {
		sessionIdleTimeoutCase(subT, containerID)
	})

	// Last on purpose: it closes the shared controller's terminal manager, after which no other
	// subtest could start a session on this fixture.
	t.Run("controller_shutdown_ends_live_sessions", func(subT *testing.T) {
		sessionControllerShutdownCase(subT, fix, srv, containerID)
	})
}

// sessionDetachResumeCase covers the core promise: closing the socket detaches rather than kills, and
// reattaching with the previous attachment ID replays what the terminal missed.
func sessionDetachResumeCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	const marker = "session-resume-marker"

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")
	require.NotEmpty(t, started.SessionID)
	require.NotEmpty(t, started.AttachmentID)
	assert.Equal(t, "/bin/sh", started.Shell)

	sessionType(t, ctx, conn, "echo "+marker+"\n")
	sessionWaitOutput(t, ctx, conn, marker)

	require.NoError(t, conn.Close(websocket.StatusNormalClosure, "detach"))

	resumed := sessionDialAttach(
		t,
		ctx,
		fix,
		sessionOwnerToken,
		started.SessionID,
		started.AttachmentID,
		false,
	)
	defer resumed.CloseNow()

	attached := sessionExpectFrame(t, ctx, resumed, "attached")
	assert.Equal(t, started.SessionID, attached.SessionID, "resume must keep the same session")
	assert.NotEqual(
		t,
		started.AttachmentID,
		attached.AttachmentID,
		"each attach is a new attachment",
	)
	assert.Equal(t, "/bin/sh", attached.Shell)
	assert.False(t, attached.ReplayTruncated, "a few lines cannot overrun the 256 KiB log")

	replay := sessionWaitOutput(t, ctx, resumed, marker)
	assert.Contains(t, replay, marker, "the resumed attachment must replay the buffered output")

	endSession(t, fix, sessionOwnerToken, containerID, started.SessionID)
}

// sessionTakeoverCase covers attach fencing: a second connection is refused unless it says takeover,
// the displaced socket is told why, and a retry naming the aborted attachment learns the reason
// instead of silently attaching.
func sessionTakeoverCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	const marker = "session-takeover-ready"

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	first := sessionDialStart(t, ctx, fix, containerID)
	defer first.CloseNow()

	started := sessionExpectFrame(t, ctx, first, "started")

	// Quiesce the stream before displacing this attachment: the exit reason reaches a displaced
	// reader only while it is caught up with what the session has already sent.
	sessionType(t, ctx, first, "echo "+marker+"\n")
	sessionWaitOutput(t, ctx, first, marker)
	time.Sleep(sessionAckSettle)

	blocked := sessionDialAttach(t, ctx, fix, sessionOwnerToken, started.SessionID, "", false)
	defer blocked.CloseNow()

	refused := sessionExpectFrame(t, ctx, blocked, "error")
	assert.Equal(t, "already_attached", refused.errorCode())

	taker := sessionDialAttach(t, ctx, fix, sessionOwnerToken, started.SessionID, "", true)
	defer taker.CloseNow()

	attached := sessionExpectFrame(t, ctx, taker, "attached")
	assert.Equal(t, started.SessionID, attached.SessionID)

	superseded := sessionExpectFrame(t, ctx, first, "exit")
	assert.Equal(t, "superseded", superseded.Reason, "the displaced socket must be told why")

	stale := sessionDialAttach(
		t,
		ctx,
		fix,
		sessionOwnerToken,
		started.SessionID,
		started.AttachmentID,
		false,
	)
	defer stale.CloseNow()

	staleErr := sessionExpectFrame(t, ctx, stale, "error")
	assert.Equal(t, "superseded", staleErr.errorCode(),
		"a retry with the aborted attachment must learn why it was aborted")

	endSession(t, fix, sessionOwnerToken, containerID, started.SessionID)
}

// sessionNotOwnerCase covers ownership: another admin sees the session and may end it, but cannot
// attach to it, not even with takeover.
func sessionNotOwnerCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")

	other := sessionDialAttach(t, ctx, fix, sessionOtherToken, started.SessionID, "", true)
	defer other.CloseNow()

	refused := sessionExpectFrame(t, ctx, other, "error")
	assert.Equal(t, "not_owner", refused.errorCode(),
		"takeover must not cross identities")

	visible := false

	for _, item := range listSessions(t, fix, sessionOtherToken) {
		if item.SessionID == started.SessionID {
			visible = true
		}
	}

	assert.True(t, visible, "ownership limits who may attach, not who may see the session")

	// And ending is the other half of that contract: any admin may end a session they cannot
	// attach to, which is what makes an abandoned session recoverable.
	endSession(t, fix, sessionOtherToken, containerID, started.SessionID)

	exit := sessionExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "ended_by_operator", exit.Reason)
}

// sessionEndSessionCase covers the operator end action: the attached socket exits with
// ended_by_operator, and the audit trail records both the request and the end the agent confirmed.
func sessionEndSessionCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")

	endSession(t, fix, sessionOwnerToken, containerID, started.SessionID)

	exit := sessionExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "ended_by_operator", exit.Reason)

	details := waitTerminalAuditReason(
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

	// The shell at its prompt exits on the end-of-transmission the agent sends.
	outcome, _ := details["processOutcome"].(string)
	assert.Equal(t, "exited", outcome, "the agent saw the shell exit, so the record must say so")

	requests := sessionAuditEvents(
		t,
		fix,
		containerID,
		"terminal.end_requested",
		started.SessionID,
		since,
	)
	require.Len(t, requests, 1, "the caller who asked must be recorded, once")
	assert.Equal(t, sessionOwnerActor, requests[0].Actor)
}

// sessionLateEndCase ends a detached session that has been open for longer than the agent's whole
// teardown budget. The budget is the end's, so the agent still sees the shell exit, and the record
// says so.
func sessionLateEndCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	opened := time.Now()
	conn := sessionDialStart(t, ctx, fix, containerID)
	started := sessionExpectFrame(t, ctx, conn, "started")

	// Detached, as an operator who closed the tab and ended the session later from the list.
	_ = conn.Close(websocket.StatusNormalClosure, "")

	waitSessionState(t, fix, started.SessionID, "detached")

	// The session must have been open for longer than the agent's teardown budget when it is ended.
	outlived := poll(t, sessionWSTimeout, func() bool {
		return time.Since(opened) > wire.TerminalTeardownBudget+time.Second
	})
	require.True(t, outlived, "the session must outlive the teardown budget")

	endSession(t, fix, sessionOwnerToken, containerID, started.SessionID)

	details := waitTerminalAuditReason(
		t,
		fix,
		containerID,
		"terminal.end",
		// terminal.end names no session; since is what scopes it to this subtest's.
		"",
		"ended_by_operator",
		since,
	)
	stopped, _ := details["agentReportedStopped"].(bool)
	assert.True(t, stopped, "the agent confirmed the stop, so the record must say so")

	outcome, _ := details["processOutcome"].(string)
	assert.Equal(t, "exited", outcome,
		"a session older than the teardown budget must still be seen to exit")
}

// sessionStoppedContainerCase opens a terminal into a container that is not running. No shell
// could start there, and the error says that rather than blaming the image for a missing shell.
func sessionStoppedContainerCase(t *testing.T, fix *ctrlFixture, stoppedID string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, stoppedID)
	defer conn.CloseNow()

	var frame termFrame

	for frame.Type != "error" && frame.Type != "exit" {
		frame = sessionReadFrame(t, ctx, conn)
	}

	require.Equal(t, "error", frame.Type, "a stopped container cannot run a session")
	assert.Equal(t, string(wire.ErrorCodeConflict), frame.errorCode())
	assert.Empty(t, frame.Tried, "no shell was probed, so none may be listed as missing")
}

// sessionAuditTrailCase covers the audit contract for a whole session life: every step is recorded, and
// nothing that traveled over the PTY is.
func sessionAuditTrailCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	// The marker travels only over stdin/stdout, never through the terminal.start params that
	// legitimately are recorded — which is what makes it a real test of "no PTY contents".
	const marker = "session-audit-secret-marker"

	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")

	sessionType(t, ctx, conn, "echo "+marker+"\n")
	sessionWaitOutput(t, ctx, conn, marker)
	require.NoError(t, conn.Close(websocket.StatusNormalClosure, "detach"))

	// The detach has to be applied before the resume is dialed. A resume that overtakes it is
	// admitted as the same client replacing its own attachment, which is one attach event and no
	// terminal.detach at all — a correct outcome, but not the sequence this subtest is about.
	waitSessionState(t, fix, started.SessionID, "detached")

	resumed := sessionDialAttach(
		t,
		ctx,
		fix,
		sessionOwnerToken,
		started.SessionID,
		started.AttachmentID,
		false,
	)
	defer resumed.CloseNow()

	sessionExpectFrame(t, ctx, resumed, "attached")
	endSession(t, fix, sessionOwnerToken, containerID, started.SessionID)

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
		assertSessionAuditStep(t, fix, containerID, action, started.SessionID, since, marker)
	}
}

// assertSessionAuditStep waits for one recorded step of a session and checks it carries no PTY
// contents. sessionID scopes the search wherever the record names its session.
func assertSessionAuditStep(
	t *testing.T,
	fix *ctrlFixture,
	containerID, action, sessionID string,
	since time.Time,
	marker string,
) {
	t.Helper()

	scope := sessionID
	if action == "terminal.end" {
		// terminal.end records no session ID by design; endSession has already waited for this
		// session's row, and every earlier subtest waited for its own, so the window is this
		// session's alone.
		scope = ""
	}

	var events []db.AuditEvent

	ok := poll(t, inventoryWait, func() bool {
		if scope == "" {
			events = terminalAuditEvents(t, fix, containerID, action, since)
		} else {
			events = sessionAuditEvents(t, fix, containerID, action, scope, since)
		}

		return len(events) > 0
	})
	require.True(t, ok, "expected at least one %s audit record for session %s", action, sessionID)

	for idx := range events {
		evt := &events[idx]
		assert.NotContains(t, evt.PrevState.String, marker,
			"%s details must not contain session output", action)

		details := terminalAuditDetails(t, evt)
		_, hasData := details["data"]
		assert.False(t, hasData, "%s details must not carry a raw data field", action)
	}
}

// sessionSlowReaderCase covers the case the non-blocking hub routing exists for: a browser that stops
// reading while output floods must cost its own attachment and nothing else on that agent.
func sessionSlowReaderCase(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	since := time.Now().UTC()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")

	// From here the test never reads this socket again: yes(1) outruns the 256 KiB output log
	// within seconds, so the attachment falls out of the replay window.
	sessionType(t, ctx, conn, "yes session-slow-reader\n")

	// Unrelated work through the same agent, driven for as long as the reader is stuck rather
	// than once before and once after: the claim is that a saturated terminal sink never delays
	// another action on that agent's socket, and only an overlapping call can show it.
	stopInspect := make(chan struct{})
	inspectDone := make(chan struct{})
	inspectFailure := make(chan string, 1)

	go func() {
		defer close(inspectDone)

		// Plain requests rather than the sessionDo helper: a require failure inside this goroutine
		// would abandon it mid-flight instead of failing the test cleanly.
		for {
			select {
			case <-stopInspect:
				return
			case <-time.After(sessionInspectInterval):
			}

			failure := sessionInspectOnce(ctx, fix, containerID)
			if failure != "" {
				select {
				case inspectFailure <- failure:
				default:
				}

				return
			}
		}
	}()

	details := waitTerminalAuditReason(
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

	assert.Equal(t, "detached", sessionState(t, fix, started.SessionID),
		"a dropped reader detaches its session, it does not end it")

	endSession(t, fix, sessionOwnerToken, containerID, started.SessionID)
}

// sessionIdleTimeoutCase covers max_idle on its own controller: the policy is load-time configuration,
// so it cannot be varied on the shared fixture.
func sessionIdleTimeoutCase(t *testing.T, containerID string) {
	t.Helper()

	cfg := sessionTerminalConfig()
	cfg.MaxIdle = sessionIdleTimeout

	idleFix, _ := setupSessionTerminal(t, cfg, containerID)

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	since := time.Now().UTC()

	conn := sessionDialStart(t, ctx, idleFix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")
	require.NotEmpty(t, started.SessionID)

	// Nothing is typed: idle is measured from the attach, so the session ends on its own.
	exit := sessionExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "idle_timeout", exit.Reason)

	waitTerminalAuditReason(t, idleFix, containerID, "terminal.end", "", "idle_timeout", since)
}

// sessionControllerShutdownCase covers the shutdown path: every live session is ended through the agent
// before the controller forgets it, and the record says the agent confirmed the stop.
func sessionControllerShutdownCase(
	t *testing.T,
	fix *ctrlFixture,
	srv *server.Server,
	containerID string,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), sessionWSTimeout)
	defer cancel()

	conn := sessionDialStart(t, ctx, fix, containerID)
	defer conn.CloseNow()

	started := sessionExpectFrame(t, ctx, conn, "started")
	require.NotEmpty(t, started.SessionID)

	since := time.Now().UTC()

	// The same budget cmd/controller gives it during shutdownServer.
	stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer stopCancel()

	srv.StopTerminal(stopCtx)

	exit := sessionExpectFrame(t, ctx, conn, "exit")
	assert.Equal(t, "controller_shutdown", exit.Reason)

	details := waitTerminalAuditReason(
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

	// The shell at its prompt exits on the end-of-transmission the agent sends.
	outcome, _ := details["processOutcome"].(string)
	assert.Equal(t, "exited", outcome, "the agent saw the shell exit, so the record must say so")
}
