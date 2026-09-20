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

package dispatcher_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// noopAuditor discards all events.
type noopAuditor struct{}

func (noopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }
func (noopAuditor) PublishAudit(_ *audit.Event)                    {}

// setupQueries returns a migrated in-memory store, for tests that exercise the action-lifecycle
// tables directly and never dispatch through a hub.
func setupQueries(t *testing.T) *db.Queries {
	t.Helper()

	return dbtest.Queries(t)
}

// setupHub creates an in-memory DB, migrates, inserts a test agent, and returns
// a hub with a test HTTP server and the raw token used for auth.
func setupHub(t *testing.T) (*httptest.Server, *hub.Hub, string, *db.Queries) {
	t.Helper()

	queries := setupQueries(t)
	ctx := context.Background()

	const (
		agentID   = "disp-test-agent"
		tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."
	)

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "disp-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	agentHub := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, agentHub, agentID, queries
}

// dialAgent dials the hub and returns the connection, once the hub has registered the session it
// opened. Waiting for a session id different from the one already registered is what makes this
// usable for a reconnect too: "some session exists" is already true before the new one lands.
func dialAgent(
	t *testing.T,
	srv *httptest.Server,
	agentHub *hub.Hub,
	agentID string,
) *websocket.Conn {
	t.Helper()

	previous, _ := agentHub.CurrentSessionID(agentID)

	ctx := context.Background()
	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	t.Cleanup(func() { conn.CloseNow() })

	testsync.WaitFor(t, sessionWait, "the hub to register the new session", func() bool {
		current, ok := agentHub.CurrentSessionID(agentID)

		return ok && current != previous
	})

	return conn
}

// sessionWait is how long a dispatcher test waits for the hub to reach a state its own API reports.
const sessionWait = 5 * time.Second

func TestDispatcher_Success(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	// Simulate agent reading the action.request and replying with action.result.
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		resultEnv := wire.Envelope{
			Type: wire.TypeActionResult,
			ID:   reqEnv.ID,
		}

		payload, marshalErr := encodePayload(wire.ActionResultPayload{
			OperationID: "will-be-overwritten",
			Status:      wire.ActionStatusSuccess,
		})
		if marshalErr != nil {
			return
		}

		resultEnv.Payload = payload

		_ = wsjson.Write(ctx, conn, resultEnv)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

func TestDispatcher_Timeout(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	// No agent goroutine replies — timeout fires.
	ctx := context.Background()

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
		Timeout:    100 * time.Millisecond,
	})

	if !errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Errorf("error: got %v, want ErrAgentTimeout", err)
	}
}

func TestDispatcher_AgentNotConnected(t *testing.T) {
	t.Parallel()

	_, agentHub, _, queries := setupHub(t)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	ctx := context.Background()

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    "not-connected-agent",
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
	})
	if err == nil {
		t.Fatal("expected error for disconnected agent")
	}

	if errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Error("should not be a timeout error — agent is not connected")
	}
}

func TestDispatcher_SchedulerIdentity_RecordsScheduleTrigger(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	auditor := &audittest.Recorder{}
	disp := dispatcher.New(agentHub, auditor, queries)

	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		resultEnv := wire.Envelope{
			Type: wire.TypeActionResult,
			ID:   reqEnv.ID,
		}

		payload, marshalErr := encodePayload(wire.ActionResultPayload{
			OperationID: "will-be-overwritten",
			Status:      wire.ActionStatusSuccess,
		})
		if marshalErr != nil {
			return
		}

		resultEnv.Payload = payload

		_ = wsjson.Write(ctx, conn, resultEnv)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ctx = identity.NewContext(ctx, identity.Identity{
		Actor:  "scheduler",
		Role:   identity.RoleAdmin,
		Source: identity.SourceScheduler,
	})

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionServiceDigestRefresh,
		TargetID:   "svc1",
		TargetType: audit.TargetService,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	events := auditor.Pointers()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if got := events[0].Trigger; got != audit.TriggerSchedule {
		t.Errorf("Trigger: got %q, want %q", got, audit.TriggerSchedule)
	}
}

// TestDispatcher_RunID_PropagatesFromContext locks in that Run reads a run id stashed on ctx by
// the maintenance runner (audit.ContextWithRunID) and stamps it onto the recorded audit event, so
// per-node dispatch audits can be linked back to the run that triggered them.
func TestDispatcher_RunID_PropagatesFromContext(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	auditor := &audittest.Recorder{}
	disp := dispatcher.New(agentHub, auditor, queries)

	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		resultEnv := wire.Envelope{
			Type: wire.TypeActionResult,
			ID:   reqEnv.ID,
		}

		payload, marshalErr := encodePayload(wire.ActionResultPayload{
			OperationID: "will-be-overwritten",
			Status:      wire.ActionStatusSuccess,
		})
		if marshalErr != nil {
			return
		}

		resultEnv.Payload = payload

		_ = wsjson.Write(ctx, conn, resultEnv)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ctx = audit.ContextWithRunID(ctx, "run-xyz")

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionServiceDigestRefresh,
		TargetID:   "svc1",
		TargetType: audit.TargetService,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	events := auditor.Pointers()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if got := events[0].RunID; got != "run-xyz" {
		t.Errorf("RunID: got %q, want run-xyz", got)
	}
}

