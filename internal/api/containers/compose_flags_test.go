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

package containers_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/db"
)

// TestContainerFlags_StoppedComposeProjectIsNotOrphaned covers the v0.5 defect this item fixes.
//
// The shipped rule marked a Compose project active only while some member was `running`, so a
// project an operator had deliberately stopped reported every one of its containers as
// `orphaned-compose-container` — the badge that tells someone these are leftovers safe to delete.
// Nothing about a stopped container distinguishes "the project was stopped on purpose" from "this
// outlived its project"; that needs the declared Compose model, which arrives in Phase 6.
func TestContainerFlags_StoppedComposeProjectIsNotOrphaned(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	seedComposeContainer(t, queries, &composeSeed{
		agentID:   "agent-1",
		id:        "ctr-stopped",
		name:      "media-web",
		project:   "media",
		service:   "web",
		status:    "exited",
		createdAt: time.Now().UTC(),
	})

	flags := containerFlagsFor(t, queries, "ctr-stopped")

	if contains(flags, "orphaned-compose-container") {
		t.Errorf(
			"a deliberately stopped Compose project must not be reported as orphaned: %v",
			flags,
		)
	}
}

// TestContainerFlags_SameProjectNameOnTwoAgentsStaysSeparate: a project name is not an identity.
// Two agents each running "media" are running two unrelated projects, and one node's containers
// must never decide anything about the other's.
func TestContainerFlags_SameProjectNameOnTwoAgentsStaysSeparate(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-a", name: "media-web-a", project: "media",
		service: "web", status: "running", createdAt: time.Now().UTC(),
	})
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-2", id: "ctr-b", name: "media-web-b", project: "media",
		service: "web", status: "exited", createdAt: time.Now().UTC(),
	})

	for _, id := range []string{"ctr-a", "ctr-b"} {
		flags := containerFlagsFor(t, queries, id)

		if contains(flags, "orphaned-compose-container") {
			t.Errorf(
				"%s: a same-named project on another node must not affect this one: %v",
				id,
				flags,
			)
		}
	}
}

type composeSeed struct {
	agentID   string
	id        string
	name      string
	project   string
	service   string
	status    string
	createdAt time.Time
}

// containerFlagsFor reads one container's condition badges back through the list endpoint, which
// is where the flags are computed.
func containerFlagsFor(t *testing.T, queries *db.Queries, containerID string) []string {
	t.Helper()

	hdl := containers.New(queries, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/containers", http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("list containers: status %d (%s)", rec.Code, rec.Body.String())
	}

	var body struct {
		Items []struct {
			ContainerID string   `json:"containerId"`
			Flags       []string `json:"flags"`
		} `json:"items"`
	}

	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("decode container list: %s", rec.Body.String())
	}

	for _, item := range body.Items {
		if item.ContainerID == containerID {
			return item.Flags
		}
	}

	t.Fatalf("container %q not in the list response", containerID)

	return nil
}

func seedComposeContainer(t *testing.T, queries *db.Queries, seed *composeSeed) {
	t.Helper()

	ctx := context.Background()

	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       seed.agentID,
		TokenHash:     tokenHash,
		Hostname:      seed.agentID + "-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    seed.createdAt,
	})
	// A duplicate agent is expected when a test seeds two containers on one node.
	if err != nil && !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID:    seed.id,
		AgentID:        sql.NullString{String: seed.agentID, Valid: true},
		Name:           seed.name,
		ImageRef:       "nginx:1",
		Status:         seed.status,
		ComposeProject: sql.NullString{String: seed.project, Valid: seed.project != ""},
		ComposeService: sql.NullString{String: seed.service, Valid: seed.service != ""},
		CollectedAt:    seed.createdAt.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}
}

func contains(values []string, want string) bool {
	return slices.Contains(values, want)
}
