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

package hub_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// declarationsSnapshot is one agent's whole project set, as an agent would send it: no agent
// identity and no session, because it is not the agent's place to assert either.
func declarationsSnapshot(generation int64, complete bool) wire.ComposeProjectsSnapshot {
	return wire.ComposeProjectsSnapshot{
		Version:     wire.ComposeProjectsSnapshotVersion,
		Generation:  generation,
		CollectedAt: time.Now().UTC(),
		Complete:    complete,
		Projects: []wire.ComposeProjectDeclarations{{
			Project:     "media",
			Services:    []string{"web"},
			NetworkKeys: []string{"backend"},
			VolumeKeys:  []string{"data"},
		}},
	}
}

func TestComposeDeclarations_StoredAgainstTheConnectionsOwnIdentity(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, declarationsSnapshot(1, true))

	projects := awaitDeclarations(ctx, t, queries, 1)

	// The agent named neither itself nor its session; both come from the authenticated connection.
	// An agent that could name either could overwrite another agent's declarations.
	if projects[0].AgentID != agentID {
		t.Errorf("agent = %q, want the connection's own %q", projects[0].AgentID, agentID)
	}

	if !slices.Equal(projects[0].NetworkKeys, []string{"backend"}) {
		t.Errorf("network keys = %v, want what the agent declared", projects[0].NetworkKeys)
	}

	coverage := readDeclarationCoverage(ctx, t, queries, agentID)
	if coverage.SessionID == "" || !coverage.Complete {
		t.Errorf("coverage = %+v, want a complete set stamped with the session", coverage)
	}
}

func TestComposeDeclarations_RefusesASchemaThisBuildCannotRead(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	future := declarationsSnapshot(1, true)
	future.Version = wire.ComposeProjectsSnapshotVersion + 1

	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, future)

	// Then one this build does understand, so the test waits on an observable outcome rather than
	// on the absence of one.
	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, declarationsSnapshot(2, true))

	coverage := readDeclarationCoverage(ctx, t, queries, agentID)

	// Refused rather than reinterpreted: guessing at a newer agent's meaning would silently change
	// which resources read as in use.
	if coverage.Generation != 2 {
		t.Errorf("generation = %d, want the refused envelope to have left no trace",
			coverage.Generation)
	}
}

func TestComposeDeclarations_ASupersededSnapshotDoesNotResurrectAProject(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, declarationsSnapshot(5, true))
	awaitDeclarations(ctx, t, queries, 1)

	// Out of order within one session: the agent has already replaced this set.
	stale := declarationsSnapshot(4, true)
	stale.Projects[0].Project = "gone"

	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, stale)
	sendEnvelope(ctx, t, conn, wire.TypeHeartbeat, wire.HeartbeatPayload{DockerAvailable: true})

	projects := awaitDeclarations(ctx, t, queries, 1)
	if projects[0].Project != "media" {
		t.Errorf("projects = %+v, want the newer set untouched", projects)
	}
}

func TestComposeDeclarations_AnIncompleteSnapshotKeepsWhatItCouldNotEnumerate(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, declarationsSnapshot(1, true))
	awaitDeclarations(ctx, t, queries, 1)

	partial := declarationsSnapshot(2, false)
	partial.Projects = nil
	partial.IncompleteReason = "the Compose CLI could not be resolved"

	sendEnvelope(ctx, t, conn, wire.TypeComposeProjectsSnapshot, partial)

	coverage := readDeclarationCoverage(ctx, t, queries, agentID)
	for coverage.Generation != 2 {
		select {
		case <-ctx.Done():
			t.Fatal("the incomplete snapshot was never recorded")
		case <-time.After(20 * time.Millisecond):
		}

		coverage = readDeclarationCoverage(ctx, t, queries, agentID)
	}

	// Deletes nothing: an acquisition that failed halfway must never be read as "those projects
	// are gone", which would call their resources safe to remove on the strength of a failure.
	projects, err := queries.ListComposeProjectDeclarations(ctx)
	if err != nil {
		t.Fatalf("list declarations: %v", err)
	}

	if len(projects) != 1 {
		t.Errorf("declarations = %+v, want the previous set kept", projects)
	}

	if coverage.Complete || coverage.IncompleteReason == "" {
		t.Errorf("coverage = %+v, want it marked incomplete with a reason", coverage)
	}
}

// awaitDeclarations waits for the hub to have applied a snapshot carrying want projects.
//
//nolint:unparam // kept general on purpose: a snapshot carries as many projects as it carries
func awaitDeclarations(
	ctx context.Context,
	t *testing.T,
	queries *db.Queries,
	want int,
) []db.ComposeProjectDeclaration {
	t.Helper()

	for {
		projects, err := queries.ListComposeProjectDeclarations(ctx)
		if err != nil {
			t.Fatalf("list declarations: %v", err)
		}

		if len(projects) == want {
			return projects
		}

		select {
		case <-ctx.Done():
			t.Fatalf("declarations never reached %d projects (have %d)", want, len(projects))
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func readDeclarationCoverage(
	ctx context.Context,
	t *testing.T,
	queries *db.Queries,
	agentID string,
) db.ComposeDeclarationCoverage {
	t.Helper()

	for {
		rows, err := queries.ListComposeDeclarationCoverage(ctx)
		if err != nil {
			t.Fatalf("list coverage: %v", err)
		}

		for idx := range rows {
			if rows[idx].AgentID == agentID {
				return rows[idx]
			}
		}

		select {
		case <-ctx.Done():
			t.Fatal("no declaration coverage was ever recorded")
		case <-time.After(20 * time.Millisecond):
		}
	}
}
