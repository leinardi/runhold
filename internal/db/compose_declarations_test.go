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

package db_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
)

const (
	declAgent   = "agent-1"
	declSession = "session-a"
)

// TestApplyComposeDeclarations_CompleteSnapshotRetractsAVanishedProject: only a whole set can
// express disappearance. A project removed from an agent's configuration produces no message of its
// own, so unless a complete snapshot deletes what it did not name, the project keeps being counted
// as a consumer forever -- and the network it declared can never be removed.
func TestApplyComposeDeclarations_CompleteSnapshotRetractsAVanishedProject(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	// The declarations tables reference agents, so a removed agent's rows go with it rather than
	// lingering to claim resources for something that no longer exists.
	insertAgentForBindingTest(t, ctx, queries, declAgent)

	applyDeclarations(t, queries, 1, true, []db.ComposeProjectDeclaration{
		{AgentID: declAgent, Project: "media", NetworkKeys: []string{"backend"}},
		{AgentID: declAgent, Project: "blog"},
	})

	applyDeclarations(t, queries, 2, true, []db.ComposeProjectDeclaration{
		{AgentID: declAgent, Project: "media", NetworkKeys: []string{"backend", "frontend"}},
	})

	rows, err := queries.ListComposeProjectDeclarations(ctx)
	if err != nil {
		t.Fatalf("list declarations: %v", err)
	}

	if len(rows) != 1 || rows[0].Project != "media" {
		t.Fatalf("declarations = %+v, want only the project the agent still declares", rows)
	}

	if !slices.Equal(rows[0].NetworkKeys, []string{"backend", "frontend"}) {
		t.Errorf("network keys = %v, want the replacement set", rows[0].NetworkKeys)
	}
}

// TestApplyComposeDeclarations_IncompleteSnapshotDeletesNothing: an acquisition that failed halfway
// must never be read as "those projects are gone". That reading ends with a network reported safe to
// remove on the strength of a failure, which is the one outcome this whole model exists to prevent.
func TestApplyComposeDeclarations_IncompleteSnapshotDeletesNothing(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	// The declarations tables reference agents, so a removed agent's rows go with it rather than
	// lingering to claim resources for something that no longer exists.
	insertAgentForBindingTest(t, ctx, queries, declAgent)

	applyDeclarations(t, queries, 1, true, []db.ComposeProjectDeclaration{
		{AgentID: declAgent, Project: "media", VolumeKeys: []string{"data"}},
		{AgentID: declAgent, Project: "blog", VolumeKeys: []string{"posts"}},
	})

	applyDeclarations(t, queries, 2, false, []db.ComposeProjectDeclaration{
		{AgentID: declAgent, Project: "media", VolumeKeys: []string{"data"}},
	})

	rows, err := queries.ListComposeProjectDeclarations(ctx)
	if err != nil {
		t.Fatalf("list declarations: %v", err)
	}

	if len(rows) != 2 {
		t.Fatalf("declarations = %+v, want both kept", rows)
	}

	coverage, err := queries.ListComposeDeclarationCoverage(ctx)
	if err != nil {
		t.Fatalf("list coverage: %v", err)
	}

	// Coverage is what carries the "we could not ask" state onward: the rows are stale-but-kept,
	// and the reader must be told not to trust their completeness.
	if len(coverage) != 1 || coverage[0].Complete {
		t.Fatalf("coverage = %+v, want one row marked incomplete", coverage)
	}

	if coverage[0].IncompleteReason == "" {
		t.Error("an incomplete snapshot was stored with no reason")
	}
}

// TestApplyComposeDeclarations_FencesOnGenerationWithinASession: a snapshot that arrives out of
// order would otherwise resurrect a project set the agent has already replaced.
func TestApplyComposeDeclarations_FencesOnGenerationWithinASession(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	// The declarations tables reference agents, so a removed agent's rows go with it rather than
	// lingering to claim resources for something that no longer exists.
	insertAgentForBindingTest(t, ctx, queries, declAgent)

	applyDeclarations(t, queries, 5, true, []db.ComposeProjectDeclaration{
		{AgentID: declAgent, Project: "media"},
	})

	applied, err := queries.ApplyComposeDeclarations(ctx, &db.ComposeDeclarationSnapshot{
		AgentID:     declAgent,
		SessionID:   declSession,
		Generation:  4,
		Complete:    true,
		CollectedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Projects: []db.ComposeProjectDeclaration{
			{AgentID: declAgent, Project: "stale"},
		},
	}, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	if applied {
		t.Error("a superseded generation was applied")
	}

	rows, err := queries.ListComposeProjectDeclarations(ctx)
	if err != nil {
		t.Fatalf("list declarations: %v", err)
	}

	if len(rows) != 1 || rows[0].Project != "media" {
		t.Errorf("declarations = %+v, want the newer set untouched", rows)
	}
}

// TestApplyComposeDeclarations_ANewSessionRestartsTheComparison: the generation counter restarts on
// every connection, so comparing across connections would drop a fresh session's first snapshot for
// looking older than the previous session's last -- and the agent would then never be able to
// correct anything until it happened to exceed a number from a session that no longer exists.
func TestApplyComposeDeclarations_ANewSessionRestartsTheComparison(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	// The declarations tables reference agents, so a removed agent's rows go with it rather than
	// lingering to claim resources for something that no longer exists.
	insertAgentForBindingTest(t, ctx, queries, declAgent)

	applyDeclarations(t, queries, 9, true, []db.ComposeProjectDeclaration{
		{AgentID: declAgent, Project: "media"},
	})

	applied, err := queries.ApplyComposeDeclarations(ctx, &db.ComposeDeclarationSnapshot{
		AgentID:     declAgent,
		SessionID:   "session-b",
		Generation:  1,
		Complete:    true,
		CollectedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Projects: []db.ComposeProjectDeclaration{
			{AgentID: declAgent, Project: "blog"},
		},
	}, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	if !applied {
		t.Fatal("a new session's first snapshot was rejected as superseded")
	}

	rows, err := queries.ListComposeProjectDeclarations(ctx)
	if err != nil {
		t.Fatalf("list declarations: %v", err)
	}

	if len(rows) != 1 || rows[0].Project != "blog" {
		t.Errorf("declarations = %+v, want the new session's set", rows)
	}
}

func applyDeclarations(
	t *testing.T,
	queries *db.Queries,
	generation int64,
	complete bool,
	projects []db.ComposeProjectDeclaration,
) {
	t.Helper()

	reason := ""
	if !complete {
		reason = "one project could not be enumerated"
	}

	applied, err := queries.ApplyComposeDeclarations(
		context.Background(),
		&db.ComposeDeclarationSnapshot{
			AgentID:          declAgent,
			SessionID:        declSession,
			Generation:       generation,
			Complete:         complete,
			IncompleteReason: reason,
			// Deliberately identical across generations: retraction is keyed on
			// (session, generation), never on the agent's own clock, so two snapshots sharing a
			// timestamp must still replace each other rather than both looking current.
			CollectedAt: time.Unix(1700000000, 0).UTC().Format(time.RFC3339Nano),
			Projects:    projects,
		},
		time.Now().UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		t.Fatalf("apply generation %d: %v", generation, err)
	}

	if !applied {
		t.Fatalf("generation %d was not applied", generation)
	}
}
