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

package stream

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/wsticket"
)

// maxTicketRequestBytes bounds the ticket request body; a valid one is well under 1 KiB.
const maxTicketRequestBytes = 4 << 10

// ticketRequest is the body of POST /api/stream/tickets.
type ticketRequest struct {
	Route       string `json:"route"`
	ContainerID string `json:"containerId,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
}

// ticketJSON is the response of POST /api/stream/tickets.
type ticketJSON struct {
	Ticket    string    `json:"ticket"`
	Route     string    `json:"route"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// TicketHandler serves POST /api/stream/tickets.
type TicketHandler struct {
	store *wsticket.Store
}

// NewTicketHandler returns a TicketHandler issuing from store.
func NewTicketHandler(store *wsticket.Store) *TicketHandler {
	return &TicketHandler{store: store}
}

// Issue trades the caller's credential for a single-use WebSocket ticket bound to the caller's
// identity and the requested route and target. It sits behind normal auth and CSRF like any
// other unsafe request; role checks for the route happen when the ticket is redeemed.
func (hdl *TicketHandler) Issue(resp http.ResponseWriter, req *http.Request) {
	// Set first, so no response of this endpoint — success or error — is ever cached.
	resp.Header().Set("Cache-Control", "no-store")

	ident, ok := identity.FromContext(req.Context())
	if !ok {
		apierr.WriteUnauthenticated(resp)

		return
	}

	var body ticketRequest

	dec := json.NewDecoder(http.MaxBytesReader(resp, req.Body, maxTicketRequestBytes))
	dec.DisallowUnknownFields()

	err := dec.Decode(&body)
	if err != nil || dec.More() {
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_body", "invalid request body")

		return
	}

	target := wsticket.Target{
		Route:       wsticket.Route(body.Route),
		ContainerID: body.ContainerID,
		SessionID:   body.SessionID,
	}

	ticket, expiresAt, err := hdl.store.Issue(ident, target)

	switch {
	case errors.Is(err, wsticket.ErrInvalidTarget):
		apierr.WriteError(
			resp,
			http.StatusBadRequest,
			"invalid_target",
			"route must be events or terminal; terminal needs exactly one of containerId and sessionId, events neither",
		)
	case errors.Is(err, wsticket.ErrTooManyOutstanding):
		apierr.WriteError(resp, http.StatusTooManyRequests, "too_many_tickets",
			"too many unredeemed tickets; retry after the outstanding ones expire")
	case err != nil:
		apierr.WriteInternal(resp, "issue stream ticket", err)
	default:
		apierr.WriteJSONStatus(resp, http.StatusCreated, "issue stream ticket", ticketJSON{
			Ticket:    ticket,
			Route:     body.Route,
			ExpiresAt: expiresAt.UTC(),
		})
	}
}
