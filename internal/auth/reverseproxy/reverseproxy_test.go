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

package reverseproxy_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/driftlock/internal/auth/identity"
	"github.com/leinardi/driftlock/internal/auth/reverseproxy"
)

func TestMiddleware(t *testing.T) {
	t.Parallel()

	roleMap := map[string]string{
		"alice": "admin",
		"bob":   "viewer",
	}

	cases := []struct {
		name       string
		header     string
		wantStatus int
		wantActor  string
		wantRole   identity.Role
	}{
		{"no_header_401", "", http.StatusUnauthorized, "", ""},
		{"alice_gets_admin", "alice", http.StatusOK, "alice", identity.RoleAdmin},
		{"bob_gets_viewer", "bob", http.StatusOK, "bob", identity.RoleViewer},
		{"unknown_gets_viewer", "charlie", http.StatusOK, "charlie", identity.RoleViewer},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var capturedIdent identity.Identity

			inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
				capturedIdent, _ = identity.FromContext(req.Context())

				resp.WriteHeader(http.StatusOK)
			})

			mw := reverseproxy.Middleware(reverseproxy.Config{RoleMap: roleMap})(inner)

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodGet, "/", http.NoBody,
			)
			if tc.header != "" {
				req.Header.Set("X-Forwarded-User", tc.header)
			}

			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status: got %d, want %d", rec.Code, tc.wantStatus)
			}

			if tc.wantStatus == http.StatusOK {
				if capturedIdent.Actor != tc.wantActor {
					t.Errorf("actor: got %q, want %q", capturedIdent.Actor, tc.wantActor)
				}

				if capturedIdent.Role != tc.wantRole {
					t.Errorf("role: got %q, want %q", capturedIdent.Role, tc.wantRole)
				}

				if capturedIdent.Source != "reverse_proxy" {
					t.Errorf("source: got %q, want reverse_proxy", capturedIdent.Source)
				}
			}
		})
	}
}

func TestMiddleware_CustomHeader(t *testing.T) {
	t.Parallel()

	var capturedActor string

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		ident, _ := identity.FromContext(req.Context())
		capturedActor = ident.Actor

		resp.WriteHeader(http.StatusOK)
	})

	mw := reverseproxy.Middleware(reverseproxy.Config{
		TrustedHeaderUser: "X-Remote-User",
	})(inner)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.Header.Set("X-Remote-User", "dave")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	if capturedActor != "dave" {
		t.Errorf("actor: got %q, want dave", capturedActor)
	}
}
