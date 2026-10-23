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

// Package reverseproxy provides auth middleware that trusts a header set by an
// upstream reverse proxy (e.g. X-Forwarded-User).
package reverseproxy

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/ratelimit"
)

const defaultTrustedHeader = "X-Forwarded-User"

// Untrusted-peer warnings per peer: one, then one a minute, for at most 1024 peers at once. The
// line exists for the operator whose proxy is not in server.trusted_proxies (localhost arriving
// over ::1 is the usual one); a client writing the header itself must not be able to flood it.
const (
	untrustedLogBurst   = 1
	untrustedLogRefill  = time.Minute
	untrustedLogMaxKeys = 1024
)

// Config configures the reverse-proxy auth middleware.
type Config struct {
	// TrustedHeaderUser is the header name that carries the authenticated username.
	// Defaults to "X-Forwarded-User".
	TrustedHeaderUser string
	// RoleMap maps actor names to roles ("viewer" or "admin").
	// Actors not present in the map default to viewer.
	RoleMap map[string]string
	// Peers decides which immediate peers are trusted proxies. The user header is read only
	// from a trusted peer; a request from any other peer is unauthenticated whatever it carries.
	// nil trusts nobody.
	Peers *clientip.Resolver
}

// Middleware returns an http.Handler middleware that authenticates requests by
// reading TrustedHeaderUser and mapping the actor to a role via RoleMap.
//
// The header is proof of identity only when it was written by the proxy, so it is believed only
// when the immediate peer is inside server.trusted_proxies. This does not help a client that can
// reach the controller directly from inside a trusted network — see security.md.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	header := cfg.TrustedHeaderUser
	if header == "" {
		header = defaultTrustedHeader
	}

	warnings := ratelimit.New(ratelimit.Config{
		Burst:   untrustedLogBurst,
		Refill:  untrustedLogRefill,
		MaxKeys: untrustedLogMaxKeys,
	})

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			values := req.Header.Values(header)
			if len(values) == 0 {
				apierr.WriteUnauthenticated(resp)

				return
			}

			if !cfg.Peers.PeerTrusted(req) {
				warnPeer(warnings, cfg.Peers, req, header, untrustedPeerMessage)
				apierr.WriteUnauthenticated(resp)

				return
			}

			// A proxy that appends rather than replaces leaves the client's own value beside its
			// own, as a second header line or merged into one with a comma. Which of them is the
			// proxy's cannot be told from here, so neither is believed.
			if len(values) > 1 || strings.Contains(values[0], ",") {
				warnPeer(warnings, cfg.Peers, req, header, ambiguousHeaderMessage)
				apierr.WriteUnauthenticated(resp)

				return
			}

			actor := values[0]
			if actor == "" {
				apierr.WriteUnauthenticated(resp)

				return
			}

			role := resolveRole(cfg.RoleMap, actor)
			ident := identity.Identity{Actor: actor, Role: role, Source: "reverse_proxy"}
			next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
		})
	}
}

const (
	untrustedPeerMessage   = "reverse_proxy user header from an untrusted peer ignored"
	ambiguousHeaderMessage = "reverse_proxy user header repeated or merged by the proxy; request refused"
)

// warnPeer says why a request's user header was not believed — it came from a peer outside
// server.trusted_proxies, or it carried more than one value — naming the peer and the header but
// never the header's values. It is counted under the peer's limit key, IPv6 per /64, so a host
// picking a fresh address in its /64 for every request still gets one budget; the line names the
// concrete address.
func warnPeer(
	warnings *ratelimit.Limiter,
	peers *clientip.Resolver,
	req *http.Request,
	header, message string,
) {
	key, ok := peers.LimitKey(req)
	if !ok {
		key = "unknown"
	}

	if !warnings.Allow(key) {
		return
	}

	peer := "unknown"
	if addr, parsed := clientip.PeerAddr(req); parsed {
		peer = addr.String()
	}

	logger.L().Warn(message,
		slog.String("peer", peer),
		slog.String("header", header),
	)
}

func resolveRole(roleMap map[string]string, actor string) identity.Role {
	if roleMap != nil {
		if raw, ok := roleMap[actor]; ok && raw == string(identity.RoleAdmin) {
			return identity.RoleAdmin
		}
	}

	return identity.RoleViewer
}
