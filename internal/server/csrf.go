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

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/identity"
)

const (
	// CSRFHeader is the custom request header every unsafe request authenticated by an ambient
	// credential must carry. A browser attaches Basic credentials and proxy session cookies to a
	// cross-site form post on its own, but it cannot add a custom header to a cross-origin request
	// without a CORS preflight, which the controller never grants.
	//
	// It is spelled here in Go's canonical form; header names are case-insensitive, so this is the
	// X-Runhold-CSRF the web client and the docs write.
	CSRFHeader = "X-Runhold-Csrf"
	// CSRFHeaderValue is the only accepted value of CSRFHeader.
	CSRFHeaderValue = "1"
)

// ambientIdentitySources are the identity sources whose credential the browser sends by itself:
// HTTP Basic for local_admin, and whatever session a cookie-backed proxy holds for reverse_proxy.
// Bearer API tokens are attached explicitly by the client and cannot be forged cross-site; mode
// none has no credential to ride on.
var ambientIdentitySources = map[string]bool{
	"local_admin":   true,
	"reverse_proxy": true,
}

// requireCSRFHeader rejects an unsafe request whose identity comes from an ambient credential and
// that does not carry CSRFHeader. It must run after the auth middleware, which puts the identity on
// the context; requests without an identity are left to that middleware.
func requireCSRFHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if isSafeMethod(req.Method) || req.Header.Get(CSRFHeader) == CSRFHeaderValue {
			next.ServeHTTP(resp, req)

			return
		}

		ident, ok := identity.FromContext(req.Context())
		if ok && ambientIdentitySources[ident.Source] {
			apierr.WriteError(
				resp,
				http.StatusForbidden,
				"csrf_header_required",
				"state-changing requests must carry the "+CSRFHeader+" header",
			)

			return
		}

		next.ServeHTTP(resp, req)
	})
}

// isSafeMethod reports whether method is one RFC 9110 defines as safe (read-only).
func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	default:
		return false
	}
}
