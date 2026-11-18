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

package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/eventbus"
)

// fakeSink records every event delivered to it.
type fakeSink struct {
	delivered chan audit.Event
}

func newFakeSink() *fakeSink {
	return &fakeSink{delivered: make(chan audit.Event, 8)}
}

func (*fakeSink) Name() string   { return "fake" }
func (*fakeSink) Target() string { return "memory" }

func (s *fakeSink) Deliver(_ context.Context, evt *audit.Event) error {
	s.delivered <- *evt

	return nil
}

// expectOneDelivery asserts exactly one event reached the sink.
func expectOneDelivery(t *testing.T, sink *fakeSink, wantOperationID string) {
	t.Helper()

	select {
	case got := <-sink.delivered:
		if got.OperationID != wantOperationID {
			t.Errorf("delivered operation ID = %q, want %q", got.OperationID, wantOperationID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sink received no event")
	}

	select {
	case got := <-sink.delivered:
		t.Fatalf("event delivered twice: %+v", got)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestBusAuditor_PublishAuditFansOutOnce pins that a dispatcher-settled event — appended inside the
// settle transaction rather than through Record, and therefore announced only through PublishAudit
// — reaches the external sinks exactly once.
func TestBusAuditor_PublishAuditFansOutOnce(t *testing.T) {
	t.Parallel()

	sink := newFakeSink()
	sinkAud := audit.NewSinkAuditor(&audittest.Recorder{}, []audit.Sink{sink})

	defer func() { _ = sinkAud.Close(context.Background()) }()

	bus := eventbus.New()
	wrapped := &busAuditor{inner: sinkAud, bus: bus}

	wrapped.PublishAudit(&audit.Event{OperationID: "op-dispatch", Action: "container.restart"})

	expectOneDelivery(t, sink, "op-dispatch")
}

// TestBusAuditor_RecordFansOutOnce pins the other half: Record's inner auditor already fans out, so
// the announcement that follows it must not deliver the same event a second time.
func TestBusAuditor_RecordFansOutOnce(t *testing.T) {
	t.Parallel()

	sink := newFakeSink()
	sinkAud := audit.NewSinkAuditor(&audittest.Recorder{}, []audit.Sink{sink})

	defer func() { _ = sinkAud.Close(context.Background()) }()

	bus := eventbus.New()
	wrapped := &busAuditor{inner: sinkAud, bus: bus}

	err := wrapped.Record(
		context.Background(),
		&audit.Event{OperationID: "op-record", Action: "container.restart"},
	)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	expectOneDelivery(t, sink, "op-record")
}

// TestBusAuditor_PublishesProjectionWithoutPrevState pins that what the browser stream marshals is
// the safe projection, not the audit.Event: PrevState holds the terminal command (security.md §5.7).
func TestBusAuditor_PublishesProjectionWithoutPrevState(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()

	defer sub.Unsubscribe()

	wrapped := &busAuditor{inner: &audittest.Recorder{}, bus: bus}

	wrapped.PublishAudit(&audit.Event{
		OperationID:  "op-terminal",
		Action:       "terminal.start",
		PrevState:    `{"cmd":"mysql -psecret"}`,
		ErrorDetails: "connect tcp://user:secret@host:2376",
		Result:       audit.ResultSuccess,
	})

	select {
	case evt := <-sub.C():
		if evt.Type != eventbus.EventAuditEvent {
			t.Fatalf("event type = %q, want %q", evt.Type, eventbus.EventAuditEvent)
		}

		data, err := json.Marshal(evt.Payload)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}

		encoded := string(data)

		if strings.Contains(strings.ToLower(encoded), "prevstate") {
			t.Errorf("prev_state reached the stream payload: %s", encoded)
		}

		if strings.Contains(encoded, "mysql -psecret") {
			t.Errorf("terminal command reached the stream payload: %s", encoded)
		}

		if strings.Contains(encoded, "user:secret") {
			t.Errorf("credential reached the stream payload: %s", encoded)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event published on the bus")
	}
}

// TestBusAuditor_PublishAuditReachesBothChannelsExactlyOnce pins what a handler that writes its own
// audit row inside a transaction depends on.
//
// The quarantine acknowledgement and the agent revocation both append their event through the
// transaction's own query layer, which bypasses Record and therefore the fan-out Record does. One
// PublishAudit after the commit is the whole announcement, so it has to reach both the browser
// stream and the external sinks, and reach each of them once: a second bus event would show an
// operator the same acknowledgement twice, and a second delivery would page whoever alerts on the
// sink.
func TestBusAuditor_PublishAuditReachesBothChannelsExactlyOnce(t *testing.T) {
	t.Parallel()

	sink := newFakeSink()
	sinkAud := audit.NewSinkAuditor(&audittest.Recorder{}, []audit.Sink{sink})

	defer func() { _ = sinkAud.Close(context.Background()) }()

	bus := eventbus.New()
	sub := bus.Subscribe()

	defer sub.Unsubscribe()

	wrapped := &busAuditor{inner: sinkAud, bus: bus}

	wrapped.PublishAudit(&audit.Event{
		OperationID: "op-acknowledge",
		Action:      "quarantine.acknowledge",
		Result:      audit.ResultSuccess,
	})

	select {
	case evt := <-sub.C():
		if evt.Type != eventbus.EventAuditEvent {
			t.Fatalf("event type = %q, want %q", evt.Type, eventbus.EventAuditEvent)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the browser stream was told nothing")
	}

	select {
	case evt := <-sub.C():
		t.Errorf("the browser stream was told twice: %+v", evt)
	case <-time.After(100 * time.Millisecond):
	}

	expectOneDelivery(t, sink, "op-acknowledge")
}
