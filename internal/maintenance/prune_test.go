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
	"errors"
	"sync/atomic"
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

// TestRunner_PlanNodePrune_ReturnsDryRunTarget covers the node-scoped preview endpoint's engine
// method: it must use the configured prune job's policy and always run dry (never delete).
func TestRunner_PlanNodePrune_ReturnsDryRunTarget(t *testing.T) {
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

	target, err := runner.PlanNodePrune(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("PlanNodePrune: %v", err)
	}

	if target.Result != "would_prune" {
		t.Errorf("Result = %q, want would_prune", target.Result)
	}

	if got := disp.lastParams["node-1"]["dry_run"]; got != "true" {
		t.Errorf("dry_run param = %q, want %q", got, "true")
	}

	if got := disp.lastParams["node-1"]["protect_override"]; got != "false" {
		t.Errorf("protect_override param = %q, want %q (preview never overrides)", got, "false")
	}
}

// TestRunner_PlanNodePrune_QuarantinedNodeStillPlans: a quarantine blocks mutations, and a preview
// is not one. Refusing to preview a quarantined node would withhold exactly the information an
// operator needs to decide whether to acknowledge the block.
func TestRunner_PlanNodePrune_QuarantinedNodeStillPlans(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	seedNodeQuarantine(t, queries, "node-1")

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

	target, err := runner.PlanNodePrune(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("PlanNodePrune: %v", err)
	}

	if target.Result != "would_prune" {
		t.Fatalf("Result = %q (%s), want would_prune", target.Result, target.Detail)
	}
}

// seedNodeQuarantine blocks a node the way production does: an intent, then a settle that records
// an indeterminate outcome and attaches the block in the same transaction.
func seedNodeQuarantine(t *testing.T, queries *db.Queries, nodeID string) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC()
	operationID := "op-" + nodeID

	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: operationID,
		Trigger:     string(audit.TriggerSchedule),
		Actor:       "scheduler",
		TargetType:  string(audit.TargetNode),
		TargetID:    nodeID,
		Action:      "node.prune",
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("acquire intent: %v", err)
	}

	claimed, err := queries.SettleAction(ctx, &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID: operationID,
			Trigger:     string(audit.TriggerSchedule),
			Actor:       "scheduler",
			TargetType:  string(audit.TargetNode),
			TargetID:    nodeID,
			Action:      "node.prune",
			Result:      string(audit.ResultIndeterminate),
			StartedAt:   now,
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  string(audit.TargetNode),
			TargetID:    nodeID,
			OperationID: operationID,
			Reason:      "indeterminate_outcome",
			CreatedAt:   now,
		},
	})
	if err != nil || !claimed {
		t.Fatalf("seed quarantine: claimed=%v err=%v", claimed, err)
	}
}

// TestRunner_PlanNodePrune_OfflineAgentReportsFailed mirrors the scheduled-job behavior
// (edge-cases.md §15.12): an unreachable agent must be reported failed, not silently skipped.
func TestRunner_PlanNodePrune_OfflineAgentReportsFailed(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "offline")

	pruner := maintenance.NewPruner(&fakeDispatcher{})
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Policy: config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	target, err := runner.PlanNodePrune(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("PlanNodePrune: %v", err)
	}

	if target.Result != "failed" {
		t.Errorf("Result = %q, want failed", target.Result)
	}
}

// TestRunner_PlanNodePrune_UnknownNodeReturnsError covers the 404 path the HTTP handler maps.
func TestRunner_PlanNodePrune_UnknownNodeReturnsError(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)

	pruner := maintenance.NewPruner(&fakeDispatcher{})
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Policy: config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	_, err := runner.PlanNodePrune(context.Background(), "does-not-exist")
	if err == nil {
		t.Fatal("expected an error for an unknown node")
	}
}

// --- node-scoped run ----------------------------------------------------------------------------

func newNodePruneRunner(
	t *testing.T,
	queries *db.Queries,
	disp *fakeDispatcher,
) *maintenance.Runner {
	t.Helper()

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	return maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
		maintenance.NewPruner(disp),
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)
}

