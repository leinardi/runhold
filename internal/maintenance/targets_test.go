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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/maintenance"
)

// upsertServiceForAgent inserts a service pointing at an already-enrolled agent (e.g. one created
// by insertTestNode) without re-inserting the agent, which would violate its primary key.
func upsertServiceForAgent(
	t *testing.T,
	queries *db.Queries,
	serviceID, agentID string,
) {
	t.Helper()

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID:   serviceID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        serviceID,
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		ImageDigest: sql.NullString{String: "sha256:old", Valid: true},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service %q: %v", serviceID, err)
	}
}

// TestResolveJobTargets_Scan_EveryWorkload: a scan's scope reads "All workloads", so its count is
// every service, Compose service and standalone container, and its nodes are where they run. A
// service runs where Swarm placed its tasks — a worker whose agent reports nothing included, a job's
// node included although its task is meant to complete, and a node that only holds a shut-down
// task not — and a host with no Swarm node stands in as its agent, the way a digest refresh reports
// one.
func TestResolveJobTargets_Scan_EveryWorkload(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	insertTestNode(t, queries, "node-2", "", "")
	insertTestNode(t, queries, "node-3", "", "")
	upsertServiceForAgent(t, queries, "svc-1", "agent-1")
	upsertServiceTask(t, queries, "task-1", "svc-1", "node-2", "running")
	upsertServiceTask(t, queries, "task-old", "svc-1", "node-3", "shutdown")
	insertTestNode(t, queries, "node-4", "", "")
	upsertServiceForAgent(t, queries, "job-1", "agent-1")
	upsertServiceTask(t, queries, "task-job", "job-1", "node-4", "complete")
	insertStandaloneAgent(t, queries, "agent-standalone")
	upsertComposeContainer(t, queries, "agent-standalone")
	upsertStandaloneContainer(t, queries, "solo-1", "agent-standalone")

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries, refresher, nil, noopAuditor{}, nil, maintenance.NewLockManager(), newTestJobs(t),
	)

	targets, err := runner.ResolveJobTargets(context.Background())
	if err != nil {
		t.Fatalf("ResolveJobTargets: %v", err)
	}

	scanTargets, ok := targets[maintenance.JobNameImageScan]
	if !ok {
		t.Fatal("expected an entry for the scan job")
	}

	if scanTargets.WorkloadCount == nil || *scanTargets.WorkloadCount != 4 {
		t.Errorf("scan WorkloadCount = %v, want 4: two services, a Compose service and a container",
			scanTargets.WorkloadCount)
	}

	got := map[string]string{}
	for _, node := range scanTargets.Nodes {
		got[node.NodeID+node.AgentID] = node.AgentState
	}

	want := map[string]string{"node-2": "none", "node-4": "none", "agent-standalone": "online"}
	if len(got) != len(want) || len(scanTargets.Nodes) != len(want) {
		t.Fatalf("scan targetNodes = %+v, want node-2, node-4 and agent-standalone, once each",
			scanTargets.Nodes)
	}

	for key, state := range want {
		if got[key] != state {
			t.Errorf("target %q agent state = %q, want %q (nodes %+v)",
				key, got[key], state, scanTargets.Nodes)
		}
	}
}

// upsertServiceTask places one task of a service on a node.
func upsertServiceTask(
	t *testing.T,
	queries *db.Queries,
	taskID, serviceID, nodeID, desiredState string,
) {
	t.Helper()

	err := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       taskID,
		ServiceID:    sql.NullString{String: serviceID, Valid: true},
		NodeID:       sql.NullString{String: nodeID, Valid: true},
		ImageRef:     "nginx:latest",
		CurrentState: desiredState,
		DesiredState: desiredState,
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert task %q: %v", taskID, err)
	}
}

