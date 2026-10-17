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

package maintenance_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// insertTestNode enrolls an agent (with the given status) and a node row pointing at it. An empty
// agentID inserts a node with no associated agent. An optional labels map sets the node's
// runhold labels (e.g. runhold.scope) for prune node-scope tests.
func insertTestNode(
	t *testing.T,
	queries *db.Queries,
	nodeID, agentID, agentStatus string,
	labels ...map[string]string,
) {
	t.Helper()

	if agentID != "" {
		const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

		err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     tokenHash,
			Hostname:      nodeID + ".local",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "worker",
			EnrolledAt:    time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("insert agent %q: %v", agentID, err)
		}

		err = queries.UpdateAgentStatus(context.Background(), db.UpdateAgentStatusParams{
			AgentID: agentID, Status: agentStatus,
		})
		if err != nil {
			t.Fatalf("update agent status %q: %v", agentID, err)
		}

		// nodes.agent_id is no longer settable by the caller: it is derived from
		// agent_node_bindings inside the upsert statement (see queries/nodes.sql). Bind before
		// upserting so the node row below picks the mapping up.
		_, err = queries.ApplyAgentNodeBinding(
			context.Background(),
			&db.ApplyAgentNodeBindingParams{
				AgentID:    agentID,
				State:      db.AgentNodeBindingStateSwarmNode,
				NodeID:     nodeID,
				SessionID:  "sess-" + agentID,
				ObservedAt: time.Now().UTC().Format(time.RFC3339),
			},
		)
		if err != nil {
			t.Fatalf("bind agent %q to node %q: %v", agentID, nodeID, err)
		}
	}

	labelsCol := sql.NullString{}

	if len(labels) > 0 {
		raw, marshalErr := json.Marshal(labels[0])
		if marshalErr != nil {
			t.Fatalf("marshal labels for node %q: %v", nodeID, marshalErr)
		}

		labelsCol = sql.NullString{String: string(raw), Valid: true}
	}

	err := queries.UpsertNode(context.Background(), &db.UpsertNodeParams{
		NodeID:        nodeID,
		Hostname:      nodeID + ".local",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		Labels:        labelsCol,
	})
	if err != nil {
		t.Fatalf("upsert node %q: %v", nodeID, err)
	}
}

func newTestPruneJobs(t *testing.T, prune *config.PruneJobConfig) []maintenance.JobDefinition {
	t.Helper()

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		Prune:    *prune,
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	return jobs
}

func TestRunner_Run_Prune_DispatchesToAllOnlineNodes(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	insertTestNode(t, queries, "node-2", "agent-2", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != "completed" {
		t.Errorf("status = %q, want completed", report.Status)
	}

	if report.Summary.Updated != 2 {
		t.Errorf("Summary.Updated = %d, want 2", report.Summary.Updated)
	}

	if disp.calls != 2 {
		t.Errorf("dispatcher calls = %d, want 2", disp.calls)
	}

	for _, target := range report.Targets {
		if target.Result != "pruned" {
			t.Errorf("target %q Result = %q, want pruned", target.Service, target.Result)
		}
	}
}

// TestRunner_Run_Prune_OfflineAgentReportsFailed locks in edge-cases.md §15.12: a node whose
// agent cannot be reached must be reported as failed, not silently skipped — pruning never
// "succeeded" there, so the run must reflect that rather than pretending it was intentionally
// excluded.
func TestRunner_Run_Prune_OfflineAgentReportsFailed(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	insertTestNode(t, queries, "node-2", "agent-2", "offline")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Summary.Updated != 1 || report.Summary.Failed != 1 {
		t.Errorf("Summary = %+v, want 1 updated, 1 failed", report.Summary)
	}

	if report.Status != "partial" {
		t.Errorf("status = %q, want partial (one node unreachable)", report.Status)
	}

	if disp.calls != 1 {
		t.Errorf(
			"dispatcher calls = %d, want 1 (offline agent must not be dispatched to)",
			disp.calls,
		)
	}
}

// TestRunner_Run_Prune_AllNodesOfflineReportsFailedRun locks in that a prune run where every
// target's agent is unreachable must be reported as a failed run, never completed — the offline
// case is a failure, not a skip, so it must be able to drive the whole-run status to failed.
func TestRunner_Run_Prune_AllNodesOfflineReportsFailedRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "offline")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != "failed" {
		t.Errorf("status = %q, want failed", report.Status)
	}

	if disp.calls != 0 {
		t.Errorf("dispatcher calls = %d, want 0", disp.calls)
	}
}

