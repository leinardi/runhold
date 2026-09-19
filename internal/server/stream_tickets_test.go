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
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/wsticket"
)

// ticketResponse is a fully read response of POST /api/stream/tickets.
type ticketResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// code returns the code field of a JSON error body, or "" when the body is not one.
func (r ticketResponse) code() string {
	var body struct {
		Code string `json:"code"`
	}

	_ = json.Unmarshal(r.Body, &body)

	return body.Code
}

// postTicket sends POST /api/stream/tickets with body and returns the read response.
func postTicket(
	ctx context.Context,
	t *testing.T,
	serverURL, body string,
	modify func(*http.Request),
) ticketResponse {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		serverURL+"/api/stream/tickets",
		strings.NewReader(body),
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	req.Header.Set("Content-Type", "application/json")

	if modify != nil {
		modify(req)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}

	return ticketResponse{StatusCode: resp.StatusCode, Header: resp.Header, Body: raw}
}

// issueTicketFor requests a ticket for the WebSocket URL wsURL — route and terminal target read
// from the URL itself — authenticating the request with bearer when it is not empty.
func issueTicketFor(ctx context.Context, t *testing.T, wsURL, bearer string) string {
	t.Helper()

	parsed, err := url.Parse(wsURL)
	if err != nil {
		t.Fatalf("parse %q: %v", wsURL, err)
	}

	body := map[string]string{"route": "events"}

	if strings.HasSuffix(parsed.Path, "/stream/terminal") {
		body["route"] = "terminal"

		if sessionID := parsed.Query().Get("sessionId"); sessionID != "" {
			body["sessionId"] = sessionID
		} else {
			body["containerId"] = parsed.Query().Get("containerId")
		}
	}

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal ticket request: %v", err)
	}

	httpBase := "http" + strings.TrimPrefix(parsed.Scheme, "ws") + "://" + parsed.Host

	resp := postTicket(ctx, t, httpBase, string(raw), func(req *http.Request) {
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue ticket for %s: status %d: %s", wsURL, resp.StatusCode, resp.Body)
	}

	var ticket struct {
		Ticket string `json:"ticket"`
	}

	err = json.Unmarshal(resp.Body, &ticket)
	if err != nil {
		t.Fatalf("decode ticket: %v", err)
	}

	return ticket.Ticket
}

// withTicket returns wsURL with a freshly issued ticket appended.
func withTicket(ctx context.Context, t *testing.T, wsURL, bearer string) string {
	t.Helper()

	sep := "?"
	if strings.Contains(wsURL, "?") {
		sep = "&"
	}

	return wsURL + sep + "ticket=" + url.QueryEscape(issueTicketFor(ctx, t, wsURL, bearer))
}

func TestStreamTickets_Issue(t *testing.T) {
	t.Parallel()

	testSrv := newAuthTestServer(t, config.AuthConfig{Mode: config.AuthModeNone})

	for name, body := range map[string]string{
		"events":          `{"route":"events"}`,
		"terminal_start":  `{"route":"terminal","containerId":"c1"}`,
		"terminal_attach": `{"route":"terminal","sessionId":"s1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			before := time.Now()
			resp := postTicket(t.Context(), t, testSrv.URL, body, nil)

			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("status %d, want 201", resp.StatusCode)
			}

			if got := resp.Header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}

			var ticket struct {
				Ticket    string    `json:"ticket"`
				Route     string    `json:"route"`
				ExpiresAt time.Time `json:"expiresAt"`
			}

			err := json.Unmarshal(resp.Body, &ticket)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}

			if len(ticket.Ticket) < 22 {
				t.Errorf("ticket %q is shorter than 128 bits of entropy", ticket.Ticket)
			}

			ttl := ticket.ExpiresAt.Sub(before)
			if ttl <= 0 || ttl > wsticket.DefaultTTL+time.Second {
				t.Errorf("expiresAt is %v from now, want about %v", ttl, wsticket.DefaultTTL)
			}
		})
	}
}

func TestStreamTickets_RejectsInvalidRequests(t *testing.T) {
	t.Parallel()

	testSrv := newAuthTestServer(t, config.AuthConfig{Mode: config.AuthModeNone})

	for name, body := range map[string]string{
		"empty":               ``,
		"not_json":            `route=events`,
		"unknown_field":       `{"route":"events","token":"x"}`,
		"trailing_data":       `{"route":"events"}{"route":"events"}`,
		"unknown_route":       `{"route":"logs"}`,
		"events_with_target":  `{"route":"events","containerId":"c1"}`,
		"terminal_no_target":  `{"route":"terminal"}`,
		"terminal_two_target": `{"route":"terminal","containerId":"c1","sessionId":"s1"}`,
		"oversized":           `{"route":"events","containerId":"` + strings.Repeat("x", 8<<10) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			resp := postTicket(t.Context(), t, testSrv.URL, body, nil)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status %d, want 400", resp.StatusCode)
			}

			if got := resp.Header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store on errors too", got)
			}
		})
	}
}

