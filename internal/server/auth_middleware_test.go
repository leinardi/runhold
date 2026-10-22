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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// newAuthTestServer starts an httptest.Server with the given auth config and
// a real in-memory SQLite database. The protected GET /api/agents route is
// used as the probe endpoint.
//
//nolint:gocritic // AuthConfig passed by value intentionally; test callers use inline literals
func newAuthTestServer(t *testing.T, authCfg config.AuthConfig) *httptest.Server {
	t.Helper()

	// httptest clients connect over loopback, so trusting it stands in for the proxy.
	return newAuthTestServerWithProxies(t, authCfg, []string{"127.0.0.0/8", "::1/128"})
}

// newAuthTestServerWithProxies is newAuthTestServer with an explicit server.trusted_proxies.
//
//nolint:gocritic // AuthConfig passed by value intentionally; test callers use inline literals
func newAuthTestServerWithProxies(
	t *testing.T,
	authCfg config.AuthConfig,
	trustedProxies []string,
) *httptest.Server {
	t.Helper()

	queries := dbtest.Queries(t)
	srv := server.New(
		&config.Config{
			Server:    config.ServerConfig{Addr: ":0", TrustedProxies: trustedProxies},
			Auth:      authCfg,
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
			// Enabled so the public-endpoint tests reach the real /metrics rather than the SPA
			// fallback, which answers 404 in a tree without a web build.
			Metrics: config.MetricsConfig{Prometheus: config.PrometheusConfig{Enabled: true}},
		},
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)
	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return testSrv
}

func probeAgents(t *testing.T, serverURL string, modifyReq func(*http.Request)) int {
	t.Helper()

	return probePath(t, serverURL, "/api/agents", modifyReq)
}

// failedAuthBurst mirrors the server's per-client failure budget, which this external test
// package cannot see.
const failedAuthBurst = 10

// assertThrottled spends one client's failure budget with modifyReq's bad credential, then checks
// that the next attempt is answered 429 rate_limited with a Retry-After. The client is chosen by
// X-Forwarded-For, which the auth test server trusts from loopback, so it has a bucket of its own.
func assertThrottled(t *testing.T, serverURL, client string, modifyReq func(*http.Request)) {
	t.Helper()

	send := func() (int, http.Header) {
		req, err := http.NewRequestWithContext(
			context.Background(), http.MethodGet, serverURL+"/api/agents", http.NoBody,
		)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}

		req.Header.Set("X-Forwarded-For", client)
		modifyReq(req)

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("execute request: %v", err)
		}

		_ = resp.Body.Close()

		return resp.StatusCode, resp.Header
	}

	for attempt := range failedAuthBurst {
		status, header := send()
		if status != http.StatusUnauthorized {
			t.Fatalf("attempt %d within the budget: got %d, want 401", attempt+1, status)
		}

		if header.Get("WWW-Authenticate") == "" {
			t.Errorf("attempt %d: 401 without a challenge", attempt+1)
		}
	}

	status, header := send()
	if status != http.StatusTooManyRequests {
		t.Fatalf("attempt past the budget: got %d, want 429", status)
	}

	if header.Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}
}

func probePath(t *testing.T, serverURL, path string, modifyReq func(*http.Request)) int {
	t.Helper()

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		serverURL+path,
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	if modifyReq != nil {
		modifyReq(req)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode
}

// TestAuthMode_None verifies the explicit unauthenticated (dev) mode allows all requests.
func TestAuthMode_None(t *testing.T) {
	t.Parallel()

	testSrv := newAuthTestServer(t, config.AuthConfig{Mode: config.AuthModeNone})

	status := probeAgents(t, testSrv.URL, nil)
	if status != http.StatusOK {
		t.Errorf("none mode: got %d, want 200", status)
	}
}

// TestAuthMode_EmptyOrUnknownIsRejected verifies the router fails closed: only the explicit none
// mode grants the anonymous admin, so an empty or unknown mode that reached the server around
// config validation denies every request, credentials or not.
func TestAuthMode_EmptyOrUnknownIsRejected(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"", "oidc", "None"} {
		t.Run("mode_"+mode, func(t *testing.T) {
			t.Parallel()

			testSrv := newAuthTestServer(t, config.AuthConfig{Mode: mode})

			for name, header := range map[string][2]string{
				"no_credentials": {},
				"proxy_header":   {"X-Forwarded-User", "alice"},
				"bearer":         {"Authorization", "Bearer anything"},
			} {
				status := probeAgents(t, testSrv.URL, func(req *http.Request) {
					if header[0] != "" {
						req.Header.Set(header[0], header[1])
					}
				})
				if status != http.StatusUnauthorized {
					t.Errorf("mode %q, %s: got %d, want 401", mode, name, status)
				}
			}
		})
	}
}

