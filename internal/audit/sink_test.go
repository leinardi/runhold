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

package audit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

// errTestDBDown is a sentinel used to drive the inner-auditor failure path.
var errTestDBDown = errors.New("db down")

// recordingAuditor is a test inner Auditor that captures events and can be forced to fail.
//
// It stays local rather than using audittest.Recorder: this file is package audit because it tests
// unexported sink internals (sinkPayload, newSinkPayload, newWebhookSink, parseSyslogAddress), and
// audittest imports audit, so importing it here would be an import cycle.
type recordingAuditor struct {
	mu     sync.Mutex
	events []Event
	err    error
}

func (r *recordingAuditor) Record(_ context.Context, evt *Event) error {
	if r.err != nil {
		return r.err
	}

	r.mu.Lock()
	r.events = append(r.events, *evt)
	r.mu.Unlock()

	return nil
}

func webhookSinkAuditor(t *testing.T, url string) *SinkAuditor {
	t.Helper()

	sinks, err := SinksFromConfig(config.AuditConfig{
		Sinks: []config.AuditSinkConfig{{Type: "webhook", URL: url}},
	})
	if err != nil {
		t.Fatalf("SinksFromConfig: %v", err)
	}

	return NewSinkAuditor(&recordingAuditor{}, sinks)
}

