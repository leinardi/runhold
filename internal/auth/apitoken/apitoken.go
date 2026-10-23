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
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/admission"
	"github.com/leinardi/runhold/internal/auth/bearer"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	wwwAuthenticate = "WWW-Authenticate"
	// challengeMissing answers a request that carried no token (RFC 6750 §3); challengeInvalid one
	// whose token matched nothing.
	challengeMissing = `Bearer realm="runhold"`
	challengeInvalid = `Bearer realm="runhold", error="invalid_token"`

	// mode is how this check names itself to the admission gate and in its failure logs.
	mode = "api_tokens"
)

// Config configures the API-token auth middleware.
type Config struct {
	// Tokens are the configured tokens, each read from its file at startup.
	Tokens []TokenConfig
	// Gate admits each token comparison. The comparison is cheap, but a token guesser is throttled
	// like a password guesser. nil is admission.ClosedGate: no token is compared, so none authenticates.
	Gate admission.Gate
}

// TokenConfig configures a single named API token backed by a file.
type TokenConfig struct {
	Name      string
	Role      identity.Role
	TokenFile string
}

// ErrEmptyTokenFile is a token file with nothing in it but whitespace.
var ErrEmptyTokenFile = errors.New("api token file is empty")

// Token is one configured API token, loaded from its file. The raw value is unexported: it is
// compared and never read back out.
type Token struct {
	name     string
	role     identity.Role
	rawToken []byte
}

// Middleware returns an http.Handler middleware that authenticates requests via
// a Bearer token from the Authorization header (never from the query string).
// Tokens are read from files at startup; raw values are never logged.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	// The controller refuses to start on an unusable token file (LoadTokens in main), so this is the
	// second lock: a construction path that skipped that check still drops the token, so it
	// authenticates nobody, while the tokens that did load keep working.
	entries, loadErr := LoadTokens(cfg)
	if loadErr != nil {
		logger.L().
			Warn("api_token file unusable; token skipped", slog.String("err", loadErr.Error()))
	}

	gate := cfg.Gate
	if gate == nil {
		gate = admission.ClosedGate{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			raw := extractBearer(req)
			if raw == "" {
				resp.Header().Set(wwwAuthenticate, challengeMissing)
				apierr.WriteUnauthenticated(resp)

				return
			}

			attempt, refusal := gate.Admit(req, mode, admission.Cheap)
			if refusal != nil {
				admission.WriteRefusal(resp, refusal)

				return
			}

			entry := matchToken(entries, raw)
			if entry == nil {
				attempt.Failed(admission.ReasonUnknownToken)
				resp.Header().Set(wwwAuthenticate, challengeInvalid)
				apierr.WriteUnauthenticated(resp)

				return
			}

			attempt.Succeeded()

			ident := identity.Identity{Actor: entry.name, Role: entry.role, Source: "api_token"}
			next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
		})
	}
}

// LoadTokens reads every configured token from its file. A file that cannot be read or holds
// nothing is an error naming the token and the path, never the content; the error joins every such
// file, and the tokens that did load are returned beside it.
func LoadTokens(cfg Config) ([]Token, error) {
	entries := make([]Token, 0, len(cfg.Tokens))

	var errs []error

	for _, tokenCfg := range cfg.Tokens {
		data, err := os.ReadFile(tokenCfg.TokenFile)
		if err != nil {
			errs = append(errs, fmt.Errorf("api token %q: read token file: %w", tokenCfg.Name, err))

			continue
		}

		raw := strings.TrimSpace(string(data))
		if raw == "" {
			errs = append(
				errs,
				fmt.Errorf(
					"api token %q: %w: %q",
					tokenCfg.Name,
					ErrEmptyTokenFile,
					tokenCfg.TokenFile,
				),
			)

			continue
		}

		entries = append(entries, Token{
			name:     tokenCfg.Name,
			role:     tokenCfg.Role,
			rawToken: []byte(raw),
		})
	}

	return entries, errors.Join(errs...)
}

// extractBearer reads the token from the Authorization header, and only from there. There is no
// query-string fallback on any route: a long-lived token in a URL ends up in proxy access logs and
// browser history. The WebSocket routes, whose browser clients cannot set the header, redeem a
// single-use ticket instead (POST /api/stream/tickets).
func extractBearer(req *http.Request) string {
	token, _ := bearer.Token(req.Header.Get("Authorization"))

	return token
}

func matchToken(entries []Token, rawToken string) *Token {
	raw := []byte(rawToken)

	for idx := range entries {
		if subtle.ConstantTimeCompare(entries[idx].rawToken, raw) == 1 {
			return &entries[idx]
		}
	}

	return nil
}
