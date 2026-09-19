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

package apitoken_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/leinardi/runhold/internal/auth/apitoken"
	"github.com/leinardi/runhold/internal/auth/identity"
)

func writeTokenFile(t *testing.T, token string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "token")

	err := os.WriteFile(path, []byte(token), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	return path
}

func TestMiddleware_ValidBearerToken(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "super-secret-viewer-token")

	var capturedIdent identity.Identity

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		capturedIdent, _ = identity.FromContext(req.Context())

		resp.WriteHeader(http.StatusOK)
	})

	mw := apitoken.Middleware([]apitoken.TokenConfig{
		{Name: "ci-viewer", Role: identity.RoleViewer, TokenFile: tokenPath},
	})(inner)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.Header.Set("Authorization", "Bearer super-secret-viewer-token")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	if capturedIdent.Actor != "ci-viewer" {
		t.Errorf("actor: got %q, want ci-viewer", capturedIdent.Actor)
	}

	if capturedIdent.Role != identity.RoleViewer {
		t.Errorf("role: got %q, want viewer", capturedIdent.Role)
	}

	if capturedIdent.Source != "api_token" {
		t.Errorf("source: got %q, want api_token", capturedIdent.Source)
	}
}

// TestMiddleware_QueryTokenIsNeverAccepted pins that a valid token in the query string does not
// authenticate: long-lived credentials never travel in URLs.
func TestMiddleware_QueryTokenIsNeverAccepted(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "ws-token")
	mw := apitoken.Middleware([]apitoken.TokenConfig{
		{Name: "ws", Role: identity.RoleViewer, TokenFile: tokenPath},
	})(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/?token=ws-token", http.NoBody,
	)

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}
}

func TestMiddleware_WrongToken(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "correct-token")
	mw := apitoken.Middleware([]apitoken.TokenConfig{
		{Name: "t", Role: identity.RoleViewer, TokenFile: tokenPath},
	})(http.NotFoundHandler())

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.Header.Set("Authorization", "Bearer wrong-token")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}
}

func TestMiddleware_NoToken(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "some-token")
	mw := apitoken.Middleware([]apitoken.TokenConfig{
		{Name: "t", Role: identity.RoleViewer, TokenFile: tokenPath},
	})(http.NotFoundHandler())

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}
}

func TestMiddleware_AdminToken(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "admin-secret")

	var capturedRole identity.Role

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		ident, _ := identity.FromContext(req.Context())
		capturedRole = ident.Role

		resp.WriteHeader(http.StatusOK)
	})

	mw := apitoken.Middleware([]apitoken.TokenConfig{
		{Name: "ops", Role: identity.RoleAdmin, TokenFile: tokenPath},
	})(inner)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.Header.Set("Authorization", "Bearer admin-secret")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	if capturedRole != identity.RoleAdmin {
		t.Errorf("role: got %q, want admin", capturedRole)
	}
}
