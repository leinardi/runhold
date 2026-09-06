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
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	rawdocker "github.com/docker/docker/client"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/labels"
)

// TestPrune_ScheduledJob covers the v0.4b scheduled-prune flow end-to-end against the manager node's
// real Docker daemon:
//
//   - Seed: one unprotected stopped container, one runhold.prune.protect=true stopped container,
//     and one dangling image on the cluster manager (maintenance.md §10.5/§10.10, labels.md).
//   - A manual dry run (maintenance.md §10.6) previews the plan — counts the junk container and the
//     dangling image, counts the protected container as skipped, and deletes nothing.
//   - A manual real run prunes the junk container and the dangling image, leaves the protected
//     container untouched, records per-node report rows (including the pre-execution preview per
//     §10.6) and node.prune/job.run audit events.
//
// A job.PruneTargets == "all" run dispatches node.prune once per discovered node, and a node with
// no agent bound to it is reported as a failed target rather than skipped (edge-cases.md §15.12).
// The fixture therefore launches one agent per cluster node — nodes.agent_id comes from the
// agent_node_bindings mapping, so only the node an agent claims for itself is reachable. Seeded
// junk lives on the manager alone, so assertions check "at least one target reports X" rather than
// pinning outcomes to a specific target index.
func TestPrune_ScheduledJob(t *testing.T) {
	requireCluster(t)

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "0 3 * * *",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy: config.PrunePolicyConfig{
				Containers: true,
				Images:     true,
			},
			ConcurrencyPerNode: 1,
		},
	}

	fix, _ := newController(t, &controllerOpts{
		maintenance:        maintCfg,
		startMaintenance:   true,
		startNotifications: true,
	})

	launchAgentPerNode(t, fix)

	rawCli, err := rawdocker.NewClientWithOpts(
		rawdocker.WithHost(cluster.Manager.DockerHost),
		rawdocker.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create raw Docker client for the cluster manager")
	t.Cleanup(func() { _ = rawCli.Close() })

	junkCtrID := createStoppedContainer(t, rawCli, "prune-junk", nil)
	protectedCtrID := createStoppedContainer(t, rawCli, "prune-protected", map[string]string{
		labels.KeyPruneProtect: "true",
	})
	danglingImageID := createDanglingImage(t, rawCli)

	t.Run("dry_run_previews_without_deleting", func(subT *testing.T) {
		var report maintenanceRunPayload
		fix.mustPost(
			subT,
			"/api/jobs/prune/run",
			map[string]bool{"dryRun": true},
			http.StatusOK,
			&report,
		)

		assert.True(subT, report.DryRun)
		require.NotEmpty(subT, report.Targets, "dry run must report at least one node target")

		var sawJunk, sawProtected, sawImage, sawSpace bool

		for _, tgt := range report.Targets {
			assert.Equal(subT, "would_prune", tgt.Result)

			if tgt.Prune == nil {
				continue
			}

			if tgt.Prune.Containers != nil {
				if tgt.Prune.Containers.Count >= 1 {
					sawJunk = true
				}

				if tgt.Prune.Containers.ProtectedSkipped >= 1 {
					sawProtected = true
				}

				if tgt.Prune.Containers.SpaceReclaimed > 0 {
					sawSpace = true
				}
			}

			if tgt.Prune.Images != nil {
				if tgt.Prune.Images.Count >= 1 {
					sawImage = true
				}

				if tgt.Prune.Images.SpaceReclaimed > 0 {
					sawSpace = true
				}
			}
		}

		assert.True(subT, sawJunk, "dry-run plan must count the unprotected stopped container")
		assert.True(
			subT,
			sawProtected,
			"dry-run plan must count the protected container as skipped, not removed",
		)
		assert.True(subT, sawImage, "dry-run plan must count the dangling image")
		assert.True(subT, sawSpace, "dry-run plan must estimate reclaimed space")

		assertContainerExists(subT, rawCli, junkCtrID, true)
		assertContainerExists(subT, rawCli, protectedCtrID, true)
		assertImageExists(subT, rawCli, danglingImageID, true)
	})

	t.Run("real_run_prunes_junk_and_spares_protected", func(subT *testing.T) {
		var accepted struct {
			RunID  string `json:"runId"`
			Status string `json:"status"`
		}
		fix.mustPost(
			subT,
			"/api/jobs/prune/run",
			map[string]bool{"dryRun": false},
			http.StatusAccepted,
			&accepted,
		)
		require.NotEmpty(subT, accepted.RunID)

		var report maintenanceRunPayload
		completed := poll(subT, inventoryWait, func() bool {
			st := fix.get(subT, "/api/maintenance/runs/"+accepted.RunID, &report)
			return st == http.StatusOK && report.Status != "running"
		})
		require.True(
			subT,
			completed,
			"prune run must reach a terminal status within %s",
			inventoryWait,
		)

		assert.Equal(subT, "completed", report.Status)
		require.NotNil(subT, report.Summary)
		assert.Equal(subT, 0, report.Summary.Failed)
		assert.Equal(subT, len(report.Targets), report.Summary.Updated)

		var sawRemoval, sawProtectedSkip, sawPlan, sawImageRemoval, sawSpace, sawPlanSpace bool

		for _, tgt := range report.Targets {
			assert.Equal(subT, "pruned", tgt.Result)

			if tgt.PrunePlan != nil {
				sawPlan = true

				if tgt.PrunePlan.Containers != nil && tgt.PrunePlan.Containers.SpaceReclaimed > 0 {
					sawPlanSpace = true
				}

				if tgt.PrunePlan.Images != nil && tgt.PrunePlan.Images.SpaceReclaimed > 0 {
					sawPlanSpace = true
				}
			}

			if tgt.Prune == nil {
				continue
			}

			if tgt.Prune.Containers != nil {
				if tgt.Prune.Containers.Count >= 1 {
					sawRemoval = true
				}

				if tgt.Prune.Containers.ProtectedSkipped >= 1 {
					sawProtectedSkip = true
				}

				if tgt.Prune.Containers.SpaceReclaimed > 0 {
					sawSpace = true
				}
			}

			if tgt.Prune.Images != nil {
				if tgt.Prune.Images.Count >= 1 {
					sawImageRemoval = true
				}

				if tgt.Prune.Images.SpaceReclaimed > 0 {
					sawSpace = true
				}
			}
		}

		assert.True(subT, sawRemoval, "at least one node target must report the removed container")
		assert.True(
			subT,
			sawProtectedSkip,
			"at least one node target must report the protected container skipped",
		)
		assert.True(subT, sawImageRemoval, "at least one node target must report the removed image")
		assert.True(subT, sawSpace, "at least one node target must report reclaimed space")
		assert.True(
			subT,
			sawPlan,
			"a real prune run must reference the preview computed immediately before execution",
		)
		assert.True(
			subT,
			sawPlanSpace,
			"the pre-execution plan must also estimate reclaimed space",
		)

		assertContainerExists(subT, rawCli, junkCtrID, false)
		assertContainerExists(subT, rawCli, protectedCtrID, true)
		assertImageExists(subT, rawCli, danglingImageID, false)

		var jobAudit struct {
			Events []map[string]any `json:"events"`
		}
		jobAuditStatus := fix.get(
			subT,
			"/api/audit?target_type=job&target_id=prune&action=job.run",
			&jobAudit,
		)
		require.Equal(subT, http.StatusOK, jobAuditStatus)
		assert.NotEmpty(subT, jobAudit.Events, "a job.run audit row must exist for the prune job")

		var nodeAudit struct {
			Events []map[string]any `json:"events"`
		}
		nodeAuditStatus := fix.get(
			subT,
			"/api/audit?target_type=node&action=node.prune",
			&nodeAudit,
		)
		require.Equal(subT, http.StatusOK, nodeAuditStatus)
		assert.NotEmpty(subT, nodeAudit.Events, "a per-node node.prune audit row must exist")
	})
}

