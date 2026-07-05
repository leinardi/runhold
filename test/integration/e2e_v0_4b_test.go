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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	dockerclient "github.com/docker/docker/client"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/testenv"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

// TestE2E_V0_4b_Prune covers the v0.4b scheduled-prune flow end-to-end against the manager node's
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
// The default test cluster reports every Swarm node (1 manager + 2 workers) through the single
// manager agent connection this test launches (internal/transport/hub.go upsertNode stamps every
// discovered node with the reporting agent's ID), so a job.PruneTargets == "all" run dispatches
// node.prune once per discovered node — all routed to the same physical Docker daemon. Assertions
// therefore check "at least one target reports X" rather than pinning outcomes to a specific
// target index.
func TestE2E_V0_4b_Prune(t *testing.T) {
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

	fix, _ := newMaintenanceController(t, testBootstrapToken, maintCfg)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	nodesUp := poll(t, inventoryWait, func() bool {
		var result []map[string]any

		fix.get(t, "/api/nodes", &result)

		return len(result) > 0
	})
	require.True(t, nodesUp, "nodes must appear in /api/nodes within %s", inventoryWait)

	rawCli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cluster.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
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

// TestE2E_V0_4b_PruneLockedByDigestRefresh verifies that prune and digest_refresh are mutually
// exclusive (maintenance.md §10.11; edge-cases.md §15.9: pruning while a digest refresh is
// actively updating services is unsafe): triggering prune while a digest-refresh run holds the
// job-type lock is rejected with 409 and recorded as a skipped ops_history row, never queued.
func TestE2E_V0_4b_PruneLockedByDigestRefresh(t *testing.T) {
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

	fix, _ := newMaintenanceController(t, testBootstrapToken, maintCfg)

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// Enough eligible filler services that the digest-refresh run (concurrency=1) stays in flight
	// long enough for the prune trigger fired immediately afterwards to reliably observe the lock
	// still held — mirrors TestE2E_V0_4_Maintenance's concurrent-trigger subtest.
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

// pullTestImage pulls ref into the Docker daemon reachable via cli, draining the pull stream to
// completion. Idempotent — a no-op layer check if the image is already present.
func pullTestImage(t *testing.T, cli *dockerclient.Client, ref string) {
	t.Helper()

	rc, err := cli.ImagePull(t.Context(), ref, image.PullOptions{})
	require.NoError(t, err, "pull image %q", ref)

	defer func() { _ = rc.Close() }()

	_, err = io.Copy(io.Discard, rc)
	require.NoError(t, err, "drain image pull stream for %q", ref)
}

// createStoppedContainer creates and starts then stops a container from the shared nginx test
// image, applying extraLabels, and registers t.Cleanup to force-remove it. The returned container
// sits in the "exited" state — a prune candidate unless extraLabels marks it protected.
func createStoppedContainer(
	t *testing.T,
	cli *dockerclient.Client,
	name string,
	extraLabels map[string]string,
) string {
	t.Helper()

	pullTestImage(t, cli, fixtures.NginxReplicatedImage)

	ctx := t.Context()

	resp, err := cli.ContainerCreate(
		ctx,
		&container.Config{Image: fixtures.NginxReplicatedImage, Labels: extraLabels},
		nil, nil, nil,
		testenv.ResourceName(cluster.Spec.EnvID, name),
	)
	require.NoError(t, err, "create container %q", name)
	t.Cleanup(func() {
		_ = cli.ContainerRemove(context.Background(), resp.ID, container.RemoveOptions{Force: true})
	})

	require.NoError(
		t,
		cli.ContainerStart(ctx, resp.ID, container.StartOptions{}),
		"start container %q",
		name,
	)

	stopTimeout := 1
	require.NoError(
		t,
		cli.ContainerStop(ctx, resp.ID, container.StopOptions{Timeout: &stopTimeout}),
		"stop container %q", name,
	)

	return resp.ID
}

// createDanglingImage commits a throwaway container (never tagged, so the result is dangling —
// exactly what "docker image prune" targets) and registers t.Cleanup to force-remove it. The
// throwaway container writes a few MB into its writable layer before being committed: an
// unmodified commit shares every layer with the still-tagged base image and would let the daemon
// reclaim ~0 bytes on removal, making a real-run SpaceReclaimed>0 assertion flaky.
func createDanglingImage(t *testing.T, cli *dockerclient.Client) string {
	t.Helper()

	pullTestImage(t, cli, fixtures.NginxReplicatedImage)

	ctx := t.Context()

	resp, err := cli.ContainerCreate(
		ctx,
		&container.Config{
			Image: fixtures.NginxReplicatedImage,
			Cmd:   []string{"sh", "-c", "dd if=/dev/zero of=/prune-marker bs=1M count=2"},
		},
		nil, nil, nil,
		testenv.ResourceName(cluster.Spec.EnvID, "prune-dangling-src"),
	)
	require.NoError(t, err, "create throwaway container for image commit")
	t.Cleanup(func() {
		_ = cli.ContainerRemove(context.Background(), resp.ID, container.RemoveOptions{Force: true})
	})

	require.NoError(
		t,
		cli.ContainerStart(ctx, resp.ID, container.StartOptions{}),
		"start throwaway container",
	)

	waitCh, waitErrCh := cli.ContainerWait(ctx, resp.ID, container.WaitConditionNotRunning)
	select {
	case <-waitCh:
	case waitErr := <-waitErrCh:
		require.NoError(t, waitErr, "wait for throwaway container to write its marker file")
	case <-time.After(30 * time.Second):
		t.Fatal("throwaway container did not exit before writing its marker file")
	}

	commit, err := cli.ContainerCommit(ctx, resp.ID, container.CommitOptions{})
	require.NoError(t, err, "commit throwaway container to a dangling image")

	require.NoError(
		t,
		cli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true}),
		"remove throwaway container after commit",
	)

	t.Cleanup(func() {
		_, _ = cli.ImageRemove(context.Background(), commit.ID, image.RemoveOptions{Force: true})
	})

	return commit.ID
}

// assertContainerExists inspects containerID and asserts it exists (or has been removed).
func assertContainerExists(
	t *testing.T,
	cli *dockerclient.Client,
	containerID string,
	wantExists bool,
) {
	t.Helper()

	_, err := cli.ContainerInspect(t.Context(), containerID)
	if wantExists {
		assert.NoError(t, err, "container %s must still exist", containerID)
	} else {
		assert.True(
			t,
			dockerclient.IsErrNotFound(err),
			"container %s must have been removed, got err=%v",
			containerID,
			err,
		)
	}
}

// assertImageExists inspects imageID and asserts it exists (or has been removed).
func assertImageExists(t *testing.T, cli *dockerclient.Client, imageID string, wantExists bool) {
	t.Helper()

	_, err := cli.ImageInspect(t.Context(), imageID)
	if wantExists {
		assert.NoError(t, err, "image %s must still exist", imageID)
	} else {
		assert.True(
			t,
			dockerclient.IsErrNotFound(err),
			"image %s must have been removed, got err=%v",
			imageID,
			err,
		)
	}
}
