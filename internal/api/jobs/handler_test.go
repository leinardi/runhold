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

package jobs_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/api/apitest"
	apiJobs "github.com/leinardi/runhold/internal/api/jobs"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/auth/rbac"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/maintenance"
)

type fakeRunner struct {
	jobs        []maintenance.JobDefinition
	runReport   maintenance.RunReport
	runErr      error
	asyncReport maintenance.RunReport
	asyncErr    error
	targetNodes map[string]maintenance.JobTargets
	targetsErr  error
}

func (f *fakeRunner) Jobs() []maintenance.JobDefinition { return f.jobs }

func (f *fakeRunner) ResolveJobTargets(
	_ context.Context,
) (map[string]maintenance.JobTargets, error) {
	return f.targetNodes, f.targetsErr
}

func (f *fakeRunner) Run(
	_ context.Context,
	_ string,
	_ maintenance.RunOptions,
) (maintenance.RunReport, error) {
	return f.runReport, f.runErr
}

func (f *fakeRunner) RunAsync(
	_ context.Context,
	_ string,
	_ maintenance.RunOptions,
) (maintenance.RunReport, error) {
	return f.asyncReport, f.asyncErr
}

type fakeScheduler struct {
	next map[string]time.Time
}

func (f *fakeScheduler) NextRun(jobName string) (time.Time, bool) {
	t, ok := f.next[jobName]

	return t, ok
}

func insertOpsRun(t *testing.T, queries *db.Queries, params *db.InsertOpsRunParams) {
	t.Helper()

	err := queries.InsertOpsRun(context.Background(), params)
	require.NoError(t, err)
}

func TestList_ReturnsJobsWithNextRunAndLastRun(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	started := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	insertOpsRun(t, queries, &db.InsertOpsRunParams{
		RunID: "run-1", JobName: "digest-refresh", JobType: "digest_refresh",
		Trigger: "schedule", Actor: "scheduler", Status: "running", StartedAt: started,
	})

	err := queries.FinishOpsRun(context.Background(), &db.FinishOpsRunParams{
		RunID: "run-1", Status: "completed", EndedAt: started.Add(time.Second),
		SummaryJSON: `{"scanned":1,"updated":1,"skipped":0,"failed":0}`,
		DetailJSON:  `[]`,
	})
	require.NoError(t, err)

	next := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	rnr := &fakeRunner{jobs: []maintenance.JobDefinition{
		{
			Name:     "digest-refresh",
			Type:     maintenance.JobTypeDigestRefresh,
			Enabled:  true,
			Schedule: "0 4 * * *",
			Source:   "file",
		},
		{
			Name:     "image-scan",
			Type:     maintenance.JobTypeScan,
			Enabled:  false,
			Schedule: "30 8 * * *",
			Source:   "file",
		},
	}}
	sched := &fakeScheduler{next: map[string]time.Time{"digest-refresh": next}}

	hdl := apiJobs.New(rnr, sched, queries)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/jobs", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			Name    string  `json:"name"`
			Enabled bool    `json:"enabled"`
			NextRun *string `json:"nextRun"`
			LastRun *struct {
				RunID  string `json:"runId"`
				Status string `json:"status"`
			} `json:"lastRun"`
		} `json:"items"`
		Total int `json:"total"`
	}](t, rec)
	require.Equal(t, 2, body.Total)
	require.Len(t, body.Items, 2)

	digest := body.Items[0]
	assert.Equal(t, "digest-refresh", digest.Name)
	require.NotNil(t, digest.NextRun)
	assert.Equal(t, next.Format(time.RFC3339), *digest.NextRun)
	require.NotNil(t, digest.LastRun)
	assert.Equal(t, "run-1", digest.LastRun.RunID)
	assert.Equal(t, "completed", digest.LastRun.Status)

	scan := body.Items[1]
	assert.Equal(t, "image-scan", scan.Name)
	assert.Nil(t, scan.NextRun)
	assert.Nil(t, scan.LastRun)
}

