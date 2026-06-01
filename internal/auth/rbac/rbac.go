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

// Package rbac provides role-based access control middleware.
package rbac

import (
	"net/http"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/auth/identity"
)

// RequireRole returns middleware that allows requests only if the caller has at
// least the given role. Must be chained after an auth middleware that sets the
// identity in context.
func RequireRole(required identity.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			ident, ok := identity.FromContext(req.Context())
			if !ok {
				apierr.WriteUnauthenticated(resp)

				return
			}

			if !ident.Role.HasAtLeast(required) {
				apierr.WriteForbidden(resp)

				return
			}

			next.ServeHTTP(resp, req)
		})
	}
}
