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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dockerswarm "github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// prunePolicyPayload mirrors maintenance.PrunePolicySummary — the echoed prune policy on a job
// listing or run report (see internal/maintenance/prune.go).
type prunePolicyPayload struct {
	Until      string `json:"until,omitempty"`
	Containers bool   `json:"containers"`
	Networks   bool   `json:"networks"`
	Images     bool   `json:"images"`
	BuildCache bool   `json:"buildCache"`
	AllImages  bool   `json:"allImages"`
	Volumes    bool   `json:"volumes"`
}

// pruneCategoryPayload mirrors dockerclient.PruneCategoryResult.
type pruneCategoryPayload struct {
	Count            int    `json:"count"`
	SpaceReclaimed   uint64 `json:"spaceReclaimed"`
	ProtectedSkipped int    `json:"protectedSkipped,omitempty"`
}

// pruneResultPayload mirrors dockerclient.PruneResult — the per-category prune outcome nested in
// a prune job's TargetResult (see internal/maintenance/runner.go's TargetResult.Prune/PrunePlan).
type pruneResultPayload struct {
	Containers *pruneCategoryPayload `json:"containers,omitempty"`
	Networks   *pruneCategoryPayload `json:"networks,omitempty"`
	Images     *pruneCategoryPayload `json:"images,omitempty"`
	BuildCache *pruneCategoryPayload `json:"buildCache,omitempty"`
	Volumes    *pruneCategoryPayload `json:"volumes,omitempty"`
}

// maintenanceRunTargetPayload mirrors one entry of maintenance.RunReport.Targets
// (internal/maintenance/runner.go's TargetResult) closely enough for e2e assertions.
type maintenanceRunTargetPayload struct {
	ServiceID string              `json:"serviceId"`
	Service   string              `json:"service"`
	Node      string              `json:"node,omitempty"`
	Image     string              `json:"image"`
	OldDigest string              `json:"oldDigest,omitempty"`
	NewDigest string              `json:"newDigest,omitempty"`
	Result    string              `json:"result"`
	Detail    string              `json:"detail,omitempty"`
	Prune     *pruneResultPayload `json:"prune,omitempty"`
	PrunePlan *pruneResultPayload `json:"prunePlan,omitempty"`
}

// maintenanceRunPayload mirrors the MaintenanceRun API schema (api/openapi.yaml) closely enough
// for e2e assertions — see internal/api/jobs/handler.go's maintenanceRunJSON for the source shape.
type maintenanceRunPayload struct {
	RunID     string  `json:"runId"`
	JobName   string  `json:"jobName"`
	JobType   string  `json:"jobType"`
	Trigger   string  `json:"trigger"`
	Actor     string  `json:"actor"`
	Status    string  `json:"status"`
	DryRun    bool    `json:"dryRun"`
	StartedAt string  `json:"startedAt"`
	EndedAt   *string `json:"endedAt,omitempty"`
	Summary   *struct {
		Scanned int `json:"scanned"`
		Updated int `json:"updated"`
		Skipped int `json:"skipped"`
		Failed  int `json:"failed"`
	} `json:"summary,omitempty"`
	Targets     []maintenanceRunTargetPayload `json:"targets,omitempty"`
	PrunePolicy *prunePolicyPayload           `json:"prunePolicy,omitempty"`
}

// newMaintenanceController spins up an in-process controller like newController, but with a
// caller-supplied MaintenanceConfig and its scheduler started — so /api/jobs reports a real
// nextRun and manual job triggers exercise the full v0.4a wiring (server.New + StartMaintenance),
// not just the Runner in isolation.
func newMaintenanceController(
	t *testing.T,
	bootstrapTok string,
	maintCfg config.MaintenanceConfig,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	return newMaintenanceControllerWithNotifications(
		t, bootstrapTok, maintCfg, config.NotificationsConfig{},
	)
}