func TestResolveJobTargets_Prune_LabelFiltered(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(
		t,
		queries,
		"edge-1",
		"agent-edge",
		"online",
		map[string]string{"runhold.scope": "edge"},
	)
	insertTestNode(
		t,
		queries,
		"core-1",
		"agent-core",
		"offline",
		map[string]string{"runhold.scope": "core"},
	)

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "30 4 * * 0",
			Targets: config.PruneTargetsConfig{
				Nodes:         []string{"all"},
				IncludeLabels: map[string]string{"runhold.scope": "edge"},
			},
			Policy: config.PrunePolicyConfig{Containers: true},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries, refresher, nil, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	targets, err := runner.ResolveJobTargets(context.Background())
	if err != nil {
		t.Fatalf("ResolveJobTargets: %v", err)
	}

	pruneTargets := targets[maintenance.JobNamePrune].Nodes
	if len(pruneTargets) != 1 {
		t.Fatalf("prune targetNodes = %+v, want exactly the edge-labeled node", pruneTargets)
	}

	if pruneTargets[0].NodeID != "edge-1" {
		t.Errorf("NodeID = %q, want edge-1", pruneTargets[0].NodeID)
	}

	if pruneTargets[0].AgentState != "online" {
		t.Errorf("AgentState = %q, want online", pruneTargets[0].AgentState)
	}
}

func TestResolveJobTargets_Prune_NoAgentEnrolled_IsAgentStateNone(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "orphan-1", "", "")

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "30 4 * * 0",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy:   config.PrunePolicyConfig{Containers: true},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries, refresher, nil, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	targets, err := runner.ResolveJobTargets(context.Background())
	if err != nil {
		t.Fatalf("ResolveJobTargets: %v", err)
	}

	pruneTargets := targets[maintenance.JobNamePrune].Nodes
	if len(pruneTargets) != 1 {
		t.Fatalf("prune targetNodes = %+v, want exactly one node", pruneTargets)
	}

	if pruneTargets[0].AgentState != maintenance.AgentStateNone {
		t.Errorf("AgentState = %q, want %q", pruneTargets[0].AgentState, maintenance.AgentStateNone)
	}
}

func TestResolveJobTargets_DigestRefresh_NodesHostingFilteredServices(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-included", "agent-included", "online")
	insertTestNode(t, queries, "node-excluded", "agent-excluded", "online")
	upsertServiceForAgent(t, queries, "svc-included", "agent-included")
	upsertServiceForAgent(t, queries, "svc-excluded", "agent-excluded")

	// Give each service the label the digest-refresh job filters on — upsertServiceForAgent
	// doesn't set labels, so set them directly via a second targeted upsert.
	setServiceLabels(t, queries, "svc-included", map[string]string{"runhold.scope": "core"})
	setServiceLabels(t, queries, "svc-excluded", map[string]string{"runhold.scope": "other"})

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{
					Enabled:       true,
					IncludeLabels: map[string]string{"runhold.scope": "core"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries, refresher, nil, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	targets, err := runner.ResolveJobTargets(context.Background())
	if err != nil {
		t.Fatalf("ResolveJobTargets: %v", err)
	}

	digestTargets := targets[maintenance.JobNameDigestRefresh].Nodes
	if len(digestTargets) != 1 {
		t.Fatalf("digest-refresh targetNodes = %+v, want exactly node-included", digestTargets)
	}

	if digestTargets[0].NodeID != "node-included" {
		t.Errorf("NodeID = %q, want node-included", digestTargets[0].NodeID)
	}

	// The label filter that drops a node drops its workload from the count too.
	count := targets[maintenance.JobNameDigestRefresh].WorkloadCount
	if count == nil || *count != 1 {
		t.Errorf("WorkloadCount = %v, want 1", count)
	}
}

// TestResolveJobTargets_DigestRefresh_ByTargetKind: the nodes a job is reported as reaching are the
// nodes its enabled kinds resolve to.
//
// A Compose-only job described as covering every Swarm-service node would advertise work it will
// never do, and a Compose workload on a standalone Docker host — which has no Swarm node row at all
// — would leave that same job looking like it reaches nothing.
func TestResolveJobTargets_DigestRefresh_ByTargetKind(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name          string
		swarm         bool
		compose       bool
		want          []string
		wantWorkloads int
	}{
		{name: "swarm only", swarm: true, want: []string{"node-swarm"}, wantWorkloads: 1},
		{name: "compose only", compose: true, want: []string{"agent-standalone"}, wantWorkloads: 1},
		{
			name: "both kinds", swarm: true, compose: true,
			want: []string{"node-swarm", "agent-standalone"}, wantWorkloads: 2,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := newTestQueries(t)
			insertTestNode(t, queries, "node-swarm", "agent-swarm", "online")
			upsertServiceForAgent(t, queries, "svc-1", "agent-swarm")
			insertStandaloneAgent(t, queries, "agent-standalone")
			upsertComposeContainer(t, queries, "agent-standalone")

			jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
				Timezone: "UTC",
				DigestRefresh: config.DigestRefreshJobConfig{
					Enabled:     true,
					Schedule:    "0 4 * * *",
					Concurrency: 1,
					Targets: config.TargetsConfig{
						SwarmServices: config.TargetSelectorConfig{Enabled: testCase.swarm},
						ComposeContainers: config.TargetSelectorConfig{
							Enabled: testCase.compose,
						},
					},
				},
			})
			if err != nil {
				t.Fatalf("JobsFromConfig: %v", err)
			}

			runner := maintenance.NewRunner(
				queries,
				maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
				nil, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
			)

			targets, err := runner.ResolveJobTargets(context.Background())
			if err != nil {
				t.Fatalf("ResolveJobTargets: %v", err)
			}

			// Whichever identity the target carries: a Swarm node has a node ID, a plain Docker host
			// has only its agent, and the two are deliberately different fields so a client never
			// resolves one as the other.
			seen := make([]string, 0, len(targets[maintenance.JobNameDigestRefresh].Nodes))
			for _, node := range targets[maintenance.JobNameDigestRefresh].Nodes {
				if node.NodeID != "" {
					seen = append(seen, node.NodeID)

					continue
				}

				seen = append(seen, node.AgentID)
			}

			if len(seen) != len(testCase.want) {
				t.Fatalf("target nodes = %v, want %v", seen, testCase.want)
			}

			for _, wanted := range testCase.want {
				if !containsString(seen, wanted) {
					t.Errorf("target nodes = %v, want it to include %q", seen, wanted)
				}
			}

			// The workloads a run would evaluate: one per enabled kind here, counted the way the
			// run counts them, so the job page and a run's scanned count agree.
			count := targets[maintenance.JobNameDigestRefresh].WorkloadCount
			if count == nil || *count != testCase.wantWorkloads {
				t.Errorf("WorkloadCount = %v, want %d", count, testCase.wantWorkloads)
			}
		})
	}
}

