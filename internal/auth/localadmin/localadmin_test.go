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

package localadmin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/driftlock/internal/auth/identity"
	"github.com/leinardi/driftlock/internal/auth/localadmin"
)

func writeHashFile(t *testing.T, password string) string {
	t.Helper()

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	path := filepath.Join(t.TempDir(), "password.hash")

	err = os.WriteFile(path, hash, 0o600)
	if err != nil {
		t.Fatalf("write hash file: %v", err)
	}

	return path
}

func TestMiddleware_CorrectPassword(t *testing.T) {
	t.Parallel()

	hashFile := writeHashFile(t, "hunter2")

	var capturedIdent identity.Identity

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		capturedIdent, _ = identity.FromContext(req.Context())

		resp.WriteHeader(http.StatusOK)
	})

	mw := localadmin.Middleware(localadmin.Config{PasswordFile: hashFile})(inner)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.SetBasicAuth("admin", "hunter2")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	if capturedIdent.Role != identity.RoleAdmin {
		t.Errorf("role: got %q, want admin", capturedIdent.Role)
	}

	if capturedIdent.Source != "local_admin" {
		t.Errorf("source: got %q, want local_admin", capturedIdent.Source)
	}
}

func TestMiddleware_WrongPassword(t *testing.T) {
	t.Parallel()

	hashFile := writeHashFile(t, "hunter2")
	mw := localadmin.Middleware(localadmin.Config{PasswordFile: hashFile})(http.NotFoundHandler())

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.SetBasicAuth("admin", "wrongpassword")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}
}

func TestMiddleware_NoCredentials(t *testing.T) {
	t.Parallel()

	hashFile := writeHashFile(t, "hunter2")
	mw := localadmin.Middleware(localadmin.Config{PasswordFile: hashFile})(http.NotFoundHandler())

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}

	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("expected WWW-Authenticate header")
	}
}

func TestMiddleware_MissingFile(t *testing.T) {
	t.Parallel()

	mw := localadmin.Middleware(
		localadmin.Config{PasswordFile: "/nonexistent/path.hash"},
	)(
		http.NotFoundHandler(),
	)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.SetBasicAuth("admin", "anything")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}
}
