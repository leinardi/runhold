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

package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAPIRouteParity(t *testing.T) {
	doc := loadOpenAPIDocument(t)
	expected := collectOpenAPIRoutes(doc)
	actual := collectChiRoutes(t, newOpenAPIRouteTestHandler(t))

	undocumented := routeKeyDiff(actual, expected)

	unimplemented := routeKeyDiff(expected, actual)
	if len(undocumented) > 0 || len(unimplemented) > 0 {
		t.Fatal(formatRouteParityError(undocumented, unimplemented))
	}
}

// QA-42: HEAD is answered wherever GET is, with GET's status and headers and no body, and a wrong
// method is a 405 whose Allow header names the methods that are routed.
func TestAPIRouting_HeadAndMethodNotAllowed(t *testing.T) {
	handler := newOpenAPIRouteTestHandler(t)

	serve := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		return rec
	}

	get := serve(http.MethodGet, "/api/me")
	head := serve(http.MethodHead, "/api/me")

	// The recorder keeps whatever the handler writes; net/http drops a HEAD body on the wire.
	if head.Code != get.Code || head.Code != http.StatusOK {
		t.Errorf("HEAD /api/me = %d, GET = %d; want both 200", head.Code, get.Code)
	}

	if head.Header().Get("Content-Type") != get.Header().Get("Content-Type") {
		t.Errorf(
			"HEAD Content-Type %q, GET %q",
			head.Header().Get("Content-Type"),
			get.Header().Get("Content-Type"),
		)
	}

	notAllowed := serve(http.MethodPut, "/api/me")
	if notAllowed.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT /api/me = %d, want 405", notAllowed.Code)
	}

	if got := notAllowed.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q, want %q", got, "GET, HEAD")
	}

	multi := serve(http.MethodPut, "/api/services/svc-1")
	if got := multi.Header().Get("Allow"); got != "GET, HEAD, DELETE" {
		t.Errorf("Allow for a service = %q, want %q", got, "GET, HEAD, DELETE")
	}
}