func TestList_ReturnsTargetNodesPerJob(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	rnr := &fakeRunner{
		jobs: []maintenance.JobDefinition{
			{
				Name:     "digest-refresh",
				Type:     maintenance.JobTypeDigestRefresh,
				Enabled:  true,
				Schedule: "0 4 * * *",
				Source:   "file",
			},
			{
				Name:     "image-scan",
				Type:     maintenance.JobTypeScan,
				Enabled:  true,
				Schedule: "30 8 * * *",
				Source:   "file",
			},
			{
				Name:     "prune",
				Type:     maintenance.JobTypePrune,
				Enabled:  true,
				Schedule: "30 4 * * 0",
				Source:   "file",
			},
		},
		targetNodes: map[string]maintenance.JobTargets{
			"digest-refresh": {
				Nodes: []maintenance.JobTargetNode{
					{NodeID: "node-1", Hostname: "node-1.local", AgentState: "online"},
				},
			},
			"image-scan": {Nodes: []maintenance.JobTargetNode{}},
			"prune": {
				Nodes: []maintenance.JobTargetNode{
					{NodeID: "node-2", Hostname: "node-2.local", AgentState: "offline"},
				},
			},
		},
	}
	sched := &fakeScheduler{}

	hdl := apiJobs.New(rnr, sched, queries)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/jobs", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			Name        string `json:"name"`
			TargetNodes []struct {
				NodeID     string `json:"nodeId"`
				Hostname   string `json:"hostname"`
				AgentState string `json:"agentState"`
			} `json:"targetNodes"`
		} `json:"items"`
	}](t, rec)
	require.Len(t, body.Items, 3)

	byName := make(map[string]int, len(body.Items))
	for idx, item := range body.Items {
		byName[item.Name] = idx
	}

	digest := body.Items[byName["digest-refresh"]]
	require.Len(t, digest.TargetNodes, 1)
	assert.Equal(t, "node-1", digest.TargetNodes[0].NodeID)
	assert.Equal(t, "online", digest.TargetNodes[0].AgentState)

	scan := body.Items[byName["image-scan"]]
	assert.Empty(t, scan.TargetNodes)

	prune := body.Items[byName["prune"]]
	require.Len(t, prune.TargetNodes, 1)
	assert.Equal(t, "node-2", prune.TargetNodes[0].NodeID)
	assert.Equal(t, "offline", prune.TargetNodes[0].AgentState)
}

// The job page states what each job acts on and where it is configured: the config key, never the
// config file's path, which would tell every viewer where the controller keeps its configuration.
func TestList_ReturnsScopeConfigKeyAndWorkloadCount(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Schedule: "0 2 * * *",
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{
					Enabled:       true,
					IncludeLabels: map[string]string{"runhold.scope": "core"},
				},
			},
			Notify: config.DigestRefreshNotifyConfig{OnFailure: true},
		},
		ImageScan: config.ImageScanJobConfig{Schedule: "30 8 * * *"},
		Prune: config.PruneJobConfig{
			Schedule: "30 4 * * 0",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		},
	})
	require.NoError(t, err)

	workloads := 42
	rnr := &fakeRunner{
		jobs: jobs,
		targetNodes: map[string]maintenance.JobTargets{
			maintenance.JobNameDigestRefresh: {
				Nodes:         []maintenance.JobTargetNode{},
				WorkloadCount: &workloads,
			},
		},
	}

	rec := httptest.NewRecorder()
	apiJobs.New(rnr, &fakeScheduler{}, queries).List(
		rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/jobs", http.NoBody))

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []map[string]any `json:"items"`
	}](t, rec)

	byName := make(map[string]map[string]any, len(body.Items))
	for _, item := range body.Items {
		name, isString := item["name"].(string)
		require.True(t, isString, "name = %v", item["name"])

		byName[name] = item
	}

	digest := byName[maintenance.JobNameDigestRefresh]
	assert.Equal(t, "maintenance.digest_refresh", digest["configKey"])
	assert.Equal(t, true, digest["notifyOnFailure"])
	assert.InDelta(t, 42, digest["workloadCount"], 0)
	assert.Equal(t, map[string]any{
		"swarmServices": map[string]any{
			"includeLabels": map[string]any{"runhold.scope": "core"},
			"excludeLabels": map[string]any{},
		},
	}, digest["scope"])

	scan := byName[maintenance.JobNameImageScan]
	assert.Equal(t, "maintenance.image_scan", scan["configKey"])
	assert.Equal(t, map[string]any{}, scan["scope"])
	assert.NotContains(t, scan, "workloadCount")

	prune := byName[maintenance.JobNamePrune]
	assert.Equal(t, "maintenance.prune", prune["configKey"])
	assert.Equal(t, map[string]any{
		"nodes": map[string]any{
			"all":           true,
			"nodeIds":       []any{},
			"includeLabels": map[string]any{},
			"excludeLabels": map[string]any{},
		},
	}, prune["scope"])
}