func TestStreamTickets_PerIdentityBound(t *testing.T) {
	t.Parallel()

	testSrv := newAuthTestServer(t, config.AuthConfig{Mode: config.AuthModeNone})

	for range wsticket.DefaultMaxPerIdentity {
		resp := postTicket(t.Context(), t, testSrv.URL, `{"route":"events"}`, nil)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status %d before the bound, want 201", resp.StatusCode)
		}
	}

	resp := postTicket(t.Context(), t, testSrv.URL, `{"route":"events"}`, nil)
	if resp.StatusCode != http.StatusTooManyRequests || resp.code() != "too_many_tickets" {
		t.Errorf("status %d over the bound, want 429 too_many_tickets", resp.StatusCode)
	}
}

// TestStreamTickets_BehindAuthAndCSRF pins that the ticket endpoint is an ordinary protected,
// unsafe request: no credential means 401, and an ambient credential without the CSRF header is
// refused like any other POST.
func TestStreamTickets_BehindAuthAndCSRF(t *testing.T) {
	t.Parallel()

	testSrv := newAuthTestServer(t, config.AuthConfig{
		Mode: config.AuthModeReverseProxy,
		ReverseProxy: config.ReverseProxyAuthConfig{
			RoleMap: map[string]string{"alice": "viewer"},
		},
	})

	resp := postTicket(t.Context(), t, testSrv.URL, `{"route":"events"}`, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no credential: status %d, want 401", resp.StatusCode)
	}

	resp = postTicket(t.Context(), t, testSrv.URL, `{"route":"events"}`, func(req *http.Request) {
		req.Header.Set("X-Forwarded-User", "alice")
	})
	if resp.StatusCode != http.StatusForbidden || resp.code() != "csrf_header_required" {
		t.Errorf("no CSRF header: status %d, want 403 csrf_header_required", resp.StatusCode)
	}

	resp = postTicket(t.Context(), t, testSrv.URL, `{"route":"events"}`, func(req *http.Request) {
		req.Header.Set("X-Forwarded-User", "alice")
		req.Header.Set(server.CSRFHeader, server.CSRFHeaderValue)
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("viewer with CSRF header: status %d, want 201", resp.StatusCode)
	}
}

// ticketTokens builds an api_tokens config with one viewer and one admin token.
func ticketTokens(t *testing.T) config.AuthConfig {
	t.Helper()

	dir := t.TempDir()
	viewerFile := filepath.Join(dir, "viewer")
	adminFile := filepath.Join(dir, "admin")

	for file, token := range map[string]string{viewerFile: "viewer-tok", adminFile: "admin-tok"} {
		err := os.WriteFile(file, []byte(token), 0o600)
		if err != nil {
			t.Fatalf("write token file: %v", err)
		}
	}

	return config.AuthConfig{
		Mode: config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "viewer", Role: "viewer", TokenFile: viewerFile},
			{Name: "admin", Role: "admin", TokenFile: adminFile},
		},
	}
}