// TestPrune_LockedByDigestRefresh verifies that prune and digest_refresh are mutually
// exclusive (maintenance.md §10.11; edge-cases.md §15.9: pruning while a digest refresh is
// actively updating services is unsafe): triggering prune while a digest-refresh run holds the
// job-type lock is rejected with 409 and recorded as a skipped ops_history row, never queued.
func TestPrune_LockedByDigestRefresh(t *testing.T) {
	requireCluster(t)

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)
	regAddr := strings.TrimPrefix(regSrv.URL, "http://")

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 1,
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{Enabled: true},
			},
		},
		Prune: config.PruneJobConfig{
			Enabled:            true,
			Schedule:           "0 3 * * *",
			Targets:            config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy:             config.PrunePolicyConfig{Containers: true},
			ConcurrencyPerNode: 1,
		},
	}

	fix, _ := newController(t, &controllerOpts{
		maintenance:        maintCfg,
		startMaintenance:   true,
		startNotifications: true,
	})

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Enough eligible filler services that the digest-refresh run (concurrency=1) stays in flight
	// long enough for the prune trigger fired immediately afterwards to reliably observe the lock
	// still held — mirrors TestMaintenance_Jobs's concurrent-trigger subtest.
	const fillerCount = 10

	fillerIDs := make(map[string]bool, fillerCount)
	for i := range fillerCount {
		ref := fmt.Sprintf("%s/test/prune-lock-filler-%d:v1", regAddr, i)
		pushTestImage(t, ref, fmt.Sprintf("filler=%d\n", i))
		fillerIDs[deploySwarmService(t, cluster, ref, fmt.Sprintf("v04b-filler-%d", i))] = true
	}

	fillersReady := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}
		fix.get(t, "/api/services", &result)

		seen := 0

		for _, item := range result.Items {
			if fillerIDs[item.ServiceID] {
				seen++
			}
		}

		return seen == len(fillerIDs)
	})
	require.True(
		t,
		fillersReady,
		"all %d filler services must appear in /api/services within %s",
		fillerCount,
		inventoryWait,
	)

	var digestRun struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}
	fix.mustPost(
		t,
		"/api/jobs/digest-refresh/run",
		map[string]bool{"dryRun": false},
		http.StatusAccepted,
		&digestRun,
	)
	require.NotEmpty(t, digestRun.RunID)

	status, body := fix.request(
		t,
		http.MethodPost,
		"/api/jobs/prune/run",
		map[string]bool{"dryRun": false},
	)
	require.Equal(
		t,
		http.StatusConflict,
		status,
		"prune must be rejected while digest-refresh holds the lock: %s",
		string(body),
	)

	var errResp map[string]any
	require.NoError(t, json.Unmarshal(body, &errResp))
	assert.Equal(t, "job_locked", errResp["code"])

	// Drain the digest-refresh run so it doesn't bleed into other tests.
	var digestReport maintenanceRunPayload
	completed := poll(t, inventoryWait, func() bool {
		st := fix.get(t, "/api/maintenance/runs/"+digestRun.RunID, &digestReport)
		return st == http.StatusOK && digestReport.Status != "running"
	})
	require.True(
		t,
		completed,
		"digest-refresh run must reach a terminal status within %s",
		inventoryWait,
	)

	var skipped struct {
		Items []struct {
			Status string `json:"status"`
		} `json:"items"`
	}
	fix.get(t, "/api/maintenance/runs?jobName=prune&status=skipped", &skipped)
	assert.NotEmpty(
		t,
		skipped.Items,
		"the rejected prune trigger must still be recorded as a skipped ops_history row",
	)
}