func TestRunner_Run_Prune_ExplicitNodeListFiltersTargets(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-included", "agent-1", "online")
	insertTestNode(t, queries, "node-excluded", "agent-2", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"node-included"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "node-included" {
		t.Errorf("targets = %+v, want only node-included", report.Targets)
	}
}

func TestRunner_Run_Prune_NodeLabelIncludeFiltersTargets(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(
		t,
		queries,
		"node-edge",
		"agent-1",
		"online",
		map[string]string{"runhold.scope": "edge"},
	)
	insertTestNode(
		t,
		queries,
		"node-core",
		"agent-2",
		"online",
		map[string]string{"runhold.scope": "core"},
	)

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets: config.PruneTargetsConfig{
			Nodes:         []string{"all"},
			IncludeLabels: map[string]string{"runhold.scope": "edge"},
		},
		Policy: config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "node-edge" {
		t.Errorf("targets = %+v, want only node-edge", report.Targets)
	}
}

func TestRunner_Run_Prune_NodeLabelExcludeFiltersTargets(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(
		t,
		queries,
		"node-edge",
		"agent-1",
		"online",
		map[string]string{"runhold.scope": "edge"},
	)
	insertTestNode(
		t,
		queries,
		"node-core",
		"agent-2",
		"online",
		map[string]string{"runhold.scope": "core"},
	)

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets: config.PruneTargetsConfig{
			Nodes:         []string{"all"},
			ExcludeLabels: map[string]string{"runhold.scope": "edge"},
		},
		Policy: config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "node-core" {
		t.Errorf("targets = %+v, want only node-core", report.Targets)
	}
}

func TestRunner_Run_Prune_DryRunNeverDispatchesDeletion(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "admin", DryRun: true},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(report.Targets) != 1 || report.Targets[0].Result != "would_prune" {
		t.Errorf("targets = %+v, want single would_prune result", report.Targets)
	}
}

func TestRunner_Run_Prune_ConflictsWithActiveDigestRefresh(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	locks := maintenance.NewLockManager()

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, locks, jobs,
	)

	release, _, ok := locks.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "already-running", Trigger: "schedule", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected initial digest_refresh lock acquire to succeed")
	}

	defer release()

	_, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "admin", Persist: true},
	)
	if err == nil {
		t.Fatal("expected prune run to be blocked by an active digest_refresh lock")
	}

	if disp.calls != 0 {
		t.Errorf("dispatcher calls = %d, want 0 for a locked-out run", disp.calls)
	}
}

// TestPruner_Prune_FormatsPerCategoryDetail locks in that a successful dispatch's Detail string
// summarizes the agent's per-category PruneResult (maintenance.md §10.6).
// pruneEnvelopeFixture mirrors the node.prune wire action's OutputRef payload shape (executor's
// prunePlanEnvelope / maintenance's pruneDispatchEnvelope, both unexported).
type pruneEnvelopeFixture struct {
	Plan   *dockerclient.PruneResult `json:"plan,omitempty"`
	Result *dockerclient.PruneResult `json:"result"`
}

func TestPruner_Prune_FormatsPerCategoryDetail(t *testing.T) {
	t.Parallel()

	planResult := dockerclient.PruneResult{
		Containers: &dockerclient.PruneCategoryResult{Count: 15, SpaceReclaimed: 5_000_000_000},
	}
	actualResult := dockerclient.PruneResult{
		Containers: &dockerclient.PruneCategoryResult{Count: 12, SpaceReclaimed: 4_700_000_000},
	}

	raw, err := json.Marshal(pruneEnvelopeFixture{Plan: &planResult, Result: &actualResult})
	if err != nil {
		t.Fatalf("marshal prune result: %v", err)
	}

	disp := &scriptedDispatcher{result: wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: raw},
	}}
	pruner := maintenance.NewPruner(disp)

	node := &db.Node{
		NodeID:   "node-1",
		Hostname: "node-1.local",
		AgentID:  sql.NullString{String: "agent-1", Valid: true},
	}

	target := pruner.Prune(
		context.Background(),
		node,
		config.PrunePolicyConfig{Containers: true},
		false,
		false,
	)

	if target.Result != "pruned" {
		t.Errorf("Result = %q, want pruned", target.Result)
	}

	if target.Detail == "" {
		t.Error("expected a non-empty per-category detail")
	}

	if target.Prune == nil || target.Prune.Containers == nil ||
		target.Prune.Containers.Count != 12 {
		t.Errorf("Prune (actual outcome) = %+v, want Containers.Count=12", target.Prune)
	}

	if target.PrunePlan == nil || target.PrunePlan.Containers == nil ||
		target.PrunePlan.Containers.Count != 15 {
		t.Errorf(
			"PrunePlan (pre-execution preview) = %+v, want Containers.Count=15",
			target.PrunePlan,
		)
	}
}

