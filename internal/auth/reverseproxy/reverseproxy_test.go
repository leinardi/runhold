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

package reverseproxy_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/auth/reverseproxy"
	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/logtest"
)

func trustedPeers(t *testing.T, cidrs ...string) *clientip.Resolver {
	t.Helper()

	prefixes, err := clientip.ParsePrefixes(cidrs)
	if err != nil {
		t.Fatalf("ParsePrefixes: %v", err)
	}

	return clientip.New(prefixes)
}

// TestMiddleware_UntrustedPeerIsRejected pins that the user header is not proof of anything when
// it did not come from a trusted proxy: a client that reaches the controller directly and writes
// the header itself is unauthenticated, as is every request when no proxy is trusted at all.
func TestMiddleware_UntrustedPeerIsRejected(t *testing.T) {
	t.Parallel()

	cases := map[string]*clientip.Resolver{
		"peer_outside_trusted_network": trustedPeers(t, "10.0.0.0/8"),
		"no_trusted_proxies":           clientip.New(nil),
		"nil_resolver":                 nil,
	}

	for name, peers := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			reached := false
			inner := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
			mw := reverseproxy.Middleware(reverseproxy.Config{
				RoleMap: map[string]string{"alice": "admin"},
				Peers:   peers,
			})(inner)

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodGet,
				"/",
				http.NoBody,
			)
			req.RemoteAddr = "198.51.100.7:4000"
			req.Header.Set("X-Forwarded-User", "alice")

			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized || reached {
				t.Errorf(
					"status %d, reached handler %v; want 401 and not reached",
					rec.Code,
					reached,
				)
			}
		})
	}
}

func TestMiddleware(t *testing.T) {
	t.Parallel()

	roleMap := map[string]string{
		"alice": "admin",
		"bob":   "viewer",
	}

	cases := []struct {
		name       string
		header     []string
		wantStatus int
		wantActor  string
		wantRole   identity.Role
	}{
		{"no_header_401", nil, http.StatusUnauthorized, "", ""},
		{"empty_header_401", []string{""}, http.StatusUnauthorized, "", ""},
		{"alice_gets_admin", []string{"alice"}, http.StatusOK, "alice", identity.RoleAdmin},
		{"bob_gets_viewer", []string{"bob"}, http.StatusOK, "bob", identity.RoleViewer},
		{"unknown_gets_viewer", []string{"charlie"}, http.StatusOK, "charlie", identity.RoleViewer},
		// A proxy that appends leaves the client's value beside its own; neither is believed,
		// whichever comes first.
		{"repeated_header_401", []string{"alice", "bob"}, http.StatusUnauthorized, "", ""},
		{"repeated_same_value_401", []string{"bob", "bob"}, http.StatusUnauthorized, "", ""},
		{"comma_value_401", []string{"alice, bob"}, http.StatusUnauthorized, "", ""},
		{"comma_only_401", []string{","}, http.StatusUnauthorized, "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var capturedIdent identity.Identity

			inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
				capturedIdent, _ = identity.FromContext(req.Context())

				resp.WriteHeader(http.StatusOK)
			})

			mw := reverseproxy.Middleware(reverseproxy.Config{
				RoleMap: roleMap,
				Peers: trustedPeers(
					t,
					"192.0.2.0/24",
				), // httptest's default RemoteAddr is 192.0.2.1
			})(inner)

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodGet, "/", http.NoBody,
			)
			for _, value := range tc.header {
				req.Header.Add("X-Forwarded-User", value)
			}

			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status: got %d, want %d", rec.Code, tc.wantStatus)
			}

			if tc.wantStatus != http.StatusOK && capturedIdent != (identity.Identity{}) {
				t.Errorf("identity reached the handler: %+v", capturedIdent)
			}

			if tc.wantStatus == http.StatusOK {
				if capturedIdent.Actor != tc.wantActor {
					t.Errorf("actor: got %q, want %q", capturedIdent.Actor, tc.wantActor)
				}

				if capturedIdent.Role != tc.wantRole {
					t.Errorf("role: got %q, want %q", capturedIdent.Role, tc.wantRole)
				}

				if capturedIdent.Source != "reverse_proxy" {
					t.Errorf("source: got %q, want reverse_proxy", capturedIdent.Source)
				}
			}
		})
	}
}

