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
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/auth/admission"
	"github.com/leinardi/runhold/internal/auth/apitoken"
	"github.com/leinardi/runhold/internal/auth/identity"
)

// fakeGate admits unless refuse is set, and records what it was told.
type fakeGate struct {
	refuse bool

	mu        sync.Mutex
	costs     []admission.Cost
	successes int
	failures  []admission.Reason
}

func (gate *fakeGate) Admit(
	_ *http.Request,
	_ string,
	cost admission.Cost,
) (*admission.Attempt, *admission.Refusal) {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	gate.costs = append(gate.costs, cost)

	if gate.refuse {
		return nil, &admission.Refusal{
			Reason:     admission.ReasonThrottled,
			RetryAfter: 6 * time.Second,
		}
	}

	return admission.NewAttempt(gate.succeeded, gate.failed), nil
}

// Client counts each peer as its own client.
func (*fakeGate) Client(req *http.Request) string { return req.RemoteAddr }

func (gate *fakeGate) succeeded() {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	gate.successes++
}

func (gate *fakeGate) failed(reason admission.Reason) {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	gate.failures = append(gate.failures, reason)
}

func middleware(
	gate admission.Gate,
	tokens ...apitoken.TokenConfig,
) func(http.Handler) http.Handler {
	return apitoken.Middleware(apitoken.Config{Tokens: tokens, Gate: gate})
}

func writeTokenFile(t *testing.T, token string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "token")

	err := os.WriteFile(path, []byte(token), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	return path
}

// LoadTokens refuses a missing or empty token file by naming the token and its path, never any
// token's content, and still returns the tokens that loaded.
func TestLoadTokens(t *testing.T) {
	t.Parallel()

	good := writeTokenFile(t, "good-secret")
	empty := writeTokenFile(t, " \n")
	missing := filepath.Join(t.TempDir(), "absent")

	cases := []struct {
		name       string
		tokens     []apitoken.TokenConfig
		wantErr    error
		wantLoaded int
		wantNamed  []string
	}{
		{"all_good", []apitoken.TokenConfig{{Name: "ci", TokenFile: good}}, nil, 1, nil},
		{
			"missing",
			[]apitoken.TokenConfig{{Name: "ci", TokenFile: missing}},
			os.ErrNotExist,
			0,
			[]string{"ci", missing},
		},
		{
			"empty",
			[]apitoken.TokenConfig{{Name: "ci", TokenFile: empty}},
			apitoken.ErrEmptyTokenFile,
			0,
			[]string{"ci", empty},
		},
		{
			"one_bad_of_two",
			[]apitoken.TokenConfig{{Name: "ok", TokenFile: good}, {Name: "bad", TokenFile: empty}},
			apitoken.ErrEmptyTokenFile,
			1,
			[]string{"bad", empty},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			loaded, err := apitoken.LoadTokens(apitoken.Config{Tokens: tc.tokens})
			if len(loaded) != tc.wantLoaded {
				t.Errorf("loaded %d tokens, want %d", len(loaded), tc.wantLoaded)
			}

			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("LoadTokens error = %v, want nil", err)
				}

				return
			}

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("LoadTokens error = %v, want %v", err, tc.wantErr)
			}

			for _, want := range tc.wantNamed {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}

			if strings.Contains(err.Error(), "good-secret") {
				t.Errorf("error %q quotes a token", err)
			}
		})
	}
}

func TestMiddleware_ValidBearerToken(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "super-secret-viewer-token")

	var capturedIdent identity.Identity

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		capturedIdent, _ = identity.FromContext(req.Context())

		resp.WriteHeader(http.StatusOK)
	})

	mw := middleware(&fakeGate{},
		apitoken.TokenConfig{Name: "ci-viewer", Role: identity.RoleViewer, TokenFile: tokenPath},
	)(inner)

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
	mw := middleware(&fakeGate{},
		apitoken.TokenConfig{Name: "ws", Role: identity.RoleViewer, TokenFile: tokenPath},
	)(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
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
	mw := middleware(&fakeGate{},
		apitoken.TokenConfig{Name: "t", Role: identity.RoleViewer, TokenFile: tokenPath},
	)(http.NotFoundHandler())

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

	// QA-20: RFC 6750 §3 — a token that matched nothing is an invalid_token.
	const want = `Bearer realm="runhold", error="invalid_token"`
	if got := rec.Header().Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate: got %q, want %q", got, want)
	}
}

