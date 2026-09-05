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

package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const contentTypeJSON = "application/json"

// listSessionsTimeout bounds how long the list waits on session actors. Long enough that a busy
// actor still answers, short enough that a wedged one costs a partial list rather than a hung
// request.
const listSessionsTimeout = 2 * time.Second

// terminalSessionJSON is the wire shape of one live session. It carries no terminal output and no
// buffered replay: session contents leave the controller only through an authenticated owner's
// terminal WebSocket.
type terminalSessionJSON struct {
	SessionID     string            `json:"sessionId"`
	ContainerID   string            `json:"containerId"`
	ContainerName string            `json:"containerName"`
	NodeID        string            `json:"nodeId"`
	AgentID       string            `json:"agentId"`
	Owner         terminalOwnerJSON `json:"owner"`
	Shell         string            `json:"shell,omitempty"`
	State         string            `json:"state"`
	StartedAt     time.Time         `json:"startedAt"`
	LastInputAt   time.Time         `json:"lastInputAt"`
	AttachedAt    *time.Time        `json:"attachedAt,omitempty"`
	DetachedAt    *time.Time        `json:"detachedAt,omitempty"`
	AttachCount   int               `json:"attachCount"`
}

type terminalOwnerJSON struct {
	Source string `json:"source"`
	Actor  string `json:"actor"`
}

type terminalSessionListJSON struct {
	Items []terminalSessionJSON `json:"items"`
	Total int                   `json:"total"`
}

// ListSessions handles GET /api/terminal/sessions.
//
// Every live session, whoever started it. Terminal access is admin-only to begin with, so
// ownership limits who may attach — not who may see that a session exists, which is exactly what
// an operator needs in order to notice and end one.
func (hdl *Handler) ListSessions(resp http.ResponseWriter, req *http.Request) {
	items := []terminalSessionJSON{}

	if hdl.cfg.Enabled {
		// Bounded: each session is asked for its own facts by its own actor, and one wedged
		// actor must not hold the whole list until the browser gives up.
		ctx, cancel := context.WithTimeout(req.Context(), listSessionsTimeout)
		defer cancel()

		// Indexed rather than ranged: SessionInfo is wide enough that copying each one on the way
		// past is measurable, and nothing here needs a copy.
		sessions := hdl.mgr.Sessions(ctx)
		for idx := range sessions {
			info := &sessions[idx]

			items = append(items, terminalSessionJSON{
				SessionID:     info.ID,
				ContainerID:   info.ContainerID,
				ContainerName: info.ContainerName,
				NodeID:        info.NodeID,
				AgentID:       info.AgentID,
				Owner: terminalOwnerJSON{
					Source: info.Owner.Source,
					Actor:  info.Owner.Actor,
				},
				Shell:       info.Shell,
				State:       info.State,
				StartedAt:   info.StartedAt,
				LastInputAt: info.LastInputAt,
				AttachedAt:  info.AttachedAt,
				DetachedAt:  info.DetachedAt,
				AttachCount: info.AttachCount,
			})
		}
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(terminalSessionListJSON{
		Items: items,
		Total: len(items),
	})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode terminal sessions", encErr)
	}
}

// EndSession handles DELETE /api/terminal/sessions/{sessionId}.
//
// 204 means the controller stopped managing the session and asked the agent to detach. It does not
// mean the container process exited — Docker does not terminate an exec on detach — and the
// response wording, the confirm copy and the audit record all say so.
//
// The record comes first and fails closed: a session is never stopped without a record of who
// asked. That actor is the caller, which is not necessarily the session's owner, so it is a
// separate record from the terminal.end the session writes for itself.
func (hdl *Handler) EndSession(resp http.ResponseWriter, req *http.Request) {
	if !hdl.cfg.Enabled {
		apierr.WriteError(
			resp,
			http.StatusForbidden,
			string(wire.ErrorCodeTerminalDisabled),
			"terminal sessions are disabled",
		)

		return
	}

	sessionID := chi.URLParam(req, paramSessionID)
	ident, _ := identity.FromContext(req.Context())

	// Ending is a mutation of controller state: a browser that disconnects mid-request must not
	// leave the session half-ended, or ended with no record of who ended it.
	operation := opctx.Detach(req.Context(), 0)
	defer operation.Cancel()

	//nolint:contextcheck // deliberate: opctx.Detach hands us a context that outlives the request,
	// so a browser disconnect cannot leave the session half-ended or the record unwritten
	auditErr := hdl.mgr.RecordEndRequest(
		operation.Ctx, ident, sessionID, audit.ResultSuccess, nil,
	)
	if auditErr != nil {
		writeSessionErr(resp, auditErr, "record terminal end request")

		return
	}

	//nolint:contextcheck // see the audit write above: the end runs on the operation's context
	endErr := hdl.mgr.End(operation.Ctx, ident, sessionID)
	if endErr != nil {
		// The request is already recorded as accepted, so its refusal has to be recorded
		// too — otherwise the trail shows an end that looks granted. Best effort: when the
		// session has vanished outright there is nothing left to record against, and its
		// own terminal.end is the account of what happened to it.
		//nolint:contextcheck // see the audit write above
		refusalErr := hdl.mgr.RecordEndRequest(
			operation.Ctx, ident, sessionID, audit.ResultFailure, endErr,
		)
		if refusalErr != nil {
			// Losing this leaves the trail showing a request that looks granted, which is the
			// state the record exists to prevent. The request itself is already answered, so the
			// log is the only place left to say so.
			logger.L().Warn("record refused terminal end request",
				slog.String("session_id", sessionID),
				slog.String("err", refusalErr.Error()),
			)
		}

		writeSessionErr(resp, endErr, "end terminal session")

		return
	}

	resp.WriteHeader(http.StatusNoContent)
}

// writeSessionErr maps a manager error onto the endpoint's status codes.
//
// A session that ended or began ending between the lookup and the act is a 404 or a 409: nothing
// was done to it here. Unlike quarantines.Acknowledge, which audits after acting, this endpoint
// audits before acting — so a refused end still leaves a record of who asked, followed by a
// failure record saying it was refused.
func writeSessionErr(resp http.ResponseWriter, err error, action string) {
	switch {
	case errors.Is(err, terminal.ErrSessionNotFound):
		apierr.WriteNotFound(resp)
	case errors.Is(err, terminal.ErrSessionEnding):
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"session_ending",
			"the terminal session is already ending",
		)
	default:
		apierr.WriteInternal(resp, action, err)
	}
}