func TestSinkAuditor_WebhookDeliversWithOperationID(t *testing.T) {
	t.Parallel()

	bodies := make(chan sinkPayload, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		var payload sinkPayload

		_ = json.NewDecoder(req.Body).Decode(&payload)
		bodies <- payload

		resp.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sinkAud := webhookSinkAuditor(t, srv.URL)
	defer sinkAud.Close()

	err := sinkAud.Record(context.Background(), &Event{
		OperationID: "op-1",
		Trigger:     TriggerManual,
		Actor:       "admin",
		TargetType:  TargetService,
		TargetID:    "svc-1",
		Action:      "service.restart",
		Result:      ResultSuccess,
		StartedAt:   time.Now(),
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	select {
	case payload := <-bodies:
		if payload.OperationID != "op-1" {
			t.Errorf("OperationID = %q, want op-1", payload.OperationID)
		}

		if payload.Action != "service.restart" {
			t.Errorf("Action = %q, want service.restart", payload.Action)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("webhook received no payload")
	}
}

func TestSinkAuditor_WebhookFailureMarksUnhealthy(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	sinkAud := webhookSinkAuditor(t, srv.URL)
	defer sinkAud.Close()

	err := sinkAud.Record(context.Background(), &Event{OperationID: "op-2", StartedAt: time.Now()})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	// Delivery is async; poll until the worker has recorded the (failing) attempt.
	deadline := time.Now().Add(2 * time.Second)

	for {
		status := sinkAud.SinkStatus()[0]
		if !status.LastAttempt.IsZero() {
			if status.Healthy {
				t.Error("sink should be unhealthy after a 500 response")
			}

			if status.LastError == "" {
				t.Error("unhealthy sink should record a LastError")
			}

			break
		}

		if time.Now().After(deadline) {
			t.Fatal("sink never recorded a delivery attempt")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestSinkAuditor_InnerFailureSkipsFanout(t *testing.T) {
	t.Parallel()

	var hit int32

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		hit++

		resp.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sinks, err := SinksFromConfig(config.AuditConfig{
		Sinks: []config.AuditSinkConfig{{Type: "webhook", URL: srv.URL}},
	})
	if err != nil {
		t.Fatalf("SinksFromConfig: %v", err)
	}

	sinkAud := NewSinkAuditor(&recordingAuditor{err: errTestDBDown}, sinks)

	recErr := sinkAud.Record(context.Background(), &Event{OperationID: "op-3"})
	if !errors.Is(recErr, errTestDBDown) {
		t.Fatalf("Record error = %v, want %v", recErr, errTestDBDown)
	}

	sinkAud.Close()

	if hit != 0 {
		t.Errorf("webhook was hit %d times; a failed Record must not fan out", hit)
	}
}

func TestParseSyslogAddress(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		address     string
		wantNetwork string
		wantRaddr   string
		wantErr     bool
	}{
		{name: "empty rejected", address: "", wantErr: true},
		{
			name:        "udp",
			address:     "udp://syslog.local:514",
			wantNetwork: "udp",
			wantRaddr:   "syslog.local:514",
		},
		{name: "tcp", address: "tcp://10.0.0.1:601", wantNetwork: "tcp", wantRaddr: "10.0.0.1:601"},
		{name: "missing scheme", address: "syslog.local:514", wantErr: true},
		{name: "bad scheme", address: "http://syslog.local:514", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			network, raddr, err := parseSyslogAddress(tc.address)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseSyslogAddress(%q) expected error", tc.address)
				}

				return
			}

			if err != nil {
				t.Fatalf("parseSyslogAddress(%q): %v", tc.address, err)
			}

			if network != tc.wantNetwork || raddr != tc.wantRaddr {
				t.Errorf("parseSyslogAddress(%q) = (%q, %q), want (%q, %q)",
					tc.address, network, raddr, tc.wantNetwork, tc.wantRaddr)
			}
		})
	}
}

// TestSinkAuditor_RealDBPopulatesOperationID exercises the real dbAuditor path (the one main uses):
// callers such as terminal/maintenance leave OperationID empty, dbAuditor generates one, and the
// sink fanout must export that same non-empty ID so external logs can be correlated (security.md §5.7).
func TestSinkAuditor_RealDBPopulatesOperationID(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	bodies := make(chan sinkPayload, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		var payload sinkPayload

		_ = json.NewDecoder(req.Body).Decode(&payload)
		bodies <- payload

		resp.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sinks, err := SinksFromConfig(config.AuditConfig{
		Sinks: []config.AuditSinkConfig{{Type: "webhook", URL: srv.URL}},
	})
	if err != nil {
		t.Fatalf("SinksFromConfig: %v", err)
	}

	sinkAud := NewSinkAuditor(New(queries), sinks)

	// OperationID left empty on purpose, exactly as terminal/maintenance callers do.
	evt := &Event{
		Trigger:    TriggerManual,
		Actor:      "admin",
		TargetType: TargetContainer,
		TargetID:   "c1",
		Action:     "terminal.start",
		Result:     ResultSuccess,
		StartedAt:  time.Now(),
	}

	defer sinkAud.Close()

	err = sinkAud.Record(context.Background(), evt)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	select {
	case payload := <-bodies:
		if payload.OperationID == "" {
			t.Fatal("exported payload has empty operationId — correlation is broken")
		}

		if payload.OperationID != evt.OperationID {
			t.Errorf(
				"exported operationId %q != persisted %q",
				payload.OperationID,
				evt.OperationID,
			)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("webhook received no payload")
	}
}

// TestNewSinkPayload_RedactsTerminalContents pins that terminal command details in PrevState (and
// ErrorDetails) are never exported off-box (security.md §5.7).
func TestNewSinkPayload_RedactsTerminalContents(t *testing.T) {
	t.Parallel()

	terminalEvt := &Event{
		Action:       "terminal.start",
		PrevState:    `{"cmd":"mysql -psecret"}`,
		ErrorDetails: "exec failed: mysql -psecret",
	}

	payload := newSinkPayload(terminalEvt)
	if payload.PrevState != "" {
		t.Errorf("terminal PrevState leaked to sink: %q", payload.PrevState)
	}

	if payload.ErrorDetails != "" {
		t.Errorf("terminal ErrorDetails leaked to sink: %q", payload.ErrorDetails)
	}

	// Non-terminal events keep their state for correlation.
	svcEvt := &Event{Action: "service.restart", PrevState: "running"}

	svcPayload := newSinkPayload(svcEvt)
	if svcPayload.PrevState != "running" {
		t.Errorf("service PrevState = %q, want running", svcPayload.PrevState)
	}
}

// TestWebhookSink_TargetRedactsCredentials pins that any URL userinfo is stripped from the target
// surfaced on /readyz and in logs (security.md §5.7).
func TestWebhookSink_TargetRedactsCredentials(t *testing.T) {
	t.Parallel()

	sink, err := newWebhookSink(
		&config.AuditSinkConfig{URL: "https://user:pass@example.local/audit"},
	)
	if err != nil {
		t.Fatalf("newWebhookSink: %v", err)
	}

	if got := sink.Target(); got != "https://example.local/audit" {
		t.Errorf("Target() = %q, credentials not redacted", got)
	}
}

// TestWebhookSink_TargetRedactsQueryToken pins that a token passed as a query parameter (a
// common alternative to userinfo/basic-auth, e.g. https://collector/hook?token=secret) is also
// stripped from the target surfaced on the unauthenticated /readyz endpoint and in logs
// (security.md §5.7) — redacting userinfo alone is not enough.
func TestWebhookSink_TargetRedactsQueryToken(t *testing.T) {
	t.Parallel()

	sink, err := newWebhookSink(
		&config.AuditSinkConfig{URL: "https://collector.local/hook?token=super-secret"},
	)
	if err != nil {
		t.Fatalf("newWebhookSink: %v", err)
	}

	if got := sink.Target(); got != "https://collector.local/hook" {
		t.Errorf("Target() = %q, query token not redacted", got)
	}
}

// TestSinkAuditor_CloseAbandonsBacklog pins that Close does not process the whole queue on
// shutdown: it returns after the single in-flight delivery, abandoning the (already-persisted)
// backlog, so shutdown time is bounded by one delivery rather than queueSize deliveries.
func TestSinkAuditor_CloseAbandonsBacklog(t *testing.T) {
	t.Parallel()

	var hits atomic.Int32

	started := make(chan struct{}, 1)
	proceed := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			started <- struct{}{}
		}

		<-proceed

		resp.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sinkAud := webhookSinkAuditor(t, srv.URL)

	const backlog = 20
	for range backlog {
		err := sinkAud.Record(
			context.Background(),
			&Event{OperationID: "op", StartedAt: time.Now()},
		)
		if err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	// Wait until the first delivery is in-flight (blocked in the handler).
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first delivery never started")
	}

	done := make(chan struct{})

	go func() {
		sinkAud.Close()
		close(done)
	}()

	// Wait for Close to have signaled the workers before releasing the in-flight delivery.
	// Releasing first is a race the test cannot win: until stop is closed the worker is entitled to
	// pull the next event off the backlog, so on a loaded machine — where the Close goroutine may
	// not be scheduled for a while — several more deliveries land and the count below is wrong for
	// a reason that has nothing to do with the behavior being pinned.
	select {
	case <-sinkAud.stop:
	case <-time.After(2 * time.Second):
		t.Fatal("Close never signaled the workers to stop")
	}

	// Release the in-flight delivery; Close must then return promptly without draining the backlog.
	close(proceed)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return promptly — it is draining the whole backlog")
	}

	if got := hits.Load(); got != 1 {
		t.Errorf("delivered %d events; Close must abandon the backlog after the in-flight one", got)
	}
}
