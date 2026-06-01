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

// Package localadmin provides an auth middleware backed by a bcrypt-hashed
// password stored in a file, verified via HTTP Basic auth.
package localadmin

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/auth/identity"
	"github.com/leinardi/driftlock/internal/logger"
)

const (
	wwwAuthenticate = "WWW-Authenticate"
	realmHeader     = `Basic realm="driftlock"`
)

// Config configures the local-admin auth middleware.
type Config struct {
	// PasswordFile is the path to a file containing a bcrypt-hashed password.
	PasswordFile string
}

// Middleware returns an http.Handler middleware that authenticates requests via
// HTTP Basic auth against a bcrypt-hashed password read from a file.
// Successful authentication grants RoleAdmin to the caller.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	hash, loadErr := loadHash(cfg.PasswordFile)
	if loadErr != nil {
		logger.L().Warn("local_admin password file unreadable; all requests will be rejected",
			slog.String("err", loadErr.Error()),
		)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			if loadErr != nil || hash == "" {
				apierr.WriteUnauthenticated(resp)

				return
			}

			_, password, ok := req.BasicAuth()
			if !ok {
				resp.Header().Set(wwwAuthenticate, realmHeader)
				apierr.WriteUnauthenticated(resp)

				return
			}

			if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
				apierr.WriteUnauthenticated(resp)

				return
			}

			ident := identity.Identity{
				Actor:  "admin",
				Role:   identity.RoleAdmin,
				Source: "local_admin",
			}
			next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
		})
	}
}

func loadHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read password file %q: %w", path, err)
	}

	return strings.TrimSpace(string(data)), nil
}