func TestList_ReturnsPrunePolicyOnlyForThePruneJob(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	rnr := &fakeRunner{jobs: []maintenance.JobDefinition{
		{
			Name:     "digest-refresh",
			Type:     maintenance.JobTypeDigestRefresh,
			Enabled:  true,
			Schedule: "0 4 * * *",
			Source:   "file",
		},
		{
			Name:     "prune",
			Type:     maintenance.JobTypePrune,
			Enabled:  true,
			Schedule: "30 4 * * 0",
			Source:   "file",
			PrunePolicy: config.PrunePolicyConfig{
				Until:      168 * time.Hour,
				Containers: true,
				Networks:   true,
				Images:     true,
				BuildCache: true,
			},
		},
	}}
	sched := &fakeScheduler{}

	hdl := apiJobs.New(rnr, sched, queries)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/jobs", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			Name        string `json:"name"`
			PrunePolicy *struct {
				Until      string `json:"until"`
				Containers bool   `json:"containers"`
				Volumes    bool   `json:"volumes"`
			} `json:"prunePolicy"`
		} `json:"items"`
	}](t, rec)
	require.Len(t, body.Items, 2)

	assert.Nil(t, body.Items[0].PrunePolicy, "digest-refresh must not echo a prune policy")

	prune := body.Items[1]
	require.NotNil(t, prune.PrunePolicy, "the prune job must always echo its configured policy")
	assert.Equal(t, "168h0m0s", prune.PrunePolicy.Until)
	assert.True(t, prune.PrunePolicy.Containers)
	assert.False(t, prune.PrunePolicy.Volumes)
}

func TestRun_DryRun_Returns200WithReport(t *testing.T) {
	t.Parallel()

	started := time.Now().UTC().Truncate(time.Second)
	rnr := &fakeRunner{runReport: maintenance.RunReport{
		RunID:   "dry-1",
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Trigger: audit.TriggerManual,
		Actor:   "unknown",
		Status:  "completed",
		DryRun:  true,
		Started: started,
		Ended:   started.Add(time.Second),
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 0, Skipped: 1},
		Targets: []maintenance.TargetResult{
			{ServiceID: "svc-1", Service: "svc", Image: "nginx:1", Result: "would_refresh"},
		},
	}}

	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/api/jobs/digest-refresh/run",
		strings.NewReader(`{"dryRun":true}`),
	)
	req = apitest.WithChiParam(req, "jobName", "digest-refresh")
	rec := httptest.NewRecorder()

	hdl.Run(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		RunID   string                     `json:"runId"`
		DryRun  bool                       `json:"dryRun"`
		Targets []maintenance.TargetResult `json:"targets"`
	}](t, rec)
	assert.Equal(t, "dry-1", body.RunID)
	assert.True(t, body.DryRun)
	require.Len(t, body.Targets, 1)
	assert.Equal(t, "would_refresh", body.Targets[0].Result)
}

// TestRun_DryRun_ChunkedBody_StillHonored guards against gating body decoding on
// req.ContentLength: chunked requests report ContentLength == -1, so a naive ">0" check would
// silently ignore {"dryRun":true} and fall through to a real async run instead.
func TestRun_DryRun_ChunkedBody_StillHonored(t *testing.T) {
	t.Parallel()

	rnr := &fakeRunner{runReport: maintenance.RunReport{
		RunID: "dry-chunked", JobName: "digest-refresh", Status: "completed", DryRun: true,
	}}

	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/api/jobs/digest-refresh/run",
		strings.NewReader(`{"dryRun":true}`),
	)
	req.ContentLength = -1 // simulate Transfer-Encoding: chunked
	req = apitest.WithChiParam(req, "jobName", "digest-refresh")
	rec := httptest.NewRecorder()

	hdl.Run(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		RunID string `json:"runId"`
	}](t, rec)
	assert.Equal(t, "dry-chunked", body.RunID)
}

func TestRun_Real_Returns202(t *testing.T) {
	t.Parallel()

	rnr := &fakeRunner{asyncReport: maintenance.RunReport{
		RunID: "async-1", JobName: "digest-refresh", Status: "running",
	}}

	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/api/jobs/digest-refresh/run", http.NoBody,
	)
	req = apitest.WithChiParam(req, "jobName", "digest-refresh")
	rec := httptest.NewRecorder()

	hdl.Run(rec, req)

	apitest.RequireStatus(t, rec, http.StatusAccepted)

	body := apitest.Decode[struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}](t, rec)
	assert.Equal(t, "async-1", body.RunID)
	assert.Equal(t, "running", body.Status)
}

