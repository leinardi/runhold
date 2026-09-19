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
	"strings"
	"testing"
	"time"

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
func postTicket(t *testing.T, serverURL, body string, modify func(*http.Request)) ticketResponse {
	t.Helper()

	req, err := http.NewRequestWithContext(
		context.Background(),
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
			resp := postTicket(t, testSrv.URL, body, nil)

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

			resp := postTicket(t, testSrv.URL, body, nil)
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
		resp := postTicket(t, testSrv.URL, `{"route":"events"}`, nil)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status %d before the bound, want 201", resp.StatusCode)
		}
	}

	resp := postTicket(t, testSrv.URL, `{"route":"events"}`, nil)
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

	resp := postTicket(t, testSrv.URL, `{"route":"events"}`, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no credential: status %d, want 401", resp.StatusCode)
	}

	resp = postTicket(t, testSrv.URL, `{"route":"events"}`, func(req *http.Request) {
		req.Header.Set("X-Forwarded-User", "alice")
	})
	if resp.StatusCode != http.StatusForbidden || resp.code() != "csrf_header_required" {
		t.Errorf("no CSRF header: status %d, want 403 csrf_header_required", resp.StatusCode)
	}

	resp = postTicket(t, testSrv.URL, `{"route":"events"}`, func(req *http.Request) {
		req.Header.Set("X-Forwarded-User", "alice")
		req.Header.Set(server.CSRFHeader, server.CSRFHeaderValue)
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("viewer with CSRF header: status %d, want 201", resp.StatusCode)
	}
}