// waitForOpsRun polls until the run reaches a terminal status — the node prune dispatches in the
// background, so the row it finishes is what the test has to wait on.
func waitForOpsRun(t *testing.T, queries *db.Queries, runID string) db.OpsHistory {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)

	for {
		row, err := queries.GetOpsRunByRunID(context.Background(), runID)
		if err == nil && row.Status != "running" {
			return row
		}

		if time.Now().After(deadline) {
			t.Fatalf("run %s never reached a terminal status", runID)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// A node prune is the prune job's own policy applied to one node, recorded in the same history as a
// scheduled run — one story for prune, whatever triggered a given run.
func TestRunner_RunNodePrune_RecordsAPruneJobRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	runner := newNodePruneRunner(t, queries, disp)

	report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if err != nil {
		t.Fatalf("RunNodePrune: %v", err)
	}

	if report.Status != "running" {
		t.Errorf(
			"Status = %q, want running — the run is answered before it finishes",
			report.Status,
		)
	}

	row := waitForOpsRun(t, queries, report.RunID)

	if row.JobName != maintenance.JobNamePrune || row.JobType != "prune" {
		t.Errorf("run recorded as %s/%s, want the prune job", row.JobName, row.JobType)
	}

	if row.Trigger != string(audit.TriggerManual) || row.Actor != "admin" {
		t.Errorf("run recorded as %s/%s, want manual/admin", row.Trigger, row.Actor)
	}

	if row.DryRun {
		t.Error("a node prune deletes; it must never record itself as a dry run")
	}

	if row.Status != "completed" {
		t.Errorf("Status = %q, want completed", row.Status)
	}

	if got := disp.lastParams["node-1"]["dry_run"]; got != "false" {
		t.Errorf("dry_run param = %q, want false", got)
	}
}

// A node whose agent is not reporting is refused outright: nothing is dispatched, and no run is
// recorded for a prune that never began.
func TestRunner_RunNodePrune_OfflineAgentIsRefused(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "offline")

	disp := &fakeDispatcher{}
	runner := newNodePruneRunner(t, queries, disp)

	_, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if !errors.Is(err, maintenance.ErrAgentOffline) {
		t.Fatalf("err = %v, want ErrAgentOffline", err)
	}

	if atomic.LoadInt32(&disp.calls) != 0 {
		t.Error("nothing may be dispatched to a node whose agent is gone")
	}
}

// The prune job-type lock is shared with the scheduled job, so a node prune asked for while one is
// running is recorded as skipped rather than queued — exactly as a second job run would be.
func TestRunner_RunNodePrune_LockedByAnotherPruneRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	locks := maintenance.NewLockManager()

	release, _, acquired := locks.TryAcquire(maintenance.JobTypePrune, maintenance.HolderInfo{
		RunID: "other-run", JobName: maintenance.JobNamePrune, Trigger: "schedule",
	})
	if !acquired {
		t.Fatal("fixture could not take the prune lock")
	}

	defer release()

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	disp := &fakeDispatcher{}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
		maintenance.NewPruner(disp),
		noopAuditor{},
		nil,
		locks,
		jobs,
	)

	report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if !errors.Is(err, maintenance.ErrJobLocked) {
		t.Fatalf("err = %v, want ErrJobLocked", err)
	}

	if report.Status != "skipped" {
		t.Errorf("Status = %q, want skipped", report.Status)
	}

	if atomic.LoadInt32(&disp.calls) != 0 {
		t.Error("a blocked prune must dispatch nothing")
	}
}

// Only a manual trigger may drop runhold.prune.protect — the same rule the scheduled job carries.
func TestRunner_RunNodePrune_OverrideOnlyOnManualTrigger(t *testing.T) {
	t.Parallel()

	cases := []struct {
		trigger audit.Trigger
		want    string
	}{
		{audit.TriggerManual, "true"},
		{audit.TriggerSchedule, "false"},
	}

	for _, tc := range cases {
		queries := newTestQueries(t)
		insertTestNode(t, queries, "node-1", "agent-1", "online")

		disp := &fakeDispatcher{}
		runner := newNodePruneRunner(t, queries, disp)

		report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
			Trigger: tc.trigger, Actor: "admin", Persist: true, Override: true,
		})
		if err != nil {
			t.Fatalf("%s: RunNodePrune: %v", tc.trigger, err)
		}

		waitForOpsRun(t, queries, report.RunID)

		if got := disp.lastParams["node-1"]["protect_override"]; got != tc.want {
			t.Errorf("%s: protect_override = %q, want %q", tc.trigger, got, tc.want)
		}
	}
}

// prune.dry_run is the operator's "this job only ever previews" switch. A per-node trigger that
// deleted under it would make the switch mean nothing on the surface where a prune is easiest to
// fire, so the run honors it and records itself as the dry run it was.
func TestRunner_RunNodePrune_HonoursConfiguredDryRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		DryRun:   true,
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
		maintenance.NewPruner(disp),
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

	report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if err != nil {
		t.Fatalf("RunNodePrune: %v", err)
	}

	if !report.DryRun {
		t.Error("a run under a dry-run job must say so in the report it hands back")
	}

	row := waitForOpsRun(t, queries, report.RunID)
	if !row.DryRun {
		t.Error("the recorded run must say it was a dry run")
	}

	if got := disp.lastParams["node-1"]["dry_run"]; got != "true" {
		t.Errorf("dry_run param = %q, want true — nothing may be deleted under a dry-run job", got)
	}
}
