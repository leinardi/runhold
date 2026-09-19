//go:build integration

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

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// withTicket turns a WebSocket URL into one the controller will upgrade: it issues a single-use
// ticket through POST /api/stream/tickets and appends it. The route and the terminal target are
// read from the URL itself. A "token" query parameter, if present, names the API token the ticket
// is requested as and is removed — the upgrade itself never carries a long-lived credential.
func withTicket(ctx context.Context, t *testing.T, wsURL string) string {
	t.Helper()

	parsed, err := url.Parse(wsURL)
	require.NoError(t, err, "parse %s", wsURL)

	query := parsed.Query()
	bearer := query.Get("token")
	query.Del("token")

	body := map[string]string{"route": "events"}

	if strings.HasSuffix(parsed.Path, "/stream/terminal") {
		body["route"] = "terminal"

		if sessionID := query.Get("sessionId"); sessionID != "" {
			body["sessionId"] = sessionID
		} else {
			body["containerId"] = query.Get("containerId")
		}
	}

	raw, err := json.Marshal(body)
	require.NoError(t, err)

	ticketURL := "http" + strings.TrimPrefix(
		parsed.Scheme,
		"ws",
	) + "://" + parsed.Host + "/api/stream/tickets"

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		ticketURL,
		bytes.NewReader(raw),
	)
	require.NoError(t, err)

	req.Header.Set("Content-Type", "application/json")

	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err, "issue ticket for %s", wsURL)

	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusCreated, resp.StatusCode, "issue ticket for %s", wsURL)

	var ticket struct {
		Ticket string `json:"ticket"`
	}

	require.NoError(t, json.NewDecoder(resp.Body).Decode(&ticket))

	query.Set("ticket", ticket.Ticket)
	parsed.RawQuery = query.Encode()

	return parsed.String()
}