// insertStandaloneAgent enrolls an agent with no Swarm node of its own, which is what a plain
// Docker host is.
func insertStandaloneAgent(t *testing.T, queries *db.Queries, agentID string) {
	t.Helper()

	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      agentID + ".local",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "none",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent %q: %v", agentID, err)
	}

	err = queries.UpdateAgentStatus(
		context.Background(), db.UpdateAgentStatusParams{AgentID: agentID, Status: "online"})
	if err != nil {
		t.Fatalf("set agent %q online: %v", agentID, err)
	}
}

// upsertStandaloneContainer puts one running container that no Compose project or Swarm service
// owns on an agent.
func upsertStandaloneContainer(t *testing.T, queries *db.Queries, containerID, agentID string) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID: containerID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        containerID,
		ImageRef:    "redis:latest",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed standalone container %q: %v", containerID, err)
	}
}

// upsertComposeContainer puts one running Compose instance on an agent.
func upsertComposeContainer(t *testing.T, queries *db.Queries, agentID string) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    "cont-" + agentID,
		AgentID:        sql.NullString{String: agentID, Valid: true},
		Name:           "media-web-1",
		ImageRef:       "nginx:1",
		Status:         "running",
		ComposeProject: sql.NullString{String: "media", Valid: true},
		ComposeService: sql.NullString{String: "web", Valid: true},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed compose container on %q: %v", agentID, err)
	}
}

func setServiceLabels(
	t *testing.T,
	queries *db.Queries,
	serviceID string,
	labels map[string]string,
) {
	t.Helper()

	svc, err := queries.GetServiceByID(context.Background(), serviceID)
	if err != nil {
		t.Fatalf("get service %q: %v", serviceID, err)
	}

	raw, marshalErr := json.Marshal(labels)
	if marshalErr != nil {
		t.Fatalf("marshal labels: %v", marshalErr)
	}

	err = queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID:   svc.ServiceID,
		AgentID:     svc.AgentID,
		Name:        svc.Name,
		Mode:        svc.Mode,
		ImageRef:    svc.ImageRef,
		ImageDigest: svc.ImageDigest,
		Labels:      sql.NullString{String: string(raw), Valid: true},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service %q: %v", serviceID, err)
	}
}