// dialStatus dials wsURL and returns the handshake's HTTP status: 101 when it upgraded.
func dialStatus(t *testing.T, wsURL string) int {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err == nil {
		conn.CloseNow()

		return http.StatusSwitchingProtocols
	}

	if resp == nil {
		t.Fatalf("dial %s failed without an HTTP response: %v", wsURL, err)
	}

	_ = resp.Body.Close()

	return resp.StatusCode
}

// TestStreamTickets_UpgradeRoutes drives the two WebSocket routes end to end: a ticket issued to an
// identity opens exactly the route its role allows, once, and nothing else authenticates them.
func TestStreamTickets_UpgradeRoutes(t *testing.T) {
	t.Parallel()

	sq, _ := newTerminalTestServer(t, ticketTokens(t), config.TerminalConfig{
		Enabled: true, DefaultShells: []string{"/bin/sh"},
		MaxSessions: 4, MaxSessionsPerOwner: 4, MaxSessionsPerAgent: 4,
	})
	wsBase := "ws" + strings.TrimPrefix(sq.URL, "http")
	eventsURL := wsBase + "/api/stream/events"
	terminalURL := wsBase + "/api/stream/terminal?containerId=c1"

	t.Run("viewer_ticket_upgrades_event_stream", func(t *testing.T) {
		t.Parallel()

		if got := dialStatus(
			t,
			withTicket(t.Context(), t, eventsURL, "viewer-tok"),
		); got != http.StatusSwitchingProtocols {
			t.Errorf("status %d, want 101", got)
		}
	})

	t.Run("admin_ticket_upgrades_terminal", func(t *testing.T) {
		t.Parallel()

		// The container does not exist, which the handler reports as an error frame after the
		// upgrade: the upgrade itself is what the ticket authorizes.
		if got := dialStatus(
			t,
			withTicket(t.Context(), t, terminalURL, "admin-tok"),
		); got != http.StatusSwitchingProtocols {
			t.Errorf("status %d, want 101", got)
		}
	})

	t.Run("viewer_ticket_rejected_on_terminal", func(t *testing.T) {
		t.Parallel()

		if got := dialStatus(
			t,
			withTicket(t.Context(), t, terminalURL, "viewer-tok"),
		); got != http.StatusForbidden {
			t.Errorf("status %d, want 403", got)
		}
	})

	t.Run("ticket_is_single_use", func(t *testing.T) {
		t.Parallel()

		ticketed := withTicket(t.Context(), t, eventsURL, "viewer-tok")
		if got := dialStatus(t, ticketed); got != http.StatusSwitchingProtocols {
			t.Fatalf("first use: status %d, want 101", got)
		}

		if got := dialStatus(t, ticketed); got != http.StatusUnauthorized {
			t.Errorf("reuse: status %d, want 401", got)
		}
	})

	t.Run("wrong_route_or_target_rejected", func(t *testing.T) {
		t.Parallel()

		eventsTicket := issueTicketFor(t.Context(), t, eventsURL, "admin-tok")
		if got := dialStatus(
			t,
			terminalURL+"&ticket="+eventsTicket,
		); got != http.StatusUnauthorized {
			t.Errorf("events ticket on the terminal: status %d, want 401", got)
		}

		startTicket := issueTicketFor(t.Context(), t, terminalURL, "admin-tok")

		otherContainer := wsBase + "/api/stream/terminal?containerId=c2&ticket=" + startTicket
		if got := dialStatus(t, otherContainer); got != http.StatusUnauthorized {
			t.Errorf("ticket for c1 on c2: status %d, want 401", got)
		}
	})

	t.Run("no_or_bogus_ticket_rejected", func(t *testing.T) {
		t.Parallel()

		for _, wsURL := range []string{eventsURL, eventsURL + "?ticket=bogus", terminalURL} {
			if got := dialStatus(t, wsURL); got != http.StatusUnauthorized {
				t.Errorf("%s: status %d, want 401", wsURL, got)
			}
		}
	})

	t.Run("normal_credentials_do_not_open_the_stream", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		header := http.Header{}
		header.Set("Authorization", "Bearer admin-tok")

		conn, resp, err := websocket.Dial(
			ctx,
			eventsURL,
			&websocket.DialOptions{HTTPHeader: header},
		)
		if err == nil {
			conn.CloseNow()
			t.Fatal("a bearer header opened the event stream without a ticket")
		}

		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status %d, want 401", resp.StatusCode)
		}

		if got := dialStatus(t, eventsURL+"?token=admin-tok"); got != http.StatusUnauthorized {
			t.Errorf("?token= on the event stream: status %d, want 401", got)
		}
	})

	t.Run("non_upgrade_request_does_not_consume", func(t *testing.T) {
		t.Parallel()

		ticketed := withTicket(t.Context(), t, eventsURL, "viewer-tok")
		plain := "http" + strings.TrimPrefix(ticketed, "ws")

		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			plain,
			http.NoBody,
		)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("execute request: %v", err)
		}

		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusUpgradeRequired {
			t.Errorf("plain GET: status %d, want 426", resp.StatusCode)
		}

		if got := dialStatus(t, ticketed); got != http.StatusSwitchingProtocols {
			t.Errorf("upgrade after the plain GET: status %d, want 101", got)
		}
	})

	t.Run("rest_never_accepts_a_ticket", func(t *testing.T) {
		t.Parallel()

		ticket := issueTicketFor(t.Context(), t, eventsURL, "admin-tok")

		req, err := http.NewRequestWithContext(
			context.Background(), http.MethodGet, sq.URL+"/api/agents?ticket="+ticket, http.NoBody,
		)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("execute request: %v", err)
		}

		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("REST with ?ticket=: status %d, want 401", resp.StatusCode)
		}
	})
}

