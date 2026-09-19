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
	"errors"
	"net/http"
	"strings"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/wsticket"
)

// ticketQueryParam is the upgrade URL's query parameter carrying the ticket.
const ticketQueryParam = "ticket"

// ticketAuth authenticates a WebSocket upgrade by redeeming a single-use ticket issued by
// POST /api/stream/tickets. It replaces the normal auth middleware on the two WebSocket routes: a
// browser cannot set an Authorization header on the handshake, and long-lived credentials never
// travel in a URL.
//
// The ticket is consumed only for a real WebSocket upgrade, so a plain GET to the same URL — a
// prefetch, a proxy health check, a misdirected link — cannot burn it. The redeemed identity is
// put on the context exactly where the auth middleware would have put it, so the RBAC middleware
// that follows applies the same role checks as on any other route.
func ticketAuth(store *wsticket.Store, route wsticket.Route) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			if !isWebSocketUpgrade(req) {
				apierr.WriteError(resp, http.StatusUpgradeRequired, "websocket_upgrade_required",
					"this endpoint only accepts a WebSocket upgrade")

				return
			}

			ident, err := store.Consume(
				req.URL.Query().Get(ticketQueryParam),
				ticketTarget(route, req),
			)
			if errors.Is(err, wsticket.ErrInvalidTicket) {
				apierr.WriteUnauthenticated(resp)

				return
			}

			if err != nil {
				apierr.WriteInternal(resp, "redeem stream ticket", err)

				return
			}

			next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
		})
	}
}

// ticketTarget is what the upgrade request asks to open, in the terms a ticket is bound to. For the
// terminal it follows the handler's own precedence — a sessionId means attach, whatever else is
// set — so the ticket is checked against the operation that will actually run.
func ticketTarget(route wsticket.Route, req *http.Request) wsticket.Target {
	target := wsticket.Target{Route: route}

	if route != wsticket.RouteTerminal {
		return target
	}

	query := req.URL.Query()

	if sessionID := query.Get("sessionId"); sessionID != "" {
		target.SessionID = sessionID
	} else {
		target.ContainerID = query.Get("containerId")
	}

	return target
}

// isWebSocketUpgrade reports whether req is a WebSocket opening handshake (RFC 6455 §4.1).
func isWebSocketUpgrade(req *http.Request) bool {
	if req.Method != http.MethodGet || !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") {
		return false
	}

	for _, value := range req.Header.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}

	return false
}