func encodePayload(payload any) ([]byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	return data, nil
}

// Reads are not audited (data-model.md §audit_events). Call exists so a polling read — the v0.5
// on-demand stats sampler — cannot bury the audit log under one row per sample.
func TestDispatcher_Call_RecordsNoAudit(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	auditor := &audittest.Recorder{}
	disp := dispatcher.New(agentHub, auditor, queries)

	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		payload, marshalErr := encodePayload(wire.ActionResultPayload{
			Status:    wire.ActionStatusSuccess,
			OutputRef: &wire.OutputRef{Inline: []byte(`[]`)},
		})
		if marshalErr != nil {
			return
		}

		_ = wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeActionResult,
			ID:      reqEnv.ID,
			Payload: payload,
		})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ctx = identity.NewContext(ctx, identity.Identity{
		Actor: "viewer",
		Role:  identity.RoleViewer,
	})

	result, err := disp.Call(ctx, &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionStatsContainers,
		TargetID: "svc1",
		Params:   map[string]string{"container_ids": "c1"},
		Timeout:  3 * time.Second,
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q want success", result.Status)
	}

	if len(auditor.Pointers()) != 0 {
		t.Errorf("audit events: got %d want 0", len(auditor.Pointers()))
	}

	// The publisher only proves nothing was announced; the table proves nothing was written, which
	// is the claim that matters for an append-only log with no retention.
	rows, err := queries.ListAuditEvents(ctx, db.ListAuditEventsParams{Limit: 10})
	if err != nil {
		t.Fatalf("list audit events: %v", err)
	}

	if len(rows) != 0 {
		t.Errorf("audit rows: got %d want 0", len(rows))
	}
}

// A read that cannot reach its agent must still stay out of the audit log — the failure belongs
// in the HTTP response, not in the operator's record of actions taken.
func TestDispatcher_Call_AgentNotConnected_RecordsNoAudit(t *testing.T) {
	t.Parallel()

	_, agentHub, agentID, queries := setupHub(t)

	auditor := &audittest.Recorder{}
	disp := dispatcher.New(agentHub, auditor, queries)

	_, err := disp.Call(context.Background(), &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionStatsContainers,
		TargetID: "svc1",
		Timeout:  time.Second,
	})
	if err == nil {
		t.Fatal("expected an error when the agent is not connected")
	}

	if len(auditor.Pointers()) != 0 {
		t.Errorf("audit events: got %d want 0", len(auditor.Pointers()))
	}
}

// A read whose caller hangs up is a cancellation, not an agent timeout: the browser left the page
// milliseconds after the request went out, and the node was never given a chance to be slow.
// Reporting it as ErrAgentTimeout blames the agent and, on the mutating path, would mean
// `indeterminate`.
func TestDispatcher_Call_CallerCanceled_IsNotAgentTimeout(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	// No agent goroutine replies. The caller goes away long before the action budget runs out, so
	// whichever error comes back was decided by the cancellation and not by the timeout.
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	defer cancel()

	_, err := disp.Call(ctx, &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionStatsContainers,
		TargetID: "svc1",
		Timeout:  30 * time.Second,
	})

	if !errors.Is(err, dispatcher.ErrDispatchCanceled) {
		t.Errorf("error: got %v, want ErrDispatchCanceled", err)
	}

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error: got %v, want it to wrap context.Canceled", err)
	}

	if errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Errorf("error: got %v, want it not to be reported as an agent timeout", err)
	}
}

// A caller that gave itself less time than the action budget runs out of it while the agent is
// still well inside its own. That is the caller's clock, not a slow node, so it must not be
// reported as an agent timeout either.
func TestDispatcher_Call_CallerDeadline_IsNotAgentTimeout(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	// No agent goroutine replies. The caller's deadline is far shorter than the action budget, so
	// it is what ends the wait.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := disp.Call(ctx, &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionStatsContainers,
		TargetID: "svc1",
		Timeout:  30 * time.Second,
	})

	if !errors.Is(err, dispatcher.ErrDispatchCanceled) {
		t.Errorf("error: got %v, want ErrDispatchCanceled", err)
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error: got %v, want it to wrap context.DeadlineExceeded", err)
	}

	if errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Errorf("error: got %v, want it not to be reported as an agent timeout", err)
	}
}