// A wrong token spends its reservation and is logged as unknown_token; a right one gives it back.
// Both are admitted as cheap comparisons, outside the global bcrypt bound.
func TestMiddleware_ReportsEachComparisonToTheGate(t *testing.T) {
	t.Parallel()

	gate := &fakeGate{}
	mw := middleware(
		gate,
		apitoken.TokenConfig{
			Name:      "t",
			Role:      identity.RoleViewer,
			TokenFile: writeTokenFile(t, "right"),
		},
	)(
		http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
			resp.WriteHeader(http.StatusOK)
		}),
	)

	for _, token := range []string{"wrong", "right"} {
		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			"/",
			http.NoBody,
		)
		req.Header.Set("Authorization", "Bearer "+token)
		mw.ServeHTTP(httptest.NewRecorder(), req)
	}

	if gate.successes != 1 || len(gate.failures) != 1 ||
		gate.failures[0] != admission.ReasonUnknownToken {
		t.Errorf(
			"gate saw %d successes and failures %v; want 1 and [unknown_token]",
			gate.successes,
			gate.failures,
		)
	}

	for _, cost := range gate.costs {
		if cost != admission.Cheap {
			t.Errorf("a token comparison was admitted as cost %d, want Cheap", cost)
		}
	}
}

// Token guessing is throttled like password guessing: a refused admission answers 429 with
// Retry-After, and even the right token is not looked at.
func TestMiddleware_RefusedAdmissionAnswers429(t *testing.T) {
	t.Parallel()

	reached := false
	mw := middleware(
		&fakeGate{refuse: true},
		apitoken.TokenConfig{
			Name:      "t",
			Role:      identity.RoleViewer,
			TokenFile: writeTokenFile(t, "right"),
		},
	)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }),
	)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.Header.Set("Authorization", "Bearer right")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests || reached {
		t.Errorf("status %d, reached %v; want 429 and the handler never reached", rec.Code, reached)
	}

	if got := rec.Header().Get("Retry-After"); got != "6" {
		t.Errorf("Retry-After: got %q, want 6", got)
	}
}

// The auth scheme is case-insensitive (RFC 9110 §11.1), so a client writing "bearer" presents the
// same credential; a scheme that is not Bearer at all presents none.
func TestMiddleware_SchemeIsCaseInsensitive(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "case-token")

	cases := []struct {
		name   string
		header string
		want   int
	}{
		{"canonical", "Bearer case-token", http.StatusOK},
		{"lower_case", "bearer case-token", http.StatusOK},
		{"upper_case", "BEARER case-token", http.StatusOK},
		{"mixed_case", "bEaReR case-token", http.StatusOK},
		{"other_scheme", "Token case-token", http.StatusUnauthorized},
		{"no_separator", "Bearercase-token", http.StatusUnauthorized},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mw := middleware(&fakeGate{},
				apitoken.TokenConfig{Name: "t", Role: identity.RoleViewer, TokenFile: tokenPath},
			)(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
				resp.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodGet, "/", http.NoBody,
			)
			req.Header.Set("Authorization", tc.header)

			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Errorf("status: got %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestMiddleware_NoToken(t *testing.T) {
	t.Parallel()

	tokenPath := writeTokenFile(t, "some-token")
	mw := middleware(&fakeGate{},
		apitoken.TokenConfig{Name: "t", Role: identity.RoleViewer, TokenFile: tokenPath},
	)(http.NotFoundHandler())

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}

	// QA-20: every 401 carries a challenge; with no token there is no error to name.
	const want = `Bearer realm="runhold"`
	if got := rec.Header().Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate: got %q, want %q", got, want)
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

	mw := middleware(&fakeGate{},
		apitoken.TokenConfig{Name: "ops", Role: identity.RoleAdmin, TokenFile: tokenPath},
	)(inner)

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
