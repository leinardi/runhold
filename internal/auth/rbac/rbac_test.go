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

package rbac_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/driftlock/internal/auth/identity"
	"github.com/leinardi/driftlock/internal/auth/rbac"
)

func TestRequireRole(t *testing.T) {
	t.Parallel()

	okHandler := http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusOK)
	})

	cases := []struct {
		name       string
		required   identity.Role
		callerRole identity.Role
		hasIdent   bool
		wantStatus int
	}{
		{
			"no_identity_401",
			identity.RoleViewer,
			identity.RoleViewer,
			false,
			http.StatusUnauthorized,
		},
		{"viewer_needs_viewer_200", identity.RoleViewer, identity.RoleViewer, true, http.StatusOK},
		{
			"viewer_needs_admin_403",
			identity.RoleAdmin,
			identity.RoleViewer,
			true,
			http.StatusForbidden,
		},
		{"admin_needs_viewer_200", identity.RoleViewer, identity.RoleAdmin, true, http.StatusOK},
		{"admin_needs_admin_200", identity.RoleAdmin, identity.RoleAdmin, true, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mw := rbac.RequireRole(tc.required)(okHandler)

			ctx := context.Background()
			if tc.hasIdent {
				ctx = identity.NewContext(ctx, identity.Identity{Actor: "u", Role: tc.callerRole})
			}

			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status: got %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