func TestRun_UnknownJob_Returns404(t *testing.T) {
	t.Parallel()

	rnr := &fakeRunner{asyncErr: fmt.Errorf("%w: %q", maintenance.ErrUnknownJob, "nope")}
	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/api/jobs/nope/run",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "jobName", "nope")
	rec := httptest.NewRecorder()

	hdl.Run(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestRun_Locked_Returns409(t *testing.T) {
	t.Parallel()

	rnr := &fakeRunner{asyncErr: maintenance.ErrJobLocked}
	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/api/jobs/digest-refresh/run", http.NoBody,
	)
	req = apitest.WithChiParam(req, "jobName", "digest-refresh")
	rec := httptest.NewRecorder()

	hdl.Run(rec, req)

	assert.Equal(t, http.StatusConflict, rec.Code)
}

// TestRun_ViewerRole_Returns403 guards the RBAC placement documented in security.md §5.3
// (trigger jobs = admin only): POST /api/jobs/{jobName}/run sits behind server.go's admin
// subrouter, which chains rbac.RequireRole(identity.RoleAdmin) in front of the handler exactly
// like every other mutating route — this wires that same middleware directly in front of
// hdl.Run so a viewer identity is rejected before the handler ever runs.
func TestRun_ViewerRole_Returns403(t *testing.T) {
	t.Parallel()

	rnr := &fakeRunner{asyncReport: maintenance.RunReport{
		RunID: "async-1", JobName: "digest-refresh", Status: "running",
	}}
	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	protected := rbac.RequireRole(identity.RoleAdmin)(http.HandlerFunc(hdl.Run))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/api/jobs/digest-refresh/run", http.NoBody,
	)
	req = apitest.WithChiParam(req, "jobName", "digest-refresh")
	req = req.WithContext(identity.NewContext(req.Context(), identity.Identity{
		Actor: "viewer-1", Role: identity.RoleViewer, Source: "local_admin",
	}))
	rec := httptest.NewRecorder()

	protected.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusForbidden, rec.Code)
}

// TestRun_AdminRole_PassesRBACAndReaches202 is the positive counterpart to
// TestRun_ViewerRole_Returns403 — it proves the same middleware chain does not block an admin.
func TestRun_AdminRole_PassesRBACAndReaches202(t *testing.T) {
	t.Parallel()

	rnr := &fakeRunner{asyncReport: maintenance.RunReport{
		RunID: "async-1", JobName: "digest-refresh", Status: "running",
	}}
	hdl := apiJobs.New(rnr, &fakeScheduler{}, dbtest.Queries(t))

	protected := rbac.RequireRole(identity.RoleAdmin)(http.HandlerFunc(hdl.Run))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, "/api/jobs/digest-refresh/run", http.NoBody,
	)
	req = apitest.WithChiParam(req, "jobName", "digest-refresh")
	req = req.WithContext(identity.NewContext(req.Context(), identity.Identity{
		Actor: "admin-1", Role: identity.RoleAdmin, Source: "local_admin",
	}))
	rec := httptest.NewRecorder()

	protected.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusAccepted, rec.Code)
}

func TestListRuns_FiltersAndPaginates(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	base := time.Now().UTC().Truncate(time.Second)
	insertOpsRun(t, queries, &db.InsertOpsRunParams{
		RunID: "run-a", JobName: "digest-refresh", JobType: "digest_refresh",
		Trigger: "schedule", Actor: "scheduler", Status: "completed", StartedAt: base,
	})
	insertOpsRun(t, queries, &db.InsertOpsRunParams{
		RunID:     "run-b",
		JobName:   "image-scan",
		JobType:   "scan",
		Trigger:   "schedule",
		Actor:     "scheduler",
		Status:    "completed",
		StartedAt: base.Add(time.Second),
	})

	hdl := apiJobs.New(&fakeRunner{}, &fakeScheduler{}, queries)

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodGet, "/api/maintenance/runs?jobType=scan", http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.ListRuns(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			RunID string `json:"runId"`
		} `json:"items"`
		Total int64 `json:"total"`
	}](t, rec)
	require.EqualValues(t, 1, body.Total)
	require.Len(t, body.Items, 1)
	assert.Equal(t, "run-b", body.Items[0].RunID)
}

