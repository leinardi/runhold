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

// Package stream implements the browser-facing WebSocket event stream at /api/stream/events.
package stream

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/driftlock/internal/eventbus"
	"github.com/leinardi/driftlock/internal/logger"
)

const (
	writeBacklog      = 64 // per-connection outbound buffer
	connectionLagging = "connection_lagging"
)

// subscribeMsg is sent by the browser to subscribe to event channels.
type subscribeMsg struct {
	Type     string   `json:"type"`
	Channels []string `json:"channels"`
}

// Handler serves GET /api/stream/events.
type Handler struct {
	bus *eventbus.Bus
}

// New creates a Handler.
func New(bus *eventbus.Bus) *Handler {
	return &Handler{bus: bus}
}

// EventsHandler upgrades the HTTP connection to a WebSocket and streams events.
//
//nolint:cyclop // inherent: 3-goroutine fan-out (read, fanout, write) each contribute branches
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

	// Write loop: drain sendCh and write to WebSocket.
	for {
		select {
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
