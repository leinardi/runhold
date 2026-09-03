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

// Package stream implements the browser-facing WebSocket event stream at /api/stream/events.
package stream

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	writeBacklog      = 64 // per-connection outbound buffer
	connectionLagging = "connection_lagging"

	// HeartbeatInterval is how often each connection is sent a liveness beat.
	//
	// Per connection, from the write loop, rather than published on the bus: the beat exists to
	// prove this socket still carries data, and a bus event would prove only that the controller
	// still publishes. A browser that stops receiving beats knows the stream is dead even though a
	// quiet cluster produces no events of its own to miss.
	HeartbeatInterval = 15 * time.Second
)

// heartbeatMsg is the beat itself. Its timestamp is what a client compares against its own clock to
// decide the stream is overdue rather than merely quiet.
type heartbeatMsg struct {
	Type string    `json:"type"`
	Ts   time.Time `json:"ts"`
}

// subscribeMsg is sent by the browser to subscribe to event channels.
type subscribeMsg struct {
	Type     string   `json:"type"`
	Channels []string `json:"channels"`
}

// Handler serves GET /api/stream/events.
type Handler struct {
	bus *eventbus.Bus
	// heartbeat is how often this handler beats. Configurable for tests only: a test that waited
	// out the production interval would take fifteen seconds to assert one message.
	heartbeat time.Duration
}

// New creates a Handler beating at HeartbeatInterval.
func New(bus *eventbus.Bus) *Handler {
	return &Handler{bus: bus, heartbeat: HeartbeatInterval}
}

// NewWithHeartbeatInterval creates a Handler that beats at interval. It exists so a test can
// observe a beat without waiting out the production one.
func NewWithHeartbeatInterval(bus *eventbus.Bus, interval time.Duration) *Handler {
	return &Handler{bus: bus, heartbeat: interval}
}

// EventsHandler upgrades the HTTP connection to a WebSocket and streams events.
//
// each contributing branches to one function that owns one connection's lifetime
//
//nolint:cyclop,gocyclo // inherent: 3-goroutine fan-out (read, fanout, write) plus the heartbeat,
func (hdl *Handler) EventsHandler(resp http.ResponseWriter, req *http.Request) {
	conn, err := websocket.Accept(resp, req, &websocket.AcceptOptions{
		InsecureSkipVerify: false,
	})
	if err != nil {
		logger.L().Warn("stream: websocket accept failed", slog.String("err", err.Error()))

		return
	}

	defer conn.CloseNow() //nolint:errcheck // best-effort close on session exit

	sub := hdl.bus.Subscribe()
	defer sub.Unsubscribe()

	ctx := req.Context()

	sendCh := make(chan any, writeBacklog)

	// Read loop: handle subscribe/unsubscribe messages from browser.
	go func() {
		for {
			var msg subscribeMsg

			readErr := wsjson.Read(ctx, conn, &msg)
			if readErr != nil {
				return
			}
			// Future: filter by channels. For v0.1 we deliver all events.
		}
	}()

	// Fan-out: forward bus events to the per-connection send channel.
	go func() {
		for {
			select {
			case evt, ok := <-sub.C():
				if !ok {
					return
				}

				select {
				case sendCh <- evt:
				default:
					// Client is lagging; close the connection.
					conn.Close(
						websocket.StatusPolicyViolation,
						connectionLagging,
					)

					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	beats := time.NewTicker(hdl.heartbeat)
	defer beats.Stop()

	// Write loop: drain sendCh and write to WebSocket, beating on the same goroutine so a beat can
	// never overlap an event write on one connection.
	for {
		select {
		case now := <-beats.C:
			beatErr := wsjson.Write(
				ctx,
				conn,
				heartbeatMsg{Type: "stream.heartbeat", Ts: now.UTC()},
			)
			if beatErr != nil {
				return
			}
		case payload, ok := <-sendCh:
			if !ok {
				return
			}

			data, marshalErr := json.Marshal(payload)
			if marshalErr != nil {
				logger.L().Warn("stream: marshal event", slog.String("err", marshalErr.Error()))

				continue
			}

			writeErr := wsjson.Write(ctx, conn, json.RawMessage(data))
			if writeErr != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// LogStreamRequest is sent to start a container/service log stream.
type LogStreamRequest struct {
	StreamID string `json:"streamId"`
}

// StartContainerLogs starts a log stream for the given container.
// The stream ID is returned so the browser can subscribe via the event stream.
func startLogsResponse(streamID string) LogStreamRequest {
	return LogStreamRequest{StreamID: streamID}
}

// WriteLogStreamResponse writes a 200 JSON response with the stream ID.
func WriteLogStreamResponse(resp http.ResponseWriter, streamID string) {
	resp.Header().Set("Content-Type", "application/json")

	enc := json.NewEncoder(resp)

	//nolint:errchkjson // best-effort response write; client sees empty body on encode error
	_ = enc.Encode(startLogsResponse(streamID))
}

// writeContextCancel runs cancel when ctx is done, to be used as a goroutine.
func writeContextCancel(ctx context.Context, cancel context.CancelFunc) {
	<-ctx.Done()
	cancel()
}

var _ = writeContextCancel // suppress unused warning; used for documentation
