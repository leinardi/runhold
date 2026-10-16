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
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
)

// securityHeaders sets the headers every response carries, whatever serves it: no MIME sniffing,
// no referrer sent to another origin, and no framing. The SPA's HTML adds its own CSP (static.go).
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		header := resp.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Frame-Options", "DENY")

		next.ServeHTTP(resp, req)
	})
}

// noStore marks every API answer uncacheable: they describe live state, and several carry what
// only an authenticated caller may read, which no shared cache should keep.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		resp.Header().Set("Cache-Control", "no-store")

		next.ServeHTTP(resp, req)
	})
}

// apiNotFound answers an unknown /api path with the error envelope, not chi's plain text.
func apiNotFound(resp http.ResponseWriter, _ *http.Request) {
	apierr.WriteNotFound(resp)
}

// methodsToProbe are the methods a 405's Allow header is built from.
var methodsToProbe = []string{
	http.MethodGet,
	http.MethodHead,
	http.MethodPost,
	http.MethodPut,
	http.MethodPatch,
	http.MethodDelete,
}

// apiMethodNotAllowed answers a known /api path asked with the wrong method: the error envelope,
// and the Allow header chi's own handler would have sent, rebuilt by asking routes which methods
// match. HEAD is allowed wherever GET is, because the API router answers HEAD with GET's handler.
func apiMethodNotAllowed(routes chi.Routes) http.HandlerFunc {
	return func(resp http.ResponseWriter, req *http.Request) {
		allowed := make([]string, 0, len(methodsToProbe))

		for _, method := range methodsToProbe {
			probe := method
			if method == http.MethodHead {
				probe = http.MethodGet
			}

			if routes.Match(chi.NewRouteContext(), probe, req.URL.Path) {
				allowed = append(allowed, method)
			}
		}

		if len(allowed) > 0 {
			resp.Header().Set("Allow", strings.Join(allowed, ", "))
		}

		apierr.WriteError(resp, http.StatusMethodNotAllowed, "method_not_allowed",
			"method not allowed for this resource")
	}
}
