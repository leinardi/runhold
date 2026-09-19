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

// Package apitoken provides an auth middleware backed by raw tokens stored in
// files. Tokens are loaded at startup and compared using constant-time
// comparison to prevent timing side-channel attacks.
package apitoken

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
)

// TokenConfig configures a single named API token backed by a file.
type TokenConfig struct {
	Name      string
	Role      identity.Role
	TokenFile string
}

type tokenEntry struct {
	name     string
	role     identity.Role
	rawToken []byte
}

// Middleware returns an http.Handler middleware that authenticates requests via
// a Bearer token from the Authorization header (never from the query string).
// Tokens are read from files at startup; raw values are never logged.
func Middleware(tokens []TokenConfig) func(http.Handler) http.Handler {
	entries := loadEntries(tokens)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			raw := extractBearer(req)
			if raw == "" {
				apierr.WriteUnauthenticated(resp)

				return
			}

			entry := matchToken(entries, raw)
			if entry == nil {
				apierr.WriteUnauthenticated(resp)

				return
			}

			ident := identity.Identity{Actor: entry.name, Role: entry.role, Source: "api_token"}
			next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
		})
	}
}

func loadEntries(tokens []TokenConfig) []tokenEntry {
	entries := make([]tokenEntry, 0, len(tokens))

	for _, tokenCfg := range tokens {
		data, err := os.ReadFile(tokenCfg.TokenFile)
		if err != nil {
			logger.L().Warn("api_token file unreadable; token skipped",
				slog.String("name", tokenCfg.Name),
				slog.String("err", err.Error()),
			)

			continue
		}

		raw := strings.TrimSpace(string(data))
		if raw == "" {
			continue
		}

		entries = append(entries, tokenEntry{
			name:     tokenCfg.Name,
			role:     tokenCfg.Role,
			rawToken: []byte(raw),
		})
	}

	return entries
}

// extractBearer reads the token from the Authorization header, and only from there. There is no
// query-string fallback on any route: a long-lived token in a URL ends up in proxy access logs and
// browser history. The WebSocket routes, whose browser clients cannot set the header, redeem a
// single-use ticket instead (POST /api/stream/tickets).
func extractBearer(req *http.Request) string {
	after, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}

	return strings.TrimSpace(after)
}

func matchToken(entries []tokenEntry, rawToken string) *tokenEntry {
	raw := []byte(rawToken)

	for idx := range entries {
		if subtle.ConstantTimeCompare(entries[idx].rawToken, raw) == 1 {
			return &entries[idx]
		}
	}

	return nil
}