// TestPrune_NodeOnRequest drives POST /api/nodes/{id}/prune against a real daemon.
//
// The point of the endpoint is that it is the prune job's own policy applied to one node, so this
// asserts on the things that make that true rather than on "something got deleted": the run is
// recorded under the prune job with trigger manual, the protect label is honoured without an
// override, and the containers on the node afterwards are exactly the ones the policy spares.
func TestPrune_NodeOnRequest(t *testing.T) {
	requireCluster(t)

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "0 3 * * *",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy: config.PrunePolicyConfig{
				Containers: true,
			},
			ConcurrencyPerNode: 1,
		},
	}

	fix, _ := newController(t, &controllerOpts{
		maintenance:        maintCfg,
		startMaintenance:   true,
		startNotifications: true,
	})

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// The node to prune is the one this test's agent claimed for itself, not simply the first node
	// listed: the manager agent reports every Swarm node but binds only its own (node_binding.go),
	// and a node prune on a node with no agent is refused with 409 rather than run.
	var nodeID string

	nodeBound := poll(t, inventoryWait, func() bool {
		var nodes []struct {
			NodeID  string  `json:"nodeId"`
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &nodes)

		for idx := range nodes {
			if nodes[idx].AgentID != nil && *nodes[idx].AgentID == agentID {
				nodeID = nodes[idx].NodeID

				return true
			}
		}

		return false
	})
	require.True(
		t,
		nodeBound,
		"the agent's own node must appear bound in /api/nodes within %s",
		inventoryWait,
	)

	// The prune is refused outright while the agent is not reporting, so the fixture waits for the
	// session the endpoint requires rather than racing it.
	online := poll(t, inventoryWait, func() bool {
		var agents []struct {
			Status string `json:"status"`
		}

		fix.get(t, "/api/agents", &agents)

		return len(agents) > 0 && agents[0].Status == "online"
	})
	require.True(t, online, "the agent must read online within %s", inventoryWait)

	rawCli, err := rawdocker.NewClientWithOpts(
		rawdocker.WithHost(cluster.Manager.DockerHost),
		rawdocker.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create raw Docker client for the cluster manager")
	t.Cleanup(func() { _ = rawCli.Close() })

	junkCtrID := createStoppedContainer(t, rawCli, "node-prune-junk", nil)
	protectedCtrID := createStoppedContainer(t, rawCli, "node-prune-protected", map[string]string{
		labels.KeyPruneProtect: "true",
	})

	var accepted struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}

	fix.mustPost(
		t,
		"/api/nodes/"+nodeID+"/prune",
		map[string]bool{"override": false},
		http.StatusAccepted,
		&accepted,
	)
	require.NotEmpty(t, accepted.RunID, "the response must name the run to poll")
	assert.Equal(t, "running", accepted.Status)

	var report maintenanceRunPayload

	completed := poll(t, inventoryWait, func() bool {
		st := fix.get(t, "/api/maintenance/runs/"+accepted.RunID, &report)

		return st == http.StatusOK && report.Status != "running"
	})
	require.True(
		t,
		completed,
		"the node prune must reach a terminal status within %s",
		inventoryWait,
	)

	// Recorded as a prune-job run, not as a second kind of prune: this is what makes prune history
	// one story regardless of what triggered a given run.
	assert.Equal(t, "completed", report.Status)
	assert.Equal(t, "prune", report.JobName)
	assert.Equal(t, "manual", report.Trigger)
	assert.False(t, report.DryRun, "a node prune deletes; it is never recorded as a dry run")

	// One target, because one node was named.
	require.Len(t, report.Targets, 1)
	assert.Equal(t, "pruned", report.Targets[0].Result)

	// The label is honoured without an override, exactly as it is for the scheduled job.
	assertContainerExists(t, rawCli, junkCtrID, false)
	assertContainerExists(t, rawCli, protectedCtrID, true)
}