// newMaintenanceControllerWithNotifications is newMaintenanceController plus a caller-supplied
// NotificationsConfig, so a test can also exercise the v0.4c notifier (routes + channels) wired
// into the same real server.New + StartMaintenance path.
func newMaintenanceControllerWithNotifications(
	t *testing.T,
	bootstrapTok string,
	maintCfg config.MaintenanceConfig,
	notifCfg config.NotificationsConfig,
) (*ctrlFixture, *server.Server) {
	t.Helper()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)
	auditor := audit.New(queries)

	authCfg := config.AuthConfig{BootstrapToken: bootstrapTok}
	srv := server.New(
		config.ServerConfig{},
		authCfg,
		config.ImageConfig{},
		config.TerminalConfig{},
		maintCfg,
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		notifCfg,
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		nil,
		auditor,
		queries,
		registry.New(nil, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	srv.StartMaintenance(context.Background())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.StopMaintenance(ctx)
	})

	srv.StartNotifications(context.Background())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.StopNotifications(ctx)
	})

	return &ctrlFixture{baseURL: testSrv.URL, queries: queries, client: testSrv.Client()}, srv
}

// TestE2E_V0_4_Maintenance covers the v0.4a scheduled-maintenance flows end-to-end, driven entirely
// by manual triggers against the real controller wiring (scheduler, runner, lock manager, ops
// history) rather than waiting on real cron ticks:
//
//   - GET /api/jobs lists both configured jobs with a real nextRun (scheduler started).
//   - A manual real run converges an eligible service to the new digest, persists an ops_history
//     row, and produces both a job.run and a per-service digest-refresh audit row.
//   - A manual dry run previews the same eligible service without mutating it or persisting a row.
//   - A scan job run always behaves as a dry run — it never mutates, even when a target is
//     eligible for a digest refresh.
//   - Triggering the same job while a run is already in flight is rejected with 409 and recorded
//     as a skipped ops_history row (maintenance.md §10.11: skip + record, never queue).
func TestE2E_V0_4_Maintenance(t *testing.T) {
	requireCluster(t)

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)
	regAddr := strings.TrimPrefix(regSrv.URL, "http://")

	floatingRef := regAddr + "/test/maint-app:v1"
	digest1 := pushTestImage(t, floatingRef, "version=1\n")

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
		ImageScan: config.ImageScanJobConfig{
			Enabled:  true,
			Schedule: "30 8 * * *",
			Mode:     config.ImageScanModeMonitorOnly,
		},
	}

	fix, _ := newMaintenanceController(t, testBootstrapToken, maintCfg)

	svcID := deploySwarmService(t, cluster, floatingRef, "v04-app")

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	ready := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}
		fix.get(t, "/api/services", &result)
		for _, item := range result.Items {
			if item.ServiceID == svcID {
				return true
			}
		}
		return false
	})
	require.True(t, ready, "service must appear in /api/services within %s", inventoryWait)

	t.Run("jobs_list_reports_configured_jobs_with_next_run", func(subT *testing.T) {
		var list struct {
			Items []struct {
				Name    string  `json:"name"`
				Enabled bool    `json:"enabled"`
				NextRun *string `json:"nextRun"`
			} `json:"items"`
			Total int `json:"total"`
		}
		status := fix.get(subT, "/api/jobs", &list)
		require.Equal(subT, http.StatusOK, status)
		require.Len(
			subT,
			list.Items,
			3,
			"digest_refresh, scan, and prune jobs must always be listed, even when disabled",
		)

		byName := make(map[string]int, len(list.Items))
		for i, job := range list.Items {
			byName[job.Name] = i
		}

		digestIdx, ok := byName["digest-refresh"]
		require.True(subT, ok, "digest-refresh job must be listed")
		assert.True(subT, list.Items[digestIdx].Enabled)
		assert.NotNil(
			subT,
			list.Items[digestIdx].NextRun,
			"an enabled job with a started scheduler must report a nextRun",
		)

		scanIdx, ok := byName["image-scan"]
		require.True(subT, ok, "image-scan job must be listed")
		assert.True(subT, list.Items[scanIdx].Enabled)
		assert.NotNil(subT, list.Items[scanIdx].NextRun)

		pruneIdx, ok := byName["prune"]
		require.True(subT, ok, "prune job must always be listed, even when unconfigured/disabled")
		assert.False(subT, list.Items[pruneIdx].Enabled)
		assert.Nil(
			subT,
			list.Items[pruneIdx].NextRun,
			"a disabled job must not report a nextRun",
		)
	})

	var digest2 string

	var dryRunSvcID string
	var dryDigest2 string

	t.Run("manual_real_run_converges_the_eligible_service", func(subT *testing.T) {
		digest2 = pushTestImage(subT, floatingRef, "version=2\n")
		require.NotEqual(subT, digest1, digest2, "two pushes must yield different digests")

		var accepted struct {
			RunID  string `json:"runId"`
			Status string `json:"status"`
		}
		fix.mustPost(
			subT,
			"/api/jobs/digest-refresh/run",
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
		require.True(subT, completed, "run must reach a terminal status within %s", inventoryWait)

		assert.Equal(subT, "completed", report.Status)
		require.NotNil(subT, report.Summary)
		assert.Equal(subT, 1, report.Summary.Updated)
		assert.Equal(subT, 0, report.Summary.Failed)

		require.Len(subT, report.Targets, 1)
		assert.Equal(subT, "updated", report.Targets[0].Result)
		assert.Equal(subT, digest2, report.Targets[0].NewDigest)

		specCli, specErr := dockerclient.NewClientWithOpts(
			dockerclient.WithHost(cluster.Manager.DockerHost),
			dockerclient.WithAPIVersionNegotiation(),
		)
		require.NoError(subT, specErr, "create docker client for spec assertion")
		subT.Cleanup(func() { _ = specCli.Close() })

		converged := poll(subT, inventoryWait, func() bool {
			svc, _, err := specCli.ServiceInspectWithRaw(
				subT.Context(),
				svcID,
				dockerswarm.ServiceInspectOptions{},
			)
			return err == nil &&
				strings.Contains(svc.Spec.TaskTemplate.ContainerSpec.Image, digest2)
		})
		require.True(subT, converged,
			"Docker service spec must reference new digest %s within %s", digest2, inventoryWait)

		var jobAudit struct {
			Events []map[string]any `json:"events"`
		}
		jobAuditStatus := fix.get(
			subT,
			"/api/audit?target_type=job&target_id=digest-refresh&action=job.run",
			&jobAudit,
		)
		require.Equal(subT, http.StatusOK, jobAuditStatus)
		assert.NotEmpty(
			subT,
			jobAudit.Events,
			"a job.run audit row must exist for the digest-refresh job",
		)

		var svcAudit struct {
			Events []map[string]any `json:"events"`
		}
		svcAuditStatus := fix.get(
			subT,
			"/api/audit?target_type=service&target_id="+svcID+"&action=service.image_digest_refresh",
			&svcAudit,
		)
		require.Equal(subT, http.StatusOK, svcAuditStatus)
		assert.NotEmpty(subT, svcAudit.Events, "a per-service digest-refresh audit row must exist")
	})

	t.Run("dry_run_previews_without_mutating_or_persisting", func(subT *testing.T) {
		// A fresh service, never refreshed before: once digest-refresh applies a real update it
		// rewrites the running image to a resolved "tag@digest" reference, which imagecheck then
		// classifies as digest-pinned (image.IsDigestPinned only checks HasDigest, not HasTag) —
		// so the already-refreshed service from the previous subtest is no longer eligible and
		// cannot be reused here. The job scopes to every service, so both still show up in the
		// report; only this subtest's own target is asserted on.
		// Deployed and pushed against the parent t, not subT: dryRunSvcID/dryDigest2 must survive
		// into the later scan_run subtest, but t.Cleanup registered on subT would tear the
		// service down as soon as this subtest function returns.
		dryRunRef := regAddr + "/test/maint-dryrun:v1"
		dryDigest1 := pushTestImage(t, dryRunRef, "dryrun=1\n")
		dryDigest2 = pushTestImage(t, dryRunRef, "dryrun=2\n")
		require.NotEqual(subT, dryDigest1, dryDigest2)

		dryRunSvcID = deploySwarmService(t, cluster, dryRunRef, "v04-dryrun-app")

		svcReady := poll(subT, inventoryWait, func() bool {
			var result struct {
				Items []struct {
					ServiceID string `json:"serviceId"`
				} `json:"items"`
			}
			fix.get(subT, "/api/services", &result)
			for _, item := range result.Items {
				if item.ServiceID == dryRunSvcID {
					return true
				}
			}
			return false
		})
		require.True(
			subT,
			svcReady,
			"service must appear in /api/services within %s",
			inventoryWait,
		)

		var before struct {
			Total int64 `json:"total"`
		}
		fix.get(subT, "/api/maintenance/runs?jobName=digest-refresh", &before)

		var report maintenanceRunPayload
		fix.mustPost(
			subT,
			"/api/jobs/digest-refresh/run",
			map[string]bool{"dryRun": true},
			http.StatusOK,
			&report,
		)

		assert.True(subT, report.DryRun)

		var target *maintenanceRunTargetPayload
		for i := range report.Targets {
			if report.Targets[i].ServiceID == dryRunSvcID {
				target = &report.Targets[i]

				break
			}
		}
		require.NotNil(subT, target, "report must include a target for the dry-run service")
		assert.Equal(subT, "would_refresh", target.Result)
		assert.Equal(subT, dryDigest2, target.NewDigest)

		var after struct {
			Total int64 `json:"total"`
		}
		fix.get(subT, "/api/maintenance/runs?jobName=digest-refresh", &after)
		assert.Equal(
			subT,
			before.Total,
			after.Total,
			"a manual dry run must never persist an ops_history row",
		)

		specCli, specErr := dockerclient.NewClientWithOpts(
			dockerclient.WithHost(cluster.Manager.DockerHost),
			dockerclient.WithAPIVersionNegotiation(),
		)
		require.NoError(subT, specErr)
		subT.Cleanup(func() { _ = specCli.Close() })

		svc, _, err := specCli.ServiceInspectWithRaw(
			subT.Context(),
			dryRunSvcID,
			dockerswarm.ServiceInspectOptions{},
		)
		require.NoError(subT, err)
		assert.NotContains(subT, svc.Spec.TaskTemplate.ContainerSpec.Image, dryDigest2,
			"a dry run must never mutate the running service")
	})

	t.Run("scan_run_never_mutates_even_when_a_target_is_eligible", func(subT *testing.T) {
		var accepted struct {
			RunID  string `json:"runId"`
			Status string `json:"status"`
		}
		fix.mustPost(
			subT,
			"/api/jobs/image-scan/run",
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
			"scan run must reach a terminal status within %s",
			inventoryWait,
		)

		assert.True(subT, report.DryRun,
			"a scan job's run is always reported as a dry run — it never mutates runtime state")
		assert.Equal(subT, "completed", report.Status)

		// dryRunSvcID (from the previous subtest) is a genuinely eligible target at this point —
		// pushed a newer digest, never refreshed — so proving the scan run leaves it untouched
		// actually exercises "never mutates an eligible target", unlike asserting against svcID,
		// which was already pinned to digest2 by the earlier real run and is no longer eligible.
		var scanTarget *maintenanceRunTargetPayload
		for i := range report.Targets {
			if report.Targets[i].ServiceID == dryRunSvcID {
				scanTarget = &report.Targets[i]

				break
			}
		}
		require.NotNil(
			subT,
			scanTarget,
			"scan report must include the still-eligible dry-run service",
		)
		assert.Equal(subT, "would_refresh", scanTarget.Result,
			"scan must still classify an eligible target as would_refresh, just never apply it")
		assert.Equal(subT, dryDigest2, scanTarget.NewDigest)

		specCli, specErr := dockerclient.NewClientWithOpts(
			dockerclient.WithHost(cluster.Manager.DockerHost),
			dockerclient.WithAPIVersionNegotiation(),
		)
		require.NoError(subT, specErr)
		subT.Cleanup(func() { _ = specCli.Close() })

		svc, _, err := specCli.ServiceInspectWithRaw(
			subT.Context(),
			dryRunSvcID,
			dockerswarm.ServiceInspectOptions{},
		)
		require.NoError(subT, err)
		assert.NotContains(
			subT,
			svc.Spec.TaskTemplate.ContainerSpec.Image,
			dryDigest2,
			"a scan run must never mutate the running service, even though it is eligible for a refresh",
		)
	})

	t.Run("concurrent_trigger_of_the_same_job_is_rejected_and_recorded", func(subT *testing.T) {
		// Deploy enough additional eligible services that the digest-refresh job's background
		// run (concurrency=1, one real dispatch to the agent over the network per service) stays
		// in flight long enough for a second manual trigger fired immediately afterwards to
		// reliably observe the lock still held. The runner discovers targets from the
		// controller's own inventory (DB), not live Docker state, so the filler services must be
		// visible in /api/services — not merely created in Docker — before triggering the first
		// run; otherwise the run can discover only a handful of targets, finish before the second
		// POST lands, and the test flakes with 202 instead of the expected 409.
		const fillerCount = 10

		fillerIDs := make(map[string]bool, fillerCount)
		for i := range fillerCount {
			ref := fmt.Sprintf("%s/test/filler-%d:v1", regAddr, i)
			pushTestImage(subT, ref, fmt.Sprintf("filler=%d\n", i))
			fillerIDs[deploySwarmService(subT, cluster, ref, fmt.Sprintf("v04-filler-%d", i))] = true
		}

		fillersReady := poll(subT, inventoryWait, func() bool {
			var result struct {
				Items []struct {
					ServiceID string `json:"serviceId"`
				} `json:"items"`
			}
			fix.get(subT, "/api/services", &result)

			seen := 0
			for _, item := range result.Items {
				if fillerIDs[item.ServiceID] {
					seen++
				}
			}

			return seen == len(fillerIDs)
		})
		require.True(
			subT,
			fillersReady,
			"all %d filler services must appear in /api/services within %s",
			fillerCount,
			inventoryWait,
		)

		var first struct {
			RunID  string `json:"runId"`
			Status string `json:"status"`
		}
		fix.mustPost(
			subT,
			"/api/jobs/digest-refresh/run",
			map[string]bool{"dryRun": false},
			http.StatusAccepted,
			&first,
		)

		status, body := fix.request(
			subT,
			http.MethodPost,
			"/api/jobs/digest-refresh/run",
			map[string]bool{"dryRun": false},
		)
		require.Equal(
			subT,
			http.StatusConflict,
			status,
			"a second concurrent trigger of the same job must be rejected while the first is in flight",
		)

		var errResp map[string]any
		require.NoError(subT, json.Unmarshal(body, &errResp))
		assert.Equal(subT, "job_locked", errResp["code"])

		// Drain the first run so it doesn't bleed into cleanup / a later run of this suite.
		var firstReport maintenanceRunPayload
		completed := poll(subT, inventoryWait, func() bool {
			st := fix.get(subT, "/api/maintenance/runs/"+first.RunID, &firstReport)
			return st == http.StatusOK && firstReport.Status != "running"
		})
		require.True(
			subT,
			completed,
			"first run must reach a terminal status within %s",
			inventoryWait,
		)

		var skipped struct {
			Items []struct {
				Status string `json:"status"`
			} `json:"items"`
		}
		fix.get(subT, "/api/maintenance/runs?jobName=digest-refresh&status=skipped", &skipped)
		assert.NotEmpty(
			subT,
			skipped.Items,
			"the rejected trigger must still be recorded as a skipped ops_history row, never silently dropped",
		)
	})
}
