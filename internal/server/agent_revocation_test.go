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
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// TestAgentConnect_RevokedAgentIsRejected pins that agent authentication refuses a revoked row: the
// token the agent was issued at enrollment, valid a moment before, no longer opens a session.
func TestAgentConnect_RevokedAgentIsRejected(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "revocation-bootstrap"

	testSrv, queries := newLiveServerWithQueries(t, bootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, bootstrapToken)

	changed, err := queries.RevokeAgent(context.Background(), agentID, time.Now())
	require.NoError(t, err)
	require.True(t, changed)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, resp, err := websocket.Dial(ctx, "ws"+testSrv.URL[len("http"):]+"/api/agents/connect",
		&websocket.DialOptions{HTTPHeader: http.Header{
			"Authorization": {"Bearer " + agentID + ":" + rawToken},
		}})
	if err == nil {
		conn.CloseNow()
		t.Fatal("a revoked agent opened a session")
	}

	require.NotNil(t, resp)

	_ = resp.Body.Close()

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}
