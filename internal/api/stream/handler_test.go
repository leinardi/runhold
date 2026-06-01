/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package stream_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/driftlock/internal/api/stream"
	"github.com/leinardi/driftlock/internal/eventbus"
)

func TestWriteLogStreamResponse(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	stream.WriteLogStreamResponse(rec, "test-stream-42")

	if rec.Code != http.StatusOK {
		t.Errorf("status: got %d, want 200", rec.Code)
	}

	var body stream.LogStreamRequest

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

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

	defer conn.CloseNow() //nolint:errcheck // test teardown

	// Give handler goroutine time to subscribe.
	time.Sleep(20 * time.Millisecond)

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
