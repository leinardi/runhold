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
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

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
	paramSessionID   = "sessionId"
	paramPreviousID  = "previousAttachmentId"
	paramTakeover    = "takeover"

	defaultCols = 80
	defaultRows = 24

	// frameTypeError is the browser-facing type of every failure frame.
	frameTypeError = "error"

	// pongBufSize buffers at most one pending pong reply — pings are a keepalive, not a
	// stream, so a stale duplicate can simply be dropped.
	pongBufSize = 1

	// sideBufSize buffers handler-originated notices (a dropped input chunk, a local error) so
	// the read loop can hand one to the write loop without waiting on it.
	sideBufSize = 4

	// writeTimeout bounds one WebSocket write. A browser that has stopped reading entirely is
	// caught by the acknowledgement-based slow-client detection; this catches the narrower case
	// of a single write that never completes.
	writeTimeout = 10 * time.Second
)

// BrowserReadDeadline is how long the server waits for any valid client frame before treating the
// socket as gone and detaching the session. The browser's own ping keeps it refreshed.
//
// A backgrounded tab can be throttled past this, which detaches rather than ends: the PTY survives
// and the tab resumes when it comes back. It is a var, not a const, only so tests can shorten it;
// production never changes it.
var BrowserReadDeadline = 120 * time.Second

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

// shellProbeFrame is one entry of the agent's shell probe trace, in probe order.
type shellProbeFrame struct {
	Path  string `json:"path"`
	Found bool   `json:"found"`
}

// startedFrame and attachedFrame both say how the shell was chosen: Custom when the browser asked
// for its own command, otherwise Tried is the probe trace (absent from an agent too old to send
// it). Carrying both on attached is what lets a resumed session show the same read-out.
type startedFrame struct {
	Type          string            `json:"type"`
	SessionID     string            `json:"sessionId"`
	AttachmentID  string            `json:"attachmentId"`
	Shell         string            `json:"shell"`
	Tried         []shellProbeFrame `json:"tried,omitempty"`
	Custom        bool              `json:"custom"`
	IdleTimeoutMs int64             `json:"idleTimeoutMs"`
}