// TestPruner_Prune_DryRun_HasNoSeparatePlan covers the dry-run dispatch shape: the agent never
// computes a separate plan when the dispatch itself is already a preview (Result already is it).
func TestPruner_Prune_DryRun_HasNoSeparatePlan(t *testing.T) {
	t.Parallel()

	actualResult := dockerclient.PruneResult{
		Containers: &dockerclient.PruneCategoryResult{Count: 12, SpaceReclaimed: 4_700_000_000},
	}

	raw, err := json.Marshal(pruneEnvelopeFixture{Result: &actualResult})
	if err != nil {
		t.Fatalf("marshal prune result: %v", err)
	}

	disp := &scriptedDispatcher{result: wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: raw},
	}}
	pruner := maintenance.NewPruner(disp)

	node := &db.Node{
		NodeID:   "node-1",
		Hostname: "node-1.local",
		AgentID:  sql.NullString{String: "agent-1", Valid: true},
	}

	target := pruner.Prune(
		context.Background(),
		node,
		config.PrunePolicyConfig{Containers: true},
		true,
		false,
	)

	if target.Result != "would_prune" {
		t.Errorf("Result = %q, want would_prune", target.Result)
	}

	if target.PrunePlan != nil {
		t.Errorf("PrunePlan = %+v, want nil for a dry-run dispatch", target.PrunePlan)
	}

	if target.Prune == nil || target.Prune.Containers == nil ||
		target.Prune.Containers.Count != 12 {
		t.Errorf("Prune (the preview itself) = %+v, want Containers.Count=12", target.Prune)
	}
}

// scriptedDispatcher returns a fixed result/error, for tests that need to control the exact
// ActionResultPayload the agent "returned" rather than just its status.
// TestPruner_Prune_DryRunDispatchesReadOnly: a prune preview asks the agent what would be removed
// and removes nothing (agent/executor skips the real call for a dry run), so it must not take the
// node's dispatch lease or be refused while the node is quarantined. Previewing is how an operator
// decides whether to acknowledge that quarantine in the first place.
func TestPruner_Prune_DryRunDispatchesReadOnly(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name         string
		dryRun       bool
		wantReadOnly bool
	}{
		{name: "preview", dryRun: true, wantReadOnly: true},
		{name: "real prune", dryRun: false, wantReadOnly: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			disp := &scriptedDispatcher{result: wire.ActionResultPayload{
				Status: wire.ActionStatusSuccess,
			}}
			pruner := maintenance.NewPruner(disp)

			node := &db.Node{
				NodeID:   "node-1",
				Hostname: "node-1.local",
				AgentID:  sql.NullString{String: "agent-1", Valid: true},
			}

			pruner.Prune(
				context.Background(),
				node,
				config.PrunePolicyConfig{Containers: true},
				testCase.dryRun,
				false,
			)

			if disp.lastOptions == nil {
				t.Fatal("nothing was dispatched")
			}

			if disp.lastOptions.ReadOnly != testCase.wantReadOnly {
				t.Errorf("ReadOnly = %v, want %v", disp.lastOptions.ReadOnly, testCase.wantReadOnly)
			}
		})
	}
}

// dispatchedPruneOutcome dispatches one prune against the given payload and runs the OutcomeFn the
// Pruner supplied, so the builder is exercised exactly as the dispatcher would run it.
func dispatchedPruneOutcome(
	t *testing.T,
	payload wire.ActionResultPayload,
	dryRun bool,
) (*audit.Outcome, error) {
	t.Helper()

	disp := &scriptedDispatcher{result: payload}
	pruner := maintenance.NewPruner(disp)

	pruner.Prune(
		context.Background(),
		&db.Node{
			NodeID:   "node-1",
			Hostname: "node-1.local",
			AgentID:  sql.NullString{String: "agent-1", Valid: true},
		},
		config.PrunePolicyConfig{Containers: true},
		dryRun,
		false,
	)

	if disp.lastOptions == nil || disp.lastOptions.OutcomeFn == nil {
		t.Fatal("the prune dispatch must supply an OutcomeFn")
	}

	outcome, err := disp.lastOptions.OutcomeFn(&payload)
	if err != nil {
		return nil, fmt.Errorf("prune outcome: %w", err)
	}

	return outcome, nil
}

