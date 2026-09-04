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
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	agentTransport "github.com/leinardi/runhold/internal/transport/agent"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	degradedWait = 10 * time.Second
	degradedTick = 200 * time.Millisecond
)

// TestE2E_V0_3_DockerUnavailableAtStartup verifies that when the agent starts
// with an unreachable Docker daemon:
//
//   - The agent still enrolls and connects to the controller.
//   - The controller marks the agent as "degraded" within degradedWait.
//   - No inventory rows are created or pruned (containers list stays empty).
//
// Recovery (daemon becoming reachable) is exercised in
// TestE2E_V0_3_DockerUnavailableAtRuntime which requires stopping dockerd inside
// DinD and is covered by manual verification (docs/verification.md) until the
// testenv exposes a DaemonStop/DaemonStart API.
func TestE2E_V0_3_DockerUnavailableAtStartup(t *testing.T) {
	if cluster == nil {
		// This test does NOT need a real cluster — it uses a fake Docker host.
		// Skip only if the cluster variable indicates we're in a restricted env.
	}

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	// In-process controller.
	sqlDB, err := db.Open(ctx, ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	dbMigrateErr := db.Migrate(ctx, sqlDB)
	require.NoError(t, dbMigrateErr)

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	srv := server.New(
		config.ServerConfig{},
		config.AuthConfig{BootstrapToken: testBootstrapToken},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)
	fix := &ctrlFixture{baseURL: testSrv.URL, queries: queries, client: testSrv.Client()}

	// Enroll using a hostname that has no real Docker daemon behind it.
	hostname := "docker-unavailable-host"
	agentID, rawToken := enrollDockerUnavailable(t, fix, hostname)

	// Point the docker client at a non-existent socket so Info() always fails.
	unavailHost := "tcp://127.0.0.1:1" // port 1 is reserved; connection always refused
	if dockerSock := os.Getenv("DOCKER_HOST"); dockerSock != "" {
		unavailHost = "tcp://127.0.0.1:1"
	}

	dockerCli, cliErr := dockerclient.NewWithHost(unavailHost)
	require.NoError(t, cliErr, "create fake docker client")
	t.Cleanup(func() { _ = dockerCli.Close() })

	hello := &wire.HelloPayload{
		Hostname:        hostname,
		DockerAvailable: false,
		DockerError:     "connection refused",
	}

	probe := dockerhealth.New(dockerCli)
	go probe.Run(ctx)

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh)
	logMgr := logstream.New(dockerCli)
	termMgr := termsession.New(dockerCli)

	agentClient := agentTransport.New(
		testSrv.URL,
		agentID,
		rawToken,
		hello,
		probe,
		coll,
		exec,
		logMgr,
		termMgr,
		nil,
	)
	go agentClient.Run(ctx)

	// Wait for the controller to reflect "degraded".
	degraded := poll(t, degradedWait, func() bool {
		var result []struct {
			AgentID string `json:"agentId"`
			Status  string `json:"status"`
		}
		fix.get(t, "/api/agents", &result)
		for _, item := range result {
			if item.AgentID == agentID && item.Status == "degraded" {
				return true
			}
		}

		return false
	})
	assert.True(t, degraded, "agent must reach 'degraded' status within %s", degradedWait)

	// No inventory snapshot should have been sent — containers list must be empty.
	var containers struct {
		Items []any `json:"items"`
		Total int   `json:"total"`
	}
	fix.get(t, "/api/containers", &containers)
	assert.Zero(t, containers.Total, "no containers should be pruned-in from a degraded agent")
}

// enrollDockerUnavailable enrolls an agent whose Docker info is unknown at startup.
func enrollDockerUnavailable(
	t *testing.T,
	fix *ctrlFixture,
	hostname string,
) (agentID, rawToken string) {
	t.Helper()

	body := map[string]string{
		"bootstrapToken": testBootstrapToken,
		"hostname":       hostname,
		"os":             "linux",
		"arch":           "amd64",
		"engineVersion":  "",
		"swarmRole":      "none",
	}

	var resp struct {
		AgentID string `json:"agentId"`
		Token   string `json:"token"`
	}

	fix.mustPost(t, "/api/agents/enroll", body, http.StatusCreated, &resp)

	return resp.AgentID, resp.Token
}
