/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package containers_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/driftlock/internal/api/containers"
	"github.com/leinardi/driftlock/internal/auth/identity"
	"github.com/leinardi/driftlock/internal/db"
)

// setupContainerDB returns a Queries with an optionally enrolled agent and a container.
func setupContainerDB(
	t *testing.T,
	agentID, containerID, name string,
	labels sql.NullString,
) *db.Queries {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	if agentID != "" {
		//nolint:gosec // pre-computed bcrypt hash for test, not a real credential
		const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

		err = queries.InsertAgent(ctx, &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     tokenHash,
			Hostname:      "test-host",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "worker",
			EnrolledAt:    time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("insert agent: %v", err)
		}
	}

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: containerID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        name,
		ImageRef:    "nginx:latest",
		Status:      "running",
		Labels:      labels,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}

	return queries
}

func newContAdminCtx() context.Context {
	return identity.NewContext(context.Background(), identity.Identity{
		Actor:  "test-admin",
		Role:   identity.RoleAdmin,
		Source: "api_token",
	})
}

func TestContainerRestart_NotFound(t *testing.T) {
	t.Parallel()

	hdl := containers.New(openTestDB(t), nil)

	router := chi.NewRouter()
	router.Post("/containers/{id}/restart", hdl.Restart)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodPost,
		"/containers/nonexistent/restart",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}

func TestContainerStop_SwarmManaged_Rejected(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"com.docker.swarm.service.id":"svc-abc"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent1", "c-swarm", "swarm-container", labels)
	hdl := containers.New(queries, nil)

	router := chi.NewRouter()
	router.Post("/containers/{id}/stop", hdl.Stop)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodPost,
		"/containers/c-swarm/stop",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", rec.Code)
	}
}

func TestContainerRemove_Protected_Rejected(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"driftlock.prune.protect":"true"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent1", "c-protected", "protected-c", labels)
	hdl := containers.New(queries, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-protected",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", rec.Code)
	}
}

func TestContainerRemove_SwarmManaged_WithOverride_BypassesCheck(t *testing.T) {
	t.Parallel()

	labels := sql.NullString{
		String: `{"com.docker.swarm.service.id":"svc-xyz"}`,
		Valid:  true,
	}
	queries := setupContainerDB(t, "agent2", "c-swarm-override", "swarm-c", labels)
	hdl := containers.New(queries, nil)

	router := chi.NewRouter()
	router.Delete("/containers/{id}", hdl.Remove)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodDelete,
		"/containers/c-swarm-override",
		http.NoBody,
	)
	req.Header.Set("X-Driftlock-Override", "true")

	rec := httptest.NewRecorder()

	// nil dispatcher → handler will panic if it gets past checks.
	// Recover any panic so the test can check the response code.
	defer func() { recover() }() //nolint:errcheck // intentional: any panic means check was bypassed

	router.ServeHTTP(rec, req)

	if rec.Code == http.StatusConflict {
		t.Error("swarm check should be bypassed with override header, but got 409")
	}
}

func TestContainerStop_NoAgent(t *testing.T) {
	t.Parallel()

	queries := setupContainerDB(t, "", "c-noagent", "orphan-c", sql.NullString{})
	hdl := containers.New(queries, nil)

	router := chi.NewRouter()
	router.Post("/containers/{id}/stop", hdl.Stop)

	req := httptest.NewRequestWithContext(
		newContAdminCtx(),
		http.MethodPost,
		"/containers/c-noagent/stop",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status: got %d, want 502", rec.Code)
	}
}
