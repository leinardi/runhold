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

// Package terminal implements the browser-facing terminal WebSocket endpoint at
// /api/stream/terminal (roadmap §16.3, v0.3).
package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	paramContainerID = "containerId"
	paramCols        = "cols"
	paramRows        = "rows"
	paramCmd         = "cmd"

	defaultCols = 80
	defaultRows = 24

	// pongBufSize buffers at most one pending pong reply — pings are a keepalive, not a
	// stream, so a stale duplicate can simply be dropped.
	pongBufSize = 1
)

// Handler serves the browser-facing terminal WebSocket endpoint.
type Handler struct {
	mgr *terminal.Manager
	cfg config.TerminalConfig
}

// New creates a Handler.
//
// cfg is passed by value like every other config struct in the wiring (see server.New). The
// session limits pushed TerminalConfig past gocritic's hugeParam threshold, and a pointer here
// would hand the handler a config other code could mutate under it.
//
//nolint:gocritic // hugeParam: by-value config is the wiring convention, see above
func New(mgr *terminal.Manager, cfg config.TerminalConfig) *Handler {
	return &Handler{mgr: mgr, cfg: cfg}
}

// clientFrame is a message sent by the browser: stdin{data}, resize{cols,rows}, or ping.
type clientFrame struct {
	Type string `json:"type"`
	Data []byte `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

type startedFrame struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Shell     string `json:"shell"`
}

type stdoutFrame struct {
	Type string `json:"type"`
	Data []byte `json:"data"`
}

type exitFrame struct {
	Type   string `json:"type"`
	Code   *int   `json:"code,omitempty"`
	Reason string `json:"reason"`
}

type errorFrame struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type pongFrame struct {
	Type string `json:"type"`
}

// StreamHandler handles GET /api/stream/terminal. It upgrades the connection to a WebSocket,
// starts a terminal session for the containerId/cols/rows/cmd query params, and pumps frames
// in both directions until the session ends or the browser disconnects. See docs/features's
// v0.3 terminal plan (D3) for the frame protocol.
func (hdl *Handler) StreamHandler(resp http.ResponseWriter, req *http.Request) {
	if !hdl.cfg.Enabled {
		apierr.WriteError(
			resp,
			http.StatusForbidden,
			string(wire.ErrorCodeTerminalDisabled),
			"terminal sessions are disabled",
		)

		return
	}

	query := req.URL.Query()
	containerID := query.Get(paramContainerID)
	cols := parseDimension(query.Get(paramCols), defaultCols)
	rows := parseDimension(query.Get(paramRows), defaultRows)
	cmd := query.Get(paramCmd)

	conn, acceptErr := websocket.Accept(resp, req, nil)
	if acceptErr != nil {
		logger.L().Warn("terminal: websocket accept failed", slog.String("err", acceptErr.Error()))

		return
	}

	defer conn.CloseNow() //nolint:errcheck // best-effort close on session exit

	conn.SetReadLimit(wire.MaxMessageBytes)

	ctx := req.Context()
	ident, _ := identity.FromContext(ctx)

	sess, startErr := hdl.mgr.Start(ctx, ident, terminal.StartParams{
		ContainerID: containerID,
		Cmd:         cmd,
		Cols:        cols,
		Rows:        rows,
	})
	if startErr != nil {
		writeStartError(ctx, conn, startErr)
		conn.Close(websocket.StatusNormalClosure, "")

		return
	}

	// End-of-session audit must survive an already-canceled request context after browser disconnect.
	//nolint:contextcheck // audit intentionally outlives the request context
	defer hdl.mgr.Stop(sess.ID, "client_disconnected")

	pongCh := make(chan struct{}, pongBufSize)

	go hdl.readLoop(ctx, conn, sess.ID, pongCh)

	writeLoop(ctx, conn, sess.Frames, pongCh)
}

// readLoop handles browser->agent traffic: stdin and resize go straight to the manager; ping
// queues a pong for writeLoop (coder/websocket allows only one concurrent writer per
// connection, so every outbound write — session frames and pongs alike — goes through
// writeLoop).
func (hdl *Handler) readLoop(
	ctx context.Context,
	conn *websocket.Conn,
	sessionID string,
	pongCh chan<- struct{},
) {
	for {
		var msg clientFrame

		readErr := wsjson.Read(ctx, conn, &msg)
		if readErr != nil {
			return
		}

		switch msg.Type {
		case "stdin":
			hdl.mgr.Input(ctx, sessionID, msg.Data)
		case "resize":
			hdl.mgr.Resize(ctx, sessionID, msg.Cols, msg.Rows)
		case "ping":
			select {
			case pongCh <- struct{}{}:
			default:
			}
		}
	}
}

// writeLoop handles agent->browser traffic. Writes are blocking (D3): a slow browser client
// stalls this loop rather than dropping output, unlike the lag-close policy used by the
// general event stream (stream/handler.go).
func writeLoop(
	ctx context.Context,
	conn *websocket.Conn,
	frames <-chan wire.Envelope,
	pongCh <-chan struct{},
) {
	for {
		select {
		case env, ok := <-frames:
			if !ok {
				return
			}

			frame, isTerminal := translateFrame(&env)
			if frame == nil {
				continue
			}

			writeErr := wsjson.Write(ctx, conn, frame)
			if writeErr != nil {
				return
			}

			if isTerminal {
				return
			}
		case <-pongCh:
			writeErr := wsjson.Write(ctx, conn, pongFrame{Type: "pong"})
			if writeErr != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// translateFrame converts an agent-origin wire envelope into its browser-facing JSON frame.
// isTerminal reports whether the session has ended (exit or error) and no more frames follow.
//
//nolint:exhaustive // only terminal.* envelope types are ever sent to this session's channel
func translateFrame(env *wire.Envelope) (frame any, isTerminal bool) {
	switch env.Type {
	case wire.TypeTerminalStarted:
		var payload wire.TerminalStartedPayload

		err := json.Unmarshal(env.Payload, &payload)
		if err != nil {
			return nil, false
		}

		return startedFrame{
			Type:      "started",
			SessionID: payload.SessionID,
			Shell:     payload.Shell,
		}, false

	case wire.TypeTerminalOutput:
		var payload wire.TerminalOutputPayload

		err := json.Unmarshal(env.Payload, &payload)
		if err != nil {
			return nil, false
		}

		return stdoutFrame{Type: "stdout", Data: payload.Data}, false

	case wire.TypeTerminalEnd:
		var payload wire.TerminalEndPayload

		err := json.Unmarshal(env.Payload, &payload)
		if err != nil {
			return nil, true
		}

		if payload.Code != "" {
			return errorFrame{
				Type:    "error",
				Code:    string(payload.Code),
				Message: payload.Message,
			}, true
		}

		return exitFrame{Type: "exit", Code: payload.ExitCode, Reason: payload.Reason}, true

	default:
		return nil, false
	}
}

func writeStartError(ctx context.Context, conn *websocket.Conn, startErr error) {
	code, message := classifyStartErr(startErr)

	writeErr := wsjson.Write(ctx, conn, errorFrame{Type: "error", Code: code, Message: message})
	if writeErr != nil {
		logger.L().Warn("terminal: write start error frame", slog.String("err", writeErr.Error()))
	}
}

func classifyStartErr(startErr error) (code, message string) {
	switch {
	case errors.Is(startErr, terminal.ErrContainerNotFound):
		return "not_found", "container not found"
	case errors.Is(startErr, terminal.ErrNoAgent):
		return "no_agent", "no agent is managing this container"
	case errors.Is(startErr, terminal.ErrDisabled):
		return string(wire.ErrorCodeTerminalDisabled), "terminal sessions are disabled"
	default:
		return "internal", "failed to start terminal session"
	}
}

func parseDimension(raw string, fallback uint16) uint16 {
	if raw == "" {
		return fallback
	}

	const bitSize = 16

	val, err := strconv.ParseUint(raw, 10, bitSize)
	if err != nil {
		return fallback
	}

	return uint16(val)
}