// TestStreamTickets_RestartInvalidatesTickets pins that tickets live in memory only: a controller
// started afresh — same configuration, same credentials — does not honor a ticket the previous
// process issued.
func TestStreamTickets_RestartInvalidatesTickets(t *testing.T) {
	t.Parallel()

	authCfg := ticketTokens(t)
	before := newAuthTestServer(t, authCfg)
	after := newAuthTestServer(t, authCfg)

	ticket := issueTicketFor(
		t.Context(),
		t,
		"ws"+strings.TrimPrefix(before.URL, "http")+"/api/stream/events",
		"viewer-tok",
	)

	restarted := "ws" + strings.TrimPrefix(
		after.URL,
		"http",
	) + "/api/stream/events?ticket=" + ticket
	if got := dialStatus(t, restarted); got != http.StatusUnauthorized {
		t.Errorf("ticket from the previous process: status %d, want 401", got)
	}
}

// TestStreamTickets_CSRFPerAuthMode pins that the ticket POST is guarded like any other unsafe
// request in every auth mode: an ambient credential needs the CSRF header, the others do not.
func TestStreamTickets_CSRFPerAuthMode(t *testing.T) {
	t.Parallel()

	for _, mode := range csrfModes(t) {
		testSrv := newAuthTestServer(t, mode.cfg)

		for _, withHeader := range []bool{false, true} {
			name := mode.name
			if withHeader {
				name += "/with_header"
			}

			t.Run(name, func(t *testing.T) {
				t.Parallel()

				resp := postTicket(
					t.Context(),
					t,
					testSrv.URL,
					`{"route":"events"}`,
					func(req *http.Request) {
						mode.authenticate(req)

						if withHeader {
							req.Header.Set(server.CSRFHeader, server.CSRFHeaderValue)
						}
					},
				)

				want := http.StatusCreated
				if mode.ambient && !withHeader {
					want = http.StatusForbidden
				}

				if resp.StatusCode != want {
					t.Errorf("status %d, want %d", resp.StatusCode, want)
				}
			})
		}
	}
}
