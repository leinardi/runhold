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
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestController_Healthz verifies that controller health endpoints respond correctly.
func TestController_Healthz(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	assert.Equal(t, http.StatusOK, fix.get(t, "/healthz", nil))
	assert.Equal(t, http.StatusOK, fix.get(t, "/readyz", nil))
}

// TestAgent_Enrollment covers the enrollment lifecycle.
func TestAgent_Enrollment(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, &controllerOpts{debugEndpoints: true})

	t.Run("valid_enroll_succeeds", func(subT *testing.T) {
		agentID, token := fix.enroll(subT, testBootstrapToken, "node-enroll-1")

		assert.NotEmpty(subT, agentID)
		assert.NotEmpty(subT, token)
	})

	t.Run("wrong_token_rejected", func(subT *testing.T) {
		body := map[string]string{
			"bootstrapToken": "wrong",
			"hostname":       "bad-node",
			"os":             "linux",
			"arch":           "amd64",
			"engineVersion":  "27.0.0",
			"swarmRole":      "worker",
		}

		fix.mustPost(subT, "/api/agents/enroll", body, http.StatusUnauthorized, nil)
	})

	t.Run("duplicate_hostname_reenrolls", func(subT *testing.T) {
		firstAgentID, firstToken := fix.enroll(subT, testBootstrapToken, "dup-node")

		body := map[string]string{
			"bootstrapToken": testBootstrapToken,
			"hostname":       "dup-node",
			"os":             "linux",
			"arch":           "amd64",
			"engineVersion":  "27.0.0",
			"swarmRole":      "manager",
		}

		var resp struct {
			AgentID string `json:"agentId"`
			Token   string `json:"token"`
		}

		fix.mustPost(subT, "/api/agents/enroll", body, http.StatusCreated, &resp)
		assert.Equal(subT, firstAgentID, resp.AgentID)
		assert.NotEmpty(subT, resp.Token)
		assert.NotEqual(subT, firstToken, resp.Token)
	})
}
