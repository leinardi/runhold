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

// Package reverseproxy provides auth middleware that trusts a header set by an
// upstream reverse proxy (e.g. X-Forwarded-User).
package reverseproxy

import (
	"net/http"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/auth/identity"
)

const defaultTrustedHeader = "X-Forwarded-User"

// Config configures the reverse-proxy auth middleware.
type Config struct {
	// TrustedHeaderUser is the header name that carries the authenticated username.
	// Defaults to "X-Forwarded-User".
	TrustedHeaderUser string
	// RoleMap maps actor names to roles ("viewer" or "admin").
	// Actors not present in the map default to viewer.
	RoleMap map[string]string
}

// Middleware returns an http.Handler middleware that authenticates requests by
// reading TrustedHeaderUser and mapping the actor to a role via RoleMap.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	header := cfg.TrustedHeaderUser
	if header == "" {
		header = defaultTrustedHeader
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			actor := req.Header.Get(header)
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

func resolveRole(roleMap map[string]string, actor string) identity.Role {
	if roleMap != nil {
		if raw, ok := roleMap[actor]; ok && raw == string(identity.RoleAdmin) {
			return identity.RoleAdmin
		}
	}

	return identity.RoleViewer
}