// The other side of the same attribution: an agent that really did run out its budget stays an
// agent timeout even though the caller's context ends soon afterwards. Deciding this by inspecting
// the context after the wait ended is what let a late cancellation rewrite a decided timeout.
func TestDispatcher_Call_AgentTimeoutBeforeCancel_StaysAgentTimeout(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	// No agent goroutine replies. The action budget expires first; the caller only goes away well
	// after it.
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		time.Sleep(500 * time.Millisecond)
		cancel()
	}()

	defer cancel()

	_, err := disp.Call(ctx, &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionStatsContainers,
		TargetID: "svc1",
		Timeout:  50 * time.Millisecond,
	})

	if !errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Errorf("error: got %v, want ErrAgentTimeout", err)
	}

	if errors.Is(err, dispatcher.ErrDispatchCanceled) {
		t.Errorf("error: got %v, want it not to be reported as a cancellation", err)
	}
}

// A mutation outlives the request that asked for it: Run dispatches on its own detached operation
// context, so a browser that navigates away mid-restart must not cancel the restart, and the
// outcome must be the agent's real answer rather than a cancellation.
func TestDispatcher_Run_CallerCanceled_StillCompletes(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	go func() {
		bgCtx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(bgCtx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		// Reply only after the caller has certainly gone away.
		time.Sleep(150 * time.Millisecond)

		payload, marshalErr := encodePayload(wire.ActionResultPayload{
			Status: wire.ActionStatusSuccess,
		})
		if marshalErr != nil {
			return
		}

		_ = wsjson.Write(bgCtx, conn, wire.Envelope{
			Type:    wire.TypeActionResult,
			ID:      reqEnv.ID,
			Payload: payload,
		})
	}()

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	defer cancel()

	result, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
		Timeout:    5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

// counterValue reads the current value of the named unlabeled counter from the default
// Prometheus registry, or 0 when it has no series yet.
func counterValue(t *testing.T, name string) float64 {
	t.Helper()

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}

	for _, family := range families {
		if family.GetName() != name || len(family.GetMetric()) == 0 {
			continue
		}

		return family.GetMetric()[0].GetCounter().GetValue()
	}

	return 0
}

// TestDispatcher_ServiceRestart_CountsMetric proves the canonical service action counters are
// wired to real dispatches (metrics.md §7.8) and that a restart is not miscounted as a removal.
// Not parallel: it asserts on a process-global counter.
func TestDispatcher_ServiceRestart_CountsMetric(t *testing.T) {
	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	go replySuccess(t, conn)

	restartsBefore := counterValue(t, "runhold_service_restarts_total")
	removalsBefore := counterValue(t, "runhold_service_removals_total")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionServiceRestart,
		TargetID:   "svc-1",
		TargetType: audit.TargetService,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	restarts := counterValue(t, "runhold_service_restarts_total") - restartsBefore
	if restarts != 1 {
		t.Errorf("runhold_service_restarts_total delta = %v, want 1", restarts)
	}

	removals := counterValue(t, "runhold_service_removals_total") - removalsBefore
	if removals != 0 {
		t.Errorf("runhold_service_removals_total delta = %v, want 0", removals)
	}
}

// TestDispatcher_FailedServiceRestart_CountsNothing pins the counter to actual effect: a
// restart that never reached an agent restarted nothing.
func TestDispatcher_FailedServiceRestart_CountsNothing(t *testing.T) {
	_, agentHub, _, queries := setupHub(t)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	before := counterValue(t, "runhold_service_restarts_total")

	_, err := disp.Run(context.Background(), &dispatcher.Options{
		AgentID:    "not-connected-agent",
		Action:     wire.ActionServiceRestart,
		TargetID:   "svc-1",
		TargetType: audit.TargetService,
	})
	if err == nil {
		t.Fatal("expected error for disconnected agent")
	}

	if got := counterValue(t, "runhold_service_restarts_total") - before; got != 0 {
		t.Errorf("runhold_service_restarts_total delta = %v, want 0", got)
	}
}

// replySuccess plays the agent side of one action exchange: read the request, answer success.
func replySuccess(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	ctx := context.Background()

	var reqEnv wire.Envelope

	readErr := wsjson.Read(ctx, conn, &reqEnv)
	if readErr != nil {
		return
	}

	payload, marshalErr := encodePayload(wire.ActionResultPayload{
		Status: wire.ActionStatusSuccess,
	})
	if marshalErr != nil {
		return
	}

	_ = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      reqEnv.ID,
		Payload: payload,
	})
}