func TestGetRun_ReturnsFullReportWithTargets(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	started := time.Now().UTC().Truncate(time.Second)
	insertOpsRun(t, queries, &db.InsertOpsRunParams{
		RunID: "run-full", JobName: "digest-refresh", JobType: "digest_refresh",
		Trigger: "manual", Actor: "roberto", Status: "running", StartedAt: started,
	})

	err := queries.FinishOpsRun(context.Background(), &db.FinishOpsRunParams{
		RunID:       "run-full",
		Status:      "completed",
		EndedAt:     started.Add(time.Second),
		SummaryJSON: `{"scanned":1,"updated":1,"skipped":0,"failed":0}`,
		DetailJSON:  `[{"serviceId":"svc-1","service":"svc","image":"nginx:1","result":"updated","durationMs":10}]`,
	})
	require.NoError(t, err)

	hdl := apiJobs.New(&fakeRunner{}, &fakeScheduler{}, queries)

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodGet, "/api/maintenance/runs/run-full", http.NoBody,
	)
	req = apitest.WithChiParam(req, "runId", "run-full")
	rec := httptest.NewRecorder()

	hdl.GetRun(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		RunID   string                     `json:"runId"`
		Targets []maintenance.TargetResult `json:"targets"`
	}](t, rec)
	assert.Equal(t, "run-full", body.RunID)
	require.Len(t, body.Targets, 1)
	assert.Equal(t, "svc-1", body.Targets[0].ServiceID)

	// The stored JSON is what a pre-v0.6 controller wrote: a service ID and nothing generic. Run
	// reports are served by decoding that JSON rather than recomputing it, so the identity has to
	// be recovered on read or every historical report would serve an empty target type.
	assert.Equal(t, "service", body.Targets[0].TargetType)
	assert.Equal(t, "svc-1", body.Targets[0].TargetID)
	assert.Equal(t, "svc", body.Targets[0].TargetName)
}

// TestGetRun_BackfillsTargetIdentityByJobType: a prune line has always carried a node in the
// legacy pair, so recovering it as a service would file a node's prune under a workload that does
// not exist.
func TestGetRun_BackfillsTargetIdentityByJobType(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	started := time.Now().UTC().Truncate(time.Second)
	insertOpsRun(t, queries, &db.InsertOpsRunParams{
		RunID: "run-prune", JobName: "prune", JobType: "prune",
		Trigger: "schedule", Actor: "scheduler", Status: "running", StartedAt: started,
	})

	err := queries.FinishOpsRun(context.Background(), &db.FinishOpsRunParams{
		RunID:       "run-prune",
		Status:      "completed",
		EndedAt:     started.Add(time.Second),
		SummaryJSON: `{"scanned":1,"updated":0,"skipped":1,"failed":0}`,
		DetailJSON: `[{"serviceId":"node-1","service":"castor","node":"node-1","image":"",` +
			`"result":"skipped","durationMs":10},` +
			`{"result":"skipped","detail":"another run holds the lock","durationMs":0}]`,
	})
	require.NoError(t, err)

	hdl := apiJobs.New(&fakeRunner{}, &fakeScheduler{}, queries)

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodGet, "/api/maintenance/runs/run-prune", http.NoBody,
	)
	req = apitest.WithChiParam(req, "runId", "run-prune")
	rec := httptest.NewRecorder()

	hdl.GetRun(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Targets []maintenance.TargetResult `json:"targets"`
	}](t, rec)
	require.Len(t, body.Targets, 2)

	assert.Equal(t, "node", body.Targets[0].TargetType)
	assert.Equal(t, "node-1", body.Targets[0].TargetID)
	assert.Equal(t, "castor", body.Targets[0].TargetName)

	// The run-level skip line has no target at all: the run was refused before one was resolved,
	// and inventing an identity for it would name an object nothing touched.
	assert.Empty(t, body.Targets[1].TargetType)
	assert.Empty(t, body.Targets[1].TargetID)
}

func TestGetRun_NotFound_Returns404(t *testing.T) {
	t.Parallel()

	hdl := apiJobs.New(&fakeRunner{}, &fakeScheduler{}, dbtest.Queries(t))

	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodGet, "/api/maintenance/runs/does-not-exist", http.NoBody,
	)
	req = apitest.WithChiParam(req, "runId", "does-not-exist")
	rec := httptest.NewRecorder()

	hdl.GetRun(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}