type attachedFrame struct {
	Type            string            `json:"type"`
	SessionID       string            `json:"sessionId"`
	AttachmentID    string            `json:"attachmentId"`
	Shell           string            `json:"shell"`
	Tried           []shellProbeFrame `json:"tried,omitempty"`
	Custom          bool              `json:"custom"`
	IdleTimeoutMs   int64             `json:"idleTimeoutMs"`
	ReplayTruncated bool              `json:"replayTruncated"`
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

// errorFrame carries Tried only for shell_not_found: every candidate the agent probed.
type errorFrame struct {
	Type    string            `json:"type"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Tried   []shellProbeFrame `json:"tried,omitempty"`
}

type pongFrame struct {
	Type string `json:"type"`
}

// StreamHandler handles GET /api/stream/terminal in two modes.
//
// Start mode (containerId) opens a new session. Attach mode (sessionId) re-attaches to one that is
// already running — the same client reconnecting names the attachment it held in
// previousAttachmentId, and a different connection of the same owner must claim a live attachment
// explicitly with takeover=true.
//
// Closing this socket detaches; it does not end the session. The PTY survives until the session is
// ended, times out, or its agent goes away.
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

	conn, acceptErr := websocket.Accept(resp, req, nil)
	if acceptErr != nil {
		logger.L().Warn("terminal: websocket accept failed", slog.String("err", acceptErr.Error()))

		return
	}

	defer conn.CloseNow() //nolint:errcheck // best-effort close on session exit

	conn.SetReadLimit(wire.MaxMessageBytes)

	ctx := req.Context()
	ident, _ := identity.FromContext(ctx)

	att, openErr := hdl.open(ctx, ident, req.URL.Query())
	if openErr != nil {
		writeStartError(ctx, conn, openErr)
		conn.Close(websocket.StatusNormalClosure, "")

		return
	}

	// Detach, not stop: the session outlives this socket. Naming the attachment makes it a no-op
	// when this connection has already been replaced by another.
	//
	//nolint:contextcheck // Detach takes no context on purpose: it usually runs because the
	// request context is already gone, and it must still be applied
	defer hdl.mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	pongCh := make(chan struct{}, pongBufSize)
	sideCh := make(chan errorFrame, sideBufSize)

	go hdl.readLoop(ctx, conn, att, pongCh, sideCh)

	writeLoop(ctx, conn, att, pongCh, sideCh)
}

// open starts a new session or attaches to an existing one, depending on which parameters the
// browser supplied.
func (hdl *Handler) open(
	ctx context.Context,
	ident identity.Identity,
	query url.Values,
) (*terminal.Attachment, error) {
	cols := parseDimension(query.Get(paramCols), defaultCols)
	rows := parseDimension(query.Get(paramRows), defaultRows)

	sessionID := query.Get(paramSessionID)
	if sessionID != "" {
		att, err := hdl.mgr.Attach(ctx, ident, terminal.AttachParams{
			SessionID:            sessionID,
			PreviousAttachmentID: query.Get(paramPreviousID),
			Takeover:             query.Get(paramTakeover) == "true",
			Cols:                 cols,
			Rows:                 rows,
		})
		if err != nil {
			return nil, fmt.Errorf("attach terminal session: %w", err)
		}

		return att, nil
	}

	att, err := hdl.mgr.Start(ctx, ident, terminal.StartParams{
		ContainerID: query.Get(paramContainerID),
		Cmd:         query.Get(paramCmd),
		Cols:        cols,
		Rows:        rows,
	})
	if err != nil {
		return nil, fmt.Errorf("start terminal session: %w", err)
	}

	return att, nil
}

// readLoop handles browser→controller traffic. Every read is bounded by BrowserReadDeadline,
// refreshed by any valid frame, so a socket whose peer has vanished without a TCP reset is
// detected rather than held open forever.
//
// Its exit detaches immediately rather than leaving that to the deferred cleanup: a writer blocked
// on a socket nobody is reading has to be released now, not when the handler eventually returns.
func (hdl *Handler) readLoop(
	ctx context.Context,
	conn *websocket.Conn,
	att *terminal.Attachment,
	pongCh chan<- struct{},
	sideCh chan<- errorFrame,
) {
	reason := "client_disconnected"

	//nolint:contextcheck // see the Detach call in StreamHandler: the detach must outlive the
	// request context that just ended
	defer func() { hdl.mgr.Detach(att.SessionID, att.ID, reason) }()

	for {
		var msg clientFrame

		readCtx, cancel := context.WithTimeout(ctx, BrowserReadDeadline)
		readErr := wsjson.Read(readCtx, conn, &msg)

		cancel()

		if readErr != nil {
			if ctx.Err() == nil && readCtx.Err() != nil {
				reason = "read_deadline"
			}

			return
		}

		hdl.handleClientFrame(ctx, &msg, att, pongCh, sideCh)
	}
}

func (hdl *Handler) handleClientFrame(
	ctx context.Context,
	msg *clientFrame,
	att *terminal.Attachment,
	pongCh chan<- struct{},
	sideCh chan<- errorFrame,
) {
	switch msg.Type {
	case "stdin":
		err := hdl.mgr.Input(ctx, att.SessionID, att.ID, msg.Data)
		if errors.Is(err, terminal.ErrOutboundFull) {
			// The chunk is gone. Saying so is better than blocking this loop until the agent
			// socket recovers, which would hide the condition behind a frozen terminal.
			select {
			case sideCh <- errorFrame{
				Type:    frameTypeError,
				Code:    "input_dropped",
				Message: "input dropped: the connection to the node is saturated",
			}:
			default:
			}
		}
	case "resize":
		_ = hdl.mgr.Resize(ctx, att.SessionID, att.ID, msg.Cols, msg.Rows)
	case "ping":
		select {
		case pongCh <- struct{}{}:
		default:
		}
	}
}

// writeLoop is the single writer for this socket — coder/websocket allows only one — so session
// frames, pongs and handler-originated notices all go through it.
//
// It writes what Poll gives it and acknowledges only what actually reached the socket. That
// acknowledgement is what the session uses to notice a reader falling out of the replay buffer:
// a browser that has stopped reading is detected by what it has not written, not by a guess.
func writeLoop(
	ctx context.Context,
	conn *websocket.Conn,
	att *terminal.Attachment,
	pongCh <-chan struct{},
	sideCh <-chan errorFrame,
) {
	defer att.WriterDone()

	// Aborting cancels an in-flight write, which a plain deadline cannot do.
	writeCtx, cancelWrites := context.WithCancel(ctx)
	defer cancelWrites()

	go func() {
		select {
		case <-att.Abort:
			cancelWrites()
		case <-writeCtx.Done():
		}
	}()

	for {
		select {
		case <-att.Notify:
			if !drainFrames(writeCtx, conn, att) {
				return
			}
		case <-pongCh:
			if !writeFrame(writeCtx, conn, pongFrame{Type: "pong"}) {
				return
			}
		case frame := <-sideCh:
			if !writeFrame(writeCtx, conn, frame) {
				return
			}
		case <-att.Abort:
			return
		case <-ctx.Done():
			return
		}
	}
}

// drainFrames writes everything Poll has available. It returns false when the socket is finished —
// either a write failed or the session's final frame has gone out.
func drainFrames(ctx context.Context, conn *websocket.Conn, att *terminal.Attachment) bool {
	for {
		frame, ok := att.Poll()
		if !ok {
			return true
		}

		outbound, last := translateFrame(&frame, att)
		if outbound == nil {
			continue
		}

		if !writeFrame(ctx, conn, outbound) {
			return false
		}

		if frame.Kind == terminal.FrameOutput {
			att.Ack(frame.Offset)
		}

		if last {
			return false
		}
	}
}

func writeFrame(ctx context.Context, conn *websocket.Conn, frame any) bool {
	writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	return wsjson.Write(writeCtx, conn, frame) == nil
}

// translateFrame converts a session frame into its browser-facing JSON shape. last reports whether
// the session is over and no more frames follow.
func translateFrame(frame *terminal.Frame, att *terminal.Attachment) (out any, last bool) {
	switch frame.Kind {
	case terminal.FrameStarted:
		return startedFrame{
			Type:          "started",
			SessionID:     frame.SessionID,
			AttachmentID:  att.ID,
			Shell:         frame.Shell,
			Tried:         probeFrames(frame.Tried),
			Custom:        frame.Custom,
			IdleTimeoutMs: frame.IdleTimeoutMs,
		}, false

	case terminal.FrameAttached:
		return attachedFrame{
			Type:            "attached",
			SessionID:       frame.SessionID,
			AttachmentID:    att.ID,
			Shell:           frame.Shell,
			Tried:           probeFrames(frame.Tried),
			Custom:          frame.Custom,
			IdleTimeoutMs:   frame.IdleTimeoutMs,
			ReplayTruncated: frame.ReplayTruncated,
		}, false

	case terminal.FrameOutput:
		return stdoutFrame{Type: "stdout", Data: frame.Data}, false

	case terminal.FrameExit:
		return exitFrame{Type: "exit", Code: frame.ExitCode, Reason: frame.Reason}, true

	case terminal.FrameError:
		return errorFrame{
			Type:    frameTypeError,
			Code:    frame.Code,
			Message: frame.Message,
			Tried:   probeFrames(frame.Tried),
		}, true

	default:
		return nil, false
	}
}

// probeFrames copies the wire probe trace into the browser's own shape, so a change to the
// agent protocol cannot silently change the browser contract.
func probeFrames(tried []wire.TerminalShellProbe) []shellProbeFrame {
	if len(tried) == 0 {
		return nil
	}

	out := make([]shellProbeFrame, len(tried))
	for idx, probe := range tried {
		out[idx] = shellProbeFrame{Path: probe.Path, Found: probe.Found}
	}

	return out
}

func writeStartError(ctx context.Context, conn *websocket.Conn, startErr error) {
	code, message := classifyStartErr(startErr)

	writeErr := wsjson.Write(
		ctx,
		conn,
		errorFrame{Type: frameTypeError, Code: code, Message: message},
	)
	if writeErr != nil {
		logger.L().Warn("terminal: write start error frame", slog.String("err", writeErr.Error()))
	}
}

// classifyStartErr maps an open failure to the browser-facing error code. The codes are the
// browser's whole basis for deciding whether to retry automatically, prompt, or stop, so each
// distinct outcome gets its own rather than collapsing into "internal".
//

func classifyStartErr(startErr error) (code, message string) {
	if aborted, ok := errors.AsType[*terminal.PreviousAbortedError](startErr); ok {
		return aborted.Reason, "the previous attachment was replaced: " + aborted.Reason
	}

	switch {
	case errors.Is(startErr, terminal.ErrContainerNotFound):
		return "not_found", "container not found"
	case errors.Is(startErr, terminal.ErrNoAgent):
		return "no_agent", "no agent is managing this container"
	case errors.Is(startErr, terminal.ErrDisabled):
		return string(wire.ErrorCodeTerminalDisabled), "terminal sessions are disabled"
	case errors.Is(startErr, terminal.ErrSessionNotFound):
		return "session_not_found", "terminal session not found"
	case errors.Is(startErr, terminal.ErrNotOwner):
		return "not_owner", "this terminal session belongs to another identity"
	case errors.Is(startErr, terminal.ErrSessionStarting):
		return "session_starting", "the terminal session is still starting"
	case errors.Is(startErr, terminal.ErrSessionEnding):
		return "session_ending", "the terminal session is ending"
	case errors.Is(startErr, terminal.ErrAlreadyAttached):
		return "already_attached", "the terminal session is attached elsewhere"
	case errors.Is(startErr, terminal.ErrSessionLimit):
		return "session_limit", "the terminal session limit has been reached"
	case errors.Is(startErr, terminal.ErrClosing):
		return "closing", "the controller is shutting down"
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