// inlinePrunePayload wraps a prune envelope the way the agent reports one.
func inlinePrunePayload(t *testing.T, envelope pruneEnvelopeFixture) wire.ActionResultPayload {
	t.Helper()

	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("marshal prune envelope: %v", err)
	}

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: raw},
	}
}

// TestPruner_PruneOutcome covers what the Activity row says a prune did. The counts and bytes come
// from the agent's own answer, so the builder and the per-category detail string read one decoding
// of one payload — a phrase and a breakdown that disagreed would be worse than either alone.
func TestPruner_PruneOutcome(t *testing.T) {
	t.Parallel()

	t.Run("a real run totals every enabled category", func(t *testing.T) {
		t.Parallel()

		payload := inlinePrunePayload(t, pruneEnvelopeFixture{
			Plan: &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{
					Count:          15,
					SpaceReclaimed: 5_000_000_000,
				},
			},
			Result: &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{
					Count:            12,
					SpaceReclaimed:   1_840_000_000,
					ProtectedSkipped: 2,
				},
				Images: &dockerclient.PruneCategoryResult{Count: 3, SpaceReclaimed: 160_000_000},
			},
		})

		outcome, err := dispatchedPruneOutcome(t, payload, false)
		if err != nil {
			t.Fatalf("outcome: %v", err)
		}

		if outcome.Kind != audit.KindPrune {
			t.Fatalf("kind = %q, want prune", outcome.Kind)
		}

		arm := outcome.Prune
		if arm.DryRun {
			t.Error("a real run must not be recorded as a dry run")
		}

		if arm.Removed != 15 || arm.ReclaimedBytes != 2_000_000_000 {
			t.Errorf("removed=%d reclaimed=%d, want 15 and 2000000000",
				arm.Removed, arm.ReclaimedBytes)
		}

		if arm.Containers != 12 || arm.Images != 3 || arm.ProtectedSkipped != 2 {
			t.Errorf("per-category counts = %+v, want 12 containers, 3 images, 2 protected", arm)
		}

		// The plan is the pre-execution preview; the phrase describes what actually happened.
		if arm.Containers == 15 {
			t.Error("the outcome must total the result, not the plan")
		}
	})

	t.Run("a dry run says so", func(t *testing.T) {
		t.Parallel()

		payload := inlinePrunePayload(t, pruneEnvelopeFixture{
			Result: &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{Count: 4, SpaceReclaimed: 400},
			},
		})

		outcome, err := dispatchedPruneOutcome(t, payload, true)
		if err != nil {
			t.Fatalf("outcome: %v", err)
		}

		if !outcome.Prune.DryRun || outcome.Prune.Removed != 4 {
			t.Errorf("dry-run outcome = %+v, want dryRun with 4 removed", outcome.Prune)
		}
	})

	// A category the policy left disabled is nil in the answer and contributes nothing to the
	// totals. The stored outcome does not distinguish it from a category that ran and removed
	// nothing — both are absent from the JSON — because the phrase names what was reclaimed, not
	// which categories were enabled; the policy itself is already on the run report.
	t.Run("every category disabled", func(t *testing.T) {
		t.Parallel()

		payload := inlinePrunePayload(t, pruneEnvelopeFixture{
			Result: &dockerclient.PruneResult{},
		})

		outcome, err := dispatchedPruneOutcome(t, payload, false)
		if err != nil {
			t.Fatalf("outcome: %v", err)
		}

		arm := outcome.Prune
		if arm.Removed != 0 || arm.ReclaimedBytes != 0 || arm.Containers != 0 {
			t.Errorf("outcome = %+v, want all zero", arm)
		}
	})

	// Nothing to prune is a result, not the absence of one: the row still gets a phrase.
	t.Run("nothing to prune", func(t *testing.T) {
		t.Parallel()

		payload := inlinePrunePayload(t, pruneEnvelopeFixture{
			Result: &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{Count: 0, SpaceReclaimed: 0},
			},
		})

		outcome, err := dispatchedPruneOutcome(t, payload, false)
		if err != nil {
			t.Fatalf("outcome: %v", err)
		}

		if outcome == nil || outcome.Prune.Removed != 0 {
			t.Errorf("outcome = %+v, want a prune arm reporting nothing removed", outcome)
		}
	})

	// A payload that cannot be read is an outcome Runhold does not have — the dispatcher settles
	// it indeterminate rather than recording the success the status claimed.
	t.Run("a payload that cannot be read", func(t *testing.T) {
		t.Parallel()

		payload := wire.ActionResultPayload{
			Status:    wire.ActionStatusSuccess,
			OutputRef: &wire.OutputRef{Inline: []byte(`{"result":`)},
		}

		outcome, err := dispatchedPruneOutcome(t, payload, false)
		if err == nil {
			t.Fatalf("malformed payload accepted: %+v", outcome)
		}

		if outcome != nil {
			t.Errorf("outcome = %+v, want none", outcome)
		}
	})

	// A failed prune is described by its error, not by counts. The builder yields nothing so the
	// dispatcher falls back to the code the agent reported; a payload that somehow came with the
	// failure must not turn into "reclaimed N".
	t.Run("a failed prune", func(t *testing.T) {
		t.Parallel()

		payload := inlinePrunePayload(t, pruneEnvelopeFixture{
			Result: &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{Count: 7, SpaceReclaimed: 700},
			},
		})
		payload.Status = wire.ActionStatusFailure
		payload.Error = &wire.ErrorPayload{
			Code:    wire.ErrorCodeDockerUnavailable,
			Message: "prune node: cannot connect to the daemon",
		}

		outcome, err := dispatchedPruneOutcome(t, payload, false)
		if err != nil {
			t.Fatalf("outcome: %v", err)
		}

		if outcome != nil {
			t.Errorf(
				"outcome = %+v, want none so the agent's error code describes the row",
				outcome,
			)
		}
	})

	// No payload at all is not the same as one that could not be read: no phrase, no error.
	t.Run("no payload reported", func(t *testing.T) {
		t.Parallel()

		outcome, err := dispatchedPruneOutcome(
			t,
			wire.ActionResultPayload{Status: wire.ActionStatusSuccess},
			false,
		)
		if err != nil {
			t.Fatalf("outcome: %v", err)
		}

		if outcome != nil {
			t.Errorf("outcome = %+v, want none", outcome)
		}
	})
}

