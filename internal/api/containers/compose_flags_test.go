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
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
)

// TestContainerFlags_StoppedComposeProjectIsNotOrphaned covers the v0.5 defect this item fixes.
//
// The shipped rule marked a Compose project active only while some member was `running`, so a
// project an operator had deliberately stopped reported every one of its containers as
// `orphaned-compose-container` — the badge that tells someone these are leftovers safe to delete.
// Nothing about a stopped container distinguishes "the project was stopped on purpose" from "this
// outlived its project".
//
// With no declaration authority wired at all — the case here — that is still the whole story, and
// the answer stays no. TestOrphanFlag_StoppedProjectStillDeclaredIsNotOrphaned covers the same
// stopped project once the declared model can actually speak to it.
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

	flags := containerFlagsFor(t, queries, nil, "ctr-stopped")

	if slices.Contains(flags, orphanFlag) {
		t.Errorf(
			"a deliberately stopped Compose project must not be reported as orphaned: %v",
			flags,
		)
	}
}

// TestContainerFlags_SameProjectNameOnTwoAgentsStaysSeparate: a project name is not an identity.
// Two agents each running "media" are running two unrelated projects, and one node's containers
// must never decide anything about the other's. TestOrphanFlag_AuthorityIsPerNode is the same
// question asked of the declared model, where one node's declarations exist and the other's do not.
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
		flags := containerFlagsFor(t, queries, nil, id)

		if slices.Contains(flags, orphanFlag) {
			t.Errorf(
				"%s: a same-named project on another node must not affect this one: %v",
				id,
				flags,
			)
		}
	}
}

// TestContainersList_ComposeFiltersNarrowByIdentity: a Compose service is (agent, project,
// service), and its detail page asks for exactly that tuple. Filtering on any part of it alone
// would return another node's project or another project's service — and filtering client-side
// would silently drop whatever pagination did not send.
func TestContainersList_ComposeFiltersNarrowByIdentity(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	now := time.Now().UTC()
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-wanted-1", name: "media-web-1", project: "media",
		service: "web", status: "running", createdAt: now,
	})
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-wanted-2", name: "media-web-2", project: "media",
		service: "web", status: "running", createdAt: now,
	})
	// Same project, different service.
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-other-service", name: "media-db", project: "media",
		service: "db", status: "running", createdAt: now,
	})
	// Same project and service name on another node: a different project entirely.
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-2", id: "ctr-other-agent", name: "media-web-b", project: "media",
		service: "web", status: "running", createdAt: now,
	})
	// No Compose labels at all: matches neither filter.
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-standalone", name: "solo", status: "running", createdAt: now,
	})

	body := listContainers(
		t,
		queries,
		"?agent_id=agent-1&compose_project=media&compose_service=web",
	)

	got := containerIDs(body)
	if strings.Join(got, ",") != "ctr-wanted-1,ctr-wanted-2" {
		t.Errorf("ids = %v, want only agent-1's media/web containers", got)
	}

	// total describes the matching set, not the inventory: a total that counted everything would
	// make "showing 2 of 5" a statement about the wrong set.
	if body.Total != 2 {
		t.Errorf("total = %d, want 2", body.Total)
	}
}

// TestContainersList_ComposeFilterCountsBeforePagination: the filter has to run before the page is
// cut, or a page of unrelated containers comes back filtered to nothing while total claims matches.
func TestContainersList_ComposeFilterCountsBeforePagination(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	now := time.Now().UTC()
	for _, id := range []string{"ctr-a", "ctr-b", "ctr-c"} {
		seedComposeContainer(t, queries, &composeSeed{
			agentID: "agent-1", id: id, name: id, project: "media", service: "web",
			status: "running", createdAt: now,
		})
	}

	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-z", name: "other", project: "shop", service: "web",
		status: "running", createdAt: now,
	})

	body := listContainers(t, queries, "?compose_project=media&limit=1")

	if len(body.Items) != 1 {
		t.Fatalf("items = %d, want the one-item page", len(body.Items))
	}

	if body.Total != 3 {
		t.Errorf("total = %d, want 3 — the matching set, not the page or the inventory", body.Total)
	}
}

// TestContainersList_AcceptsBothParamSpellings: the OpenAPI document declared camelCase while the
// handler read snake_case, so a client generated from the spec sent filters that were ignored and
// got the whole inventory back — a wrong answer shaped exactly like a right one.
func TestContainersList_AcceptsBothParamSpellings(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	now := time.Now().UTC()
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-1", id: "ctr-a", name: "a", status: "running", createdAt: now,
	})
	seedComposeContainer(t, queries, &composeSeed{
		agentID: "agent-2", id: "ctr-b", name: "b", status: "running", createdAt: now,
	})

	for _, query := range []string{"?agent_id=agent-1", "?agentId=agent-1"} {
		got := containerIDs(listContainers(t, queries, query))

		if strings.Join(got, ",") != "ctr-a" {
			t.Errorf("%s: ids = %v, want only agent-1's container", query, got)
		}
	}
}

type containerListJSON struct {
	Items []struct {
		ContainerID string `json:"containerId"`
	} `json:"items"`
	Total int `json:"total"`
}

func listContainers(t *testing.T, queries *db.Queries, query string) containerListJSON {
	t.Helper()

	hdl := containers.New(queries, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/containers"+query, http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("list containers: status %d (%s)", rec.Code, rec.Body.String())
	}

	var body containerListJSON

	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("decode container list: %s", rec.Body.String())
	}

	return body
}

func containerIDs(body containerListJSON) []string {
	ids := make([]string, 0, len(body.Items))
	for _, item := range body.Items {
		ids = append(ids, item.ContainerID)
	}

	return ids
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
// is where the flags are computed. A nil projector is the no-declaration-authority case: nothing
// can prove a container is an orphan, so nothing may claim it is.
func containerFlagsFor(
	t *testing.T,
	queries *db.Queries,
	projector *consumers.Projector,
	containerID string,
) []string {
	t.Helper()

	hdl := containers.New(queries, nil, nil, projector)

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