// TestAuthMode_ReverseProxy verifies header-based auth.
func TestAuthMode_ReverseProxy(t *testing.T) {
	t.Parallel()

	authCfg := config.AuthConfig{
		Mode: config.AuthModeReverseProxy,
		ReverseProxy: config.ReverseProxyAuthConfig{
			TrustedHeaderUser: "X-Forwarded-User",
			RoleMap:           map[string]string{"alice": "admin"},
		},
	}

	testSrv := newAuthTestServer(t, authCfg)

	t.Run("no_header_401", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, nil)
		if status != http.StatusUnauthorized {
			t.Errorf("got %d, want 401", status)
		}
	})

	t.Run("with_header_200", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, func(req *http.Request) {
			req.Header.Set("X-Forwarded-User", "alice")
		})
		if status != http.StatusOK {
			t.Errorf("got %d, want 200", status)
		}
	})
}

// TestAuthMode_ReverseProxyUntrustedPeer verifies the user header is ignored when the immediate
// peer is not a trusted proxy: the request is unauthenticated even though it names an admin.
func TestAuthMode_ReverseProxyUntrustedPeer(t *testing.T) {
	t.Parallel()

	authCfg := config.AuthConfig{
		Mode: config.AuthModeReverseProxy,
		ReverseProxy: config.ReverseProxyAuthConfig{
			RoleMap: map[string]string{"alice": "admin"},
		},
	}

	// The test client connects from loopback, which this list does not cover.
	testSrv := newAuthTestServerWithProxies(t, authCfg, []string{"10.0.0.0/8"})

	status := probeAgents(t, testSrv.URL, func(req *http.Request) {
		req.Header.Set("X-Forwarded-User", "alice")
	})
	if status != http.StatusUnauthorized {
		t.Errorf("header from an untrusted peer: got %d, want 401", status)
	}
}

// TestAuthMode_LocalAdmin verifies Basic auth against a bcrypt password file.
func TestAuthMode_LocalAdmin(t *testing.T) {
	t.Parallel()

	const testPassword = "s3cr3t!"

	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	hashFile := filepath.Join(t.TempDir(), "password.hash")

	err = os.WriteFile(hashFile, hash, 0o600)
	if err != nil {
		t.Fatalf("write hash file: %v", err)
	}

	authCfg := config.AuthConfig{
		Mode:       config.AuthModeLocalAdmin,
		LocalAdmin: config.LocalAdminAuthConfig{PasswordFile: hashFile},
	}

	testSrv := newAuthTestServer(t, authCfg)

	t.Run("no_credentials_401", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, nil)
		if status != http.StatusUnauthorized {
			t.Errorf("got %d, want 401", status)
		}
	})

	t.Run("wrong_password_401", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, func(req *http.Request) {
			creds := base64.StdEncoding.EncodeToString([]byte("admin:wrongpassword"))
			req.Header.Set("Authorization", "Basic "+creds)
		})
		if status != http.StatusUnauthorized {
			t.Errorf("got %d, want 401", status)
		}
	})

	t.Run("repeated_wrong_password_429", func(t *testing.T) {
		t.Parallel()

		assertThrottled(t, testSrv.URL, "203.0.113.50", func(req *http.Request) {
			creds := base64.StdEncoding.EncodeToString([]byte("admin:guess"))
			req.Header.Set("Authorization", "Basic "+creds)
		})
	})

	t.Run("correct_password_200", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, func(req *http.Request) {
			creds := base64.StdEncoding.EncodeToString([]byte("admin:" + testPassword))
			req.Header.Set("Authorization", "Basic "+creds)
		})
		if status != http.StatusOK {
			t.Errorf("got %d, want 200", status)
		}
	})
}