func TestMiddleware_CustomHeader(t *testing.T) {
	t.Parallel()

	var capturedActor string

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		ident, _ := identity.FromContext(req.Context())
		capturedActor = ident.Actor

		resp.WriteHeader(http.StatusOK)
	})

	mw := reverseproxy.Middleware(reverseproxy.Config{
		TrustedHeaderUser: "X-Remote-User",
		Peers:             trustedPeers(t, "192.0.2.0/24"),
	})(inner)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.Header.Set("X-Remote-User", "dave")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	if capturedActor != "dave" {
		t.Errorf("actor: got %q, want dave", capturedActor)
	}
}

// QA-21: a user header from an untrusted peer is the usual misconfiguration (localhost arriving
// over ::1), so it is logged, naming the peer and the header but never the user, at most once a
// minute per peer. Not parallel: it captures the global logger.
func TestMiddleware_UntrustedPeerIsLogged(t *testing.T) {
	capture := logtest.Install(t)

	mw := reverseproxy.Middleware(reverseproxy.Config{Peers: trustedPeers(t, "10.0.0.0/8")})(
		http.NotFoundHandler(),
	)

	send := func(peer string) {
		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			"/",
			http.NoBody,
		)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-User", "alice")
		mw.ServeHTTP(httptest.NewRecorder(), req)
	}

	for range 5 {
		send("[::1]:4000")
	}

	// A host rotating addresses within its /64 is still one peer.
	send("[2001:db8:1:2::1]:4000")
	send("[2001:db8:1:2::ffff]:4000")

	send("198.51.100.7:4000")

	lines := capture.Lines()
	if len(lines) != 3 {
		t.Fatalf("logged %d lines, want one per peer: %q", len(lines), lines)
	}

	for idx, peer := range []string{"peer=::1", "peer=2001:db8:1:2::1", "peer=198.51.100.7"} {
		if !strings.Contains(lines[idx], peer) ||
			!strings.Contains(lines[idx], "header=X-Forwarded-User") {
			t.Errorf("line %d = %q, want it to name %s and the header", idx, lines[idx], peer)
		}

		if strings.Contains(lines[idx], "alice") {
			t.Errorf("line %d = %q names the user", idx, lines[idx])
		}
	}
}

// A repeated or merged user header from a trusted proxy is refused with a warning that names the
// peer and the header, never the values. Not parallel: it captures the global logger.
func TestMiddleware_AmbiguousHeaderIsLogged(t *testing.T) {
	capture := logtest.Install(t)

	mw := reverseproxy.Middleware(reverseproxy.Config{Peers: trustedPeers(t, "192.0.2.0/24")})(
		http.NotFoundHandler(),
	)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.Header.Add("X-Forwarded-User", "mallory")
	req.Header.Add("X-Forwarded-User", "alice")

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status: got %d, want 401", rec.Code)
	}

	lines := capture.Lines()
	if len(lines) != 1 {
		t.Fatalf("logged %d lines, want 1: %q", len(lines), lines)
	}

	if !strings.Contains(lines[0], "peer=192.0.2.1") ||
		!strings.Contains(lines[0], "header=X-Forwarded-User") ||
		!strings.Contains(lines[0], "repeated or merged") {
		t.Errorf("line = %q, want the peer, the header and the reason", lines[0])
	}

	if strings.Contains(lines[0], "alice") || strings.Contains(lines[0], "mallory") {
		t.Errorf("line = %q names a header value", lines[0])
	}
}