type scriptedDispatcher struct {
	result wire.ActionResultPayload
	err    error
	// lastOptions records what was dispatched, for tests asserting on the dispatch itself rather
	// than on the outcome.
	lastOptions *dispatcher.Options
}

func (sdp *scriptedDispatcher) Run(
	_ context.Context,
	opts *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	sdp.lastOptions = opts

	return sdp.result, sdp.err
}

// TestRunner_Run_Prune_ManualOverrideSetsProtectOverrideParam locks in labels.md: a manual prune
// trigger with Override:true must drop protect-label enforcement, surfaced to the agent via the
// node.prune wire action's protect_override param.
func TestRunner_Run_Prune_ManualOverrideSetsProtectOverrideParam(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	_, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{
			Trigger: audit.TriggerManual, Actor: "roberto", Persist: true, Override: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := disp.lastParams["node-1"]["protect_override"]; got != "true" {
		t.Errorf("protect_override param = %q, want %q", got, "true")
	}
}

// TestRunner_Run_Prune_ScheduledTriggerIgnoresOverride defends labels.md's "scheduled prune never
// overrides runhold.prune.protect" rule even if RunOptions.Override were ever set on a scheduled
// run (it never is today, since only the manual HTTP trigger sets it).
func TestRunner_Run_Prune_ScheduledTriggerIgnoresOverride(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	_, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true, Override: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := disp.lastParams["node-1"]["protect_override"]; got != "false" {
		t.Errorf(
			"protect_override param = %q, want %q (scheduled trigger must never override)",
			got,
			"false",
		)
	}
}

// TestNewPrunePolicySummary_UntilReadsAsConfigured: the age filter is shown to an operator, who
// configured "168h", not "168h0m0s". Only trailing zero units are dropped, so the result still
// parses back to the same duration.
func TestNewPrunePolicySummary_UntilReadsAsConfigured(t *testing.T) {
	t.Parallel()

	cases := map[time.Duration]string{
		168 * time.Hour:                            "168h",
		90 * time.Minute:                           "1h30m",
		10 * time.Minute:                           "10m",
		45 * time.Second:                           "45s",
		time.Hour + 5*time.Second:                  "1h0m5s",
		2*time.Hour + 10*time.Minute + time.Second: "2h10m1s",
		0: "",
	}

	for until, want := range cases {
		got := maintenance.NewPrunePolicySummary(config.PrunePolicyConfig{Until: until}).Until
		if got != want {
			t.Errorf("until %v: got %q, want %q", until, got, want)
		}

		if want == "" {
			continue
		}

		parsed, err := time.ParseDuration(got)
		if err != nil || parsed != until {
			t.Errorf("until %v: %q parses back as %v (%v)", until, got, parsed, err)
		}
	}
}
