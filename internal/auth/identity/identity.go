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

// Package identity defines the authenticated caller type stored in request context.
package identity

import "context"

// Role represents the authorization level granted to a caller.
type Role string

const (
	// RoleViewer allows read-only access to inventory endpoints.
	RoleViewer Role = "viewer"
	// RoleAdmin extends viewer with write access to action endpoints.
	RoleAdmin Role = "admin"
)

// HasAtLeast reports whether r meets or exceeds required.
func (r Role) HasAtLeast(required Role) bool {
	if r == RoleAdmin {
		return true
	}

	return r == required
}

// SourceScheduler identifies an Identity synthesized by the internal maintenance scheduler
// (roadmap §16.4a) rather than an authenticated HTTP caller.
const SourceScheduler = "scheduler"

// Identity carries authenticated caller information attached to a request context.
type Identity struct {
	// Actor is the authenticated username or token name.
	Actor string
	// Role is the authorization level granted.
	Role Role
	// Source identifies the auth mode that produced this identity
	// ("reverse_proxy", "local_admin", "api_token", "scheduler").
	Source string
}

type contextKey struct{}

// NewContext returns a copy of ctx with ident attached.
func NewContext(ctx context.Context, ident Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, ident)
}

// FromContext returns the Identity stored in ctx, and whether one was set.
func FromContext(ctx context.Context) (Identity, bool) {
	ident, ok := ctx.Value(contextKey{}).(Identity)

	return ident, ok
}
