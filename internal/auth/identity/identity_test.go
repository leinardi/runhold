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

package identity_test

import (
	"context"
	"testing"

	"github.com/leinardi/driftlock/internal/auth/identity"
)

func TestHasAtLeast(t *testing.T) {
	t.Parallel()

	cases := []struct {
		role     identity.Role
		required identity.Role
		want     bool
	}{
		{identity.RoleViewer, identity.RoleViewer, true},
		{identity.RoleViewer, identity.RoleAdmin, false},
		{identity.RoleAdmin, identity.RoleViewer, true},
		{identity.RoleAdmin, identity.RoleAdmin, true},
	}

	for _, tc := range cases {
		got := tc.role.HasAtLeast(tc.required)
		if got != tc.want {
			t.Errorf("Role(%q).HasAtLeast(%q) = %v, want %v", tc.role, tc.required, got, tc.want)
		}
	}
}

func TestContextRoundTrip(t *testing.T) {
	t.Parallel()

	ident := identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "reverse_proxy"}
	ctx := identity.NewContext(context.Background(), ident)

	got, ok := identity.FromContext(ctx)
	if !ok {
		t.Fatal("FromContext: expected identity, got none")
	}

	if got.Actor != ident.Actor || got.Role != ident.Role || got.Source != ident.Source {
		t.Errorf("FromContext: got %+v, want %+v", got, ident)
	}
}

func TestFromContext_Missing(t *testing.T) {
	t.Parallel()

	_, ok := identity.FromContext(context.Background())
	if ok {
		t.Error("FromContext: expected no identity in empty context")
	}
}
