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

package stream_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/stream"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/testsync"
)

func TestWriteLogStreamResponse(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	stream.WriteLogStreamResponse(rec, "test-stream-42")

	if rec.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rec.Code)
	}

	body := apitest.Decode[stream.LogStreamRequest](t, rec)

	if body.StreamID != "test-stream-42" {
		t.Errorf("streamId: got %q, want %q", body.StreamID, "test-stream-42")
	}
}

func TestEventsHandler_DeliversBusEvent(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	hdl := stream.New(bus)

	srv := httptest.NewServer(http.HandlerFunc(hdl.EventsHandler))
	t.Cleanup(srv.Close)

	wsURL := "ws" + srv.URL[len("http"):]

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}

	defer conn.CloseNow()

	// The handler subscribes on its own goroutine, so publishing before it has done so would send
	// the event into a bus with nobody on it.
	testsync.WaitFor(t, time.Second, "the handler to subscribe to the bus", func() bool {
		return bus.SubscriberCount() > 0
	})

	evt := eventbus.Event{Type: eventbus.EventInventoryUpdated, Payload: "hello"}
	bus.Publish(evt)

	var got eventbus.Event

	readErr := wsjson.Read(ctx, conn, &got)
	if readErr != nil {
		t.Fatalf("read event: %v", readErr)
	}

	if got.Type != eventbus.EventInventoryUpdated {
		t.Errorf("event type: got %q, want %q", got.Type, eventbus.EventInventoryUpdated)
	}
}

func TestEventsHandler_ContextCancel_ClosesConnection(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	hdl := stream.New(bus)

	srv := httptest.NewServer(http.HandlerFunc(hdl.EventsHandler))
	t.Cleanup(srv.Close)

	wsURL := "ws" + srv.URL[len("http"):]

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, err := websocket.Dial(
		ctx,
		wsURL,
		nil,
	)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}

	// Closing the server forces the connection to terminate.
	srv.Close()

	// The read should fail because the server closed.
	var got any

	readErr := wsjson.Read(ctx, conn, &got)
	if readErr == nil {
		t.Error("expected error after server close, got nil")
	}
}

// TestEventsHandler_BeatsEvenOnAQuietStream is what the heartbeat is for: a cluster where nothing
// happens produces no events, and without a beat a browser cannot tell that from a socket that
// died. The beat is written by the same loop that writes events, so it also proves the connection
// is still being served rather than merely open.
func TestEventsHandler_BeatsEvenOnAQuietStream(t *testing.T) {
	t.Parallel()

	hdl := stream.NewWithHeartbeatInterval(eventbus.New(), 20*time.Millisecond)

	srv := httptest.NewServer(http.HandlerFunc(hdl.EventsHandler))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
	conn, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}

	defer conn.CloseNow()

	var beat struct {
		Type string    `json:"type"`
		Ts   time.Time `json:"ts"`
	}

	readErr := wsjson.Read(ctx, conn, &beat)
	if readErr != nil {
		t.Fatalf("read heartbeat: %v", readErr)
	}

	if beat.Type != "stream.heartbeat" {
		t.Errorf("type = %q, want stream.heartbeat", beat.Type)
	}

	// The timestamp is what a client compares against its own clock to call the stream overdue, so
	// a beat without one says only that something arrived.
	if beat.Ts.IsZero() {
		t.Error("heartbeat carries no timestamp")
	}
}

// TestHeartbeatInterval_IsWhatTheStatusEndpointAdvertises: the browser decides "overdue" from the
// interval the controller reports, so the two have to be the same number.
func TestHeartbeatInterval_IsWhatTheStatusEndpointAdvertises(t *testing.T) {
	t.Parallel()

	if stream.HeartbeatInterval != 15*time.Second {
		t.Errorf("HeartbeatInterval = %s, want 15s (D7)", stream.HeartbeatInterval)
	}
}