// TestPrune_NodeOfflineAgentIsRefused pins the refusal an operator sees when the node
// cannot be reached: a conflict naming the reason, and no run recorded for a prune that never
// began. The alternative — recording it as a failed run — would fill prune history with rows about
// an agent's absence rather than about pruning.
func TestPrune_NodeOfflineAgentIsRefused(t *testing.T) {
	requireCluster(t)

	maintCfg := config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "0 3 * * *",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
			Policy:   config.PrunePolicyConfig{Containers: true},
		},
	}

	fix, _ := newController(t, &controllerOpts{
		maintenance:        maintCfg,
		startMaintenance:   true,
		startNotifications: true,
	})

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)

	stopAgent := launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Same reason as TestPrune_NodeOnRequest: the refusal under test is the one for a node whose own
	// agent went away, so the node must be the one this agent is bound to.
	var nodeID string

	nodeBound := poll(t, inventoryWait, func() bool {
		var nodes []struct {
			NodeID  string  `json:"nodeId"`
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &nodes)

		for idx := range nodes {
			if nodes[idx].AgentID != nil && *nodes[idx].AgentID == agentID {
				nodeID = nodes[idx].NodeID

				return true
			}
		}

		return false
	})
	require.True(
		t,
		nodeBound,
		"the agent's own node must appear bound in /api/nodes within %s",
		inventoryWait,
	)

	stopAgent()

	offline := poll(t, inventoryWait, func() bool {
		var agents []struct {
			Status string `json:"status"`
		}

		fix.get(t, "/api/agents", &agents)

		return len(agents) > 0 && agents[0].Status == "offline"
	})
	require.True(t, offline, "the agent must read offline within %s of stopping", inventoryWait)

	status, body := fix.request(
		t,
		http.MethodPost,
		"/api/nodes/"+nodeID+"/prune",
		map[string]bool{"override": false},
	)
	require.Equal(t, http.StatusConflict, status, "body: %s", body)
	assert.Contains(t, string(body), "agent_offline")
}