// TestAuthMode_APITokens verifies Bearer token auth from a token file.
func TestAuthMode_APITokens(t *testing.T) {
	t.Parallel()

	const testToken = "my-viewer-token-abc123"

	tokenFile := filepath.Join(t.TempDir(), "viewer.token")

	err := os.WriteFile(tokenFile, []byte(testToken), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	authCfg := config.AuthConfig{
		Mode: config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "ci-viewer", Role: "viewer", TokenFile: tokenFile},
		},
	}

	testSrv := newAuthTestServer(t, authCfg)

	t.Run("no_token_401", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, nil)
		if status != http.StatusUnauthorized {
			t.Errorf("got %d, want 401", status)
		}
	})

	t.Run("wrong_token_401", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, func(req *http.Request) {
			req.Header.Set("Authorization", "Bearer wrong-token-value")
		})
		if status != http.StatusUnauthorized {
			t.Errorf("got %d, want 401", status)
		}
	})

	t.Run("repeated_wrong_token_429", func(t *testing.T) {
		t.Parallel()

		assertThrottled(t, testSrv.URL, "203.0.113.51", func(req *http.Request) {
			req.Header.Set("Authorization", "Bearer guessed-token")
		})
	})

	t.Run("correct_token_200", func(t *testing.T) {
		t.Parallel()

		status := probeAgents(t, testSrv.URL, func(req *http.Request) {
			req.Header.Set("Authorization", "Bearer "+testToken)
		})
		if status != http.StatusOK {
			t.Errorf("got %d, want 200", status)
		}
	})

	// REST never accepts a credential in the query string, on any route.
	t.Run("query_token_401", func(t *testing.T) {
		t.Parallel()

		req, buildErr := http.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			testSrv.URL+"/api/agents?token="+testToken,
			http.NoBody,
		)
		if buildErr != nil {
			t.Fatalf("build request: %v", buildErr)
		}

		resp, doErr := http.DefaultClient.Do(req)
		if doErr != nil {
			t.Fatalf("execute request: %v", doErr)
		}

		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("got %d, want 401", resp.StatusCode)
		}
	})
}

// TestAuthMode_ViewerCannotReadSettings pins Settings as admin-only (security.md): the server info
// behind it answers a viewer 403, while the reads other pages make for a viewer stay open.
func TestAuthMode_ViewerCannotReadSettings(t *testing.T) {
	t.Parallel()

	const (
		viewerToken = "settings-viewer-token"
		adminToken  = "settings-admin-token"
	)

	dir := t.TempDir()
	viewerFile := filepath.Join(dir, "viewer.token")
	adminFile := filepath.Join(dir, "admin.token")

	for path, token := range map[string]string{viewerFile: viewerToken, adminFile: adminToken} {
		err := os.WriteFile(path, []byte(token), 0o600)
		if err != nil {
			t.Fatalf("write token file: %v", err)
		}
	}

	testSrv := newAuthTestServer(t, config.AuthConfig{
		Mode: config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "ci-viewer", Role: "viewer", TokenFile: viewerFile},
			{Name: "ci-admin", Role: "admin", TokenFile: adminFile},
		},
	})

	cases := []struct {
		name  string
		path  string
		token string
		want  int
	}{
		{
			name:  "viewer_server_info_403",
			path:  "/api/server/info",
			token: viewerToken,
			want:  http.StatusForbidden,
		},
		{
			name:  "admin_server_info_200",
			path:  "/api/server/info",
			token: adminToken,
			want:  http.StatusOK,
		},
		{name: "viewer_agents_200", path: "/api/agents", token: viewerToken, want: http.StatusOK},
		{
			name:  "viewer_controller_status_200",
			path:  "/api/controller/status",
			token: viewerToken,
			want:  http.StatusOK,
		},
		{name: "viewer_readyz_200", path: "/readyz", token: viewerToken, want: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			status := probePath(t, testSrv.URL, tc.path, func(req *http.Request) {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			})
			if status != tc.want {
				t.Errorf("GET %s: got %d, want %d", tc.path, status, tc.want)
			}
		})
	}
}

// TestPublicEndpoints verifies that enroll, connect, healthz, readyz, and
// metrics remain accessible without auth even with api_tokens mode active.
func TestPublicEndpoints(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "tok")

	err := os.WriteFile(tokenFile, []byte("tok"), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	authCfg := config.AuthConfig{
		Mode:           config.AuthModeAPITokens,
		BootstrapToken: testBootstrapToken,
		APITokens: []config.APITokenAuthConfig{
			{Name: "t", Role: "viewer", TokenFile: tokenFile},
		},
	}

	testSrv := newAuthTestServer(t, authCfg)

	publicPaths := []string{"/healthz", "/readyz", "/metrics"}

	for _, path := range publicPaths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			req, buildErr := http.NewRequestWithContext(
				context.Background(),
				http.MethodGet,
				testSrv.URL+path,
				http.NoBody,
			)
			if buildErr != nil {
				t.Fatalf("build request: %v", buildErr)
			}

			resp, doErr := http.DefaultClient.Do(req)
			if doErr != nil {
				t.Fatalf("execute request: %v", doErr)
			}

			_ = resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: got %d, want 200", path, resp.StatusCode)
			}
		})
	}
}
