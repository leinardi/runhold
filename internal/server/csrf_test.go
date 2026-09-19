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
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/server"
)

// csrfMode is one auth mode of the matrix: the config that selects it, the credentials that
// authenticate as an admin under it, and whether its credential is ambient (sent by the browser on
// its own, so a cross-site request can ride on it).
type csrfMode struct {
	name         string
	cfg          config.AuthConfig
	authenticate func(req *http.Request)
	ambient      bool
}

func csrfModes(t *testing.T) []csrfMode {
	t.Helper()

	const password = "s3cr3t!"

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	dir := t.TempDir()
	hashFile := filepath.Join(dir, "password.hash")
	tokenFile := filepath.Join(dir, "token")

	err = os.WriteFile(hashFile, hash, 0o600)
	if err != nil {
		t.Fatalf("write hash file: %v", err)
	}

	err = os.WriteFile(tokenFile, []byte("csrf-test-token"), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	return []csrfMode{
		{
			name:         "none",
			cfg:          config.AuthConfig{Mode: config.AuthModeNone},
			authenticate: func(*http.Request) {},
		},
		{
			name: "api_tokens",
			cfg: config.AuthConfig{
				Mode: config.AuthModeAPITokens,
				APITokens: []config.APITokenAuthConfig{
					{Name: "ci", Role: "admin", TokenFile: tokenFile},
				},
			},
			authenticate: func(req *http.Request) {
				req.Header.Set("Authorization", "Bearer csrf-test-token")
			},
		},
		{
			name: "local_admin",
			cfg: config.AuthConfig{
				Mode:       config.AuthModeLocalAdmin,
				LocalAdmin: config.LocalAdminAuthConfig{PasswordFile: hashFile},
			},
			authenticate: func(req *http.Request) {
				creds := base64.StdEncoding.EncodeToString([]byte("admin:" + password))
				req.Header.Set("Authorization", "Basic "+creds)
			},
			ambient: true,
		},
		{
			name: "reverse_proxy",
			cfg: config.AuthConfig{
				Mode: config.AuthModeReverseProxy,
				ReverseProxy: config.ReverseProxyAuthConfig{
					RoleMap: map[string]string{"alice": "admin"},
				},
			},
			authenticate: func(req *http.Request) {
				req.Header.Set("X-Forwarded-User", "alice")
			},
			ambient: true,
		},
	}
}

// errorCode returns the code field of a JSON error body, or "" when the body is not one.
func errorCode(resp *http.Response) string {
	var body struct {
		Code string `json:"code"`
	}

	_ = json.NewDecoder(resp.Body).Decode(&body)

	return body.Code
}

// TestCSRF_AuthModeMethodMatrix drives real routes through the full router for every auth mode,
// safe and unsafe methods, with and without the CSRF header. The unsafe routes are the log-stream
// lifecycle ones (bodyless, and so form-submittable) and an admin action. An unsafe request under
// an ambient credential without the header is refused with csrf_header_required; every other
// combination reaches the handler, whatever it then answers.
func TestCSRF_AuthModeMethodMatrix(t *testing.T) {
	t.Parallel()

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/agents"},
		{http.MethodHead, "/api/agents"},
		{http.MethodPost, "/api/streams/no-such-stream/keepalive"},
		{http.MethodDelete, "/api/streams/no-such-stream"},
		{http.MethodPost, "/api/containers/c1/logs"},
		{http.MethodPost, "/api/containers/c1/restart"},
		{http.MethodDelete, "/api/terminal/sessions/no-such-session"},
	}

	for _, mode := range csrfModes(t) {
		testSrv := newAuthTestServer(t, mode.cfg)

		for _, route := range routes {
			for _, withHeader := range []bool{false, true} {
				name := mode.name + "/" + route.method + route.path
				if withHeader {
					name += "/with_header"
				}

				t.Run(name, func(t *testing.T) {
					t.Parallel()

					req, err := http.NewRequestWithContext(
						context.Background(), route.method, testSrv.URL+route.path, http.NoBody,
					)
					if err != nil {
						t.Fatalf("build request: %v", err)
					}

					mode.authenticate(req)

					if withHeader {
						req.Header.Set(server.CSRFHeader, server.CSRFHeaderValue)
					}

					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						t.Fatalf("execute request: %v", err)
					}

					defer func() { _ = resp.Body.Close() }()

					unsafe := route.method != http.MethodGet && route.method != http.MethodHead
					wantRefused := mode.ambient && unsafe && !withHeader

					refused := resp.StatusCode == http.StatusForbidden &&
						errorCode(resp) == "csrf_header_required"
					if refused != wantRefused {
						t.Errorf(
							"status %d, CSRF refusal = %v, want %v",
							resp.StatusCode,
							refused,
							wantRefused,
						)
					}

					if resp.StatusCode == http.StatusUnauthorized {
						t.Errorf("status 401: the mode's credentials did not authenticate")
					}
				})
			}
		}
	}
}

// TestCSRF_Middleware covers every method and identity source directly, including methods no
// route registers today and a wrong header value.
func TestCSRF_Middleware(t *testing.T) {
	t.Parallel()

	methods := []string{
		http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace,
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, "PROPFIND",
	}
	safe := map[string]bool{
		http.MethodGet:     true,
		http.MethodHead:    true,
		http.MethodOptions: true,
		http.MethodTrace:   true,
	}
	sources := map[string]bool{
		"none":          false,
		"api_token":     false,
		"local_admin":   true,
		"reverse_proxy": true,
	}
	headers := map[string]string{"absent": "", "wrong": "true", "valid": server.CSRFHeaderValue}

	for source, ambient := range sources {
		for _, method := range methods {
			for headerName, headerValue := range headers {
				t.Run(strings.Join([]string{source, method, headerName}, "/"), func(t *testing.T) {
					t.Parallel()

					reached := false
					handler := server.RequireCSRFHeaderForTest(http.HandlerFunc(
						func(http.ResponseWriter, *http.Request) { reached = true },
					))

					req, err := http.NewRequestWithContext(
						identity.NewContext(context.Background(), identity.Identity{
							Actor: "a", Role: identity.RoleAdmin, Source: source,
						}),
						method, "/api/x", http.NoBody,
					)
					if err != nil {
						t.Fatalf("build request: %v", err)
					}

					if headerValue != "" {
						req.Header.Set(server.CSRFHeader, headerValue)
					}

					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, req)

					wantReached := !ambient || safe[method] || headerValue == server.CSRFHeaderValue
					if reached != wantReached {
						t.Errorf(
							"reached handler = %v, want %v (status %d)",
							reached,
							wantReached,
							rec.Code,
						)
					}
				})
			}
		}
	}
}
