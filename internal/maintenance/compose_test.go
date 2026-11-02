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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/consumers/consumerstest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/internal/workloadid"
)

const (
	composeAgentID = "agent-compose"
	// composeNodeID is the node the Compose workload's containers run on.
	composeNodeID  = "node-compose"
	composeProject = "media"
	composeService = "web"
	composeImage   = "nginx:1"
)

// TestRunner_ComposeTargets walks what a scheduled run does with one Compose workload under each
// condition that decides its fate.
//
// Every refusal is a recorded skip with its reason rather than a silent omission: a run that quietly
// passed over half the fleet would look identical to one where everything was already current — and
// the quarantine case is the one the scheduler exists to respect, since it retries on a timer with
// nobody watching.
func TestRunner_ComposeTargets(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// arrange mutates the world before the run.
		arrange    func(t *testing.T, queries *db.Queries)
		capability *composecap.Capability
		session    string
		dryRun     bool
		// composeResult and status are what the agent answers with, for the cases only a terminal
		// state can express.
		composeResult *wire.ComposeRefreshResult
		status        wire.ActionStatus
		wantResult    string
		wantDetail    string
		// wantDispatch is whether the agent should have been asked to do anything at all.
		wantDispatch bool
	}{
		{
			name:         "refreshed",
			capability:   composeCapabilityFixture(true),
			session:      "session-1",
			wantResult:   "updated",
			wantDispatch: true,
		},
		{
			name:       "a dry run never dispatches",
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			dryRun:     true,
			wantResult: "would_refresh",
		},
		{
			// The node's own answer about itself, and the reason it gave, embedded mid-line and so
			// left lower-case: only the workload API capitalises a reason, as a sentence of its own.
			name:       "a project the node cannot refresh",
			capability: composeCapabilityFixture(false),
			session:    "session-1",
			wantResult: "skipped",
			wantDetail: "skipped: the pinned Compose plugin is not usable",
		},
		{
			// A report belonging to a connection that no longer exists is not evidence about now.
			name:       "a report from a replaced connection",
			capability: composeCapabilityFixture(true),
			session:    "session-old",
			wantResult: "skipped",
			wantDetail: "skipped: this node's agent has not reported its Compose capability yet",
		},
		{
			// The agent looked and declined: a refusal is not "already current", and a report that
			// said so would describe a workload that may be arbitrarily stale as up to date.
			name:       "a refresh the node refused",
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			composeResult: &wire.ComposeRefreshResult{
				Version:       wire.ComposeRefreshResultVersion,
				Determination: "refused",
				Refusal:       "instances-not-all-running",
				Detail:        "container abc123 is \"exited\"",
			},
			status:       wire.ActionStatusFailure,
			wantResult:   "skipped",
			wantDetail:   "instances-not-all-running",
			wantDispatch: true,
		},
		{
			name:       "an outcome nobody can account for",
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			composeResult: &wire.ComposeRefreshResult{
				Version:       wire.ComposeRefreshResultVersion,
				Determination: "unknown",
				Cause:         "forced-termination",
				Quarantine:    true,
			},
			status:       wire.ActionStatusPartial,
			wantResult:   "failed",
			wantDetail:   "forced-termination",
			wantDispatch: true,
		},
		{
			// A stopped instance is one `up` would start rather than refresh, which is a deployment.
			// The console blocks it for that reason; the scheduler must not disagree.
			name: "a service with a stopped instance",
			arrange: func(t *testing.T, queries *db.Queries) {
				t.Helper()

				seedComposeInstance(t, queries, "cont-compose-2", "exited", composeImage)
			},
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			wantResult: "skipped",
			wantDetail: "not every instance is running",
		},
		{
			// Mixed images, judged over every container backing the service rather than only the
			// running ones — the same set the console judges it from.
			name: "instances that disagree about their image",
			arrange: func(t *testing.T, queries *db.Queries) {
				t.Helper()

				seedComposeInstance(t, queries, "cont-compose-2", "running", "nginx:2")
			},
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			wantResult: "skipped",
			wantDetail: "different images",
		},
		{
			// Nothing has checked this image yet, so there is no answer about whether its tag moved
			// — and a refresh dispatched on no evidence would be an update nobody asked for.
			name: "a workload no image check has resolved",
			arrange: func(t *testing.T, queries *db.Queries) {
				t.Helper()

				deleteComposeImageCheck(t, queries)
			},
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			wantResult: "skipped",
			wantDetail: "no image check has resolved",
		},
		{
			// Policy, read from the workload's own labels: monitor-only means Runhold reports its
			// state without updating it, and a scheduler that dispatched anyway would be acting
			// against the declaration it is supposed to leave alone.
			name: "a workload the label policy says not to update",
			arrange: func(t *testing.T, queries *db.Queries) {
				t.Helper()

				setComposeLabels(t, queries, `{"runhold.update":"monitor-only"}`)
			},
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			wantResult: "skipped",
			wantDetail: "monitor-only",
		},
		{
			// The whole reason the scheduler consults quarantine: the last outcome was never
			// resolved, so a second `compose up` could run alongside one still in flight.
			name: "a quarantined target",
			arrange: func(t *testing.T, queries *db.Queries) {
				t.Helper()

				quarantineComposeTarget(t, queries)
			},
			capability: composeCapabilityFixture(true),
			session:    "session-1",
			wantResult: "skipped",
			wantDetail: "quarantined",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := newTestQueries(t)
			seedComposeWorkload(t, queries)
			seedComposeCapability(t, queries, testCase.capability, "session-1")

			if testCase.arrange != nil {
				testCase.arrange(t, queries)
			}

			disp := &fakeDispatcher{status: testCase.status, compose: testCase.composeResult}
			runner := composeRunner(t, queries, disp, testCase.session)

			report, err := runner.Run(
				context.Background(),
				maintenance.JobNameDigestRefresh,
				maintenance.RunOptions{
					Trigger: audit.TriggerSchedule, Actor: "scheduler", DryRun: testCase.dryRun,
				},
			)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}

			if len(report.Targets) != 1 {
				t.Fatalf("targets = %+v, want the one Compose workload", report.Targets)
			}

			line := report.Targets[0]

			if line.TargetType != string(audit.TargetComposeService) ||
				line.TargetID != composeWorkloadID() {
				t.Errorf("target = %q/%q, want the Compose workload",
					line.TargetType, line.TargetID)
			}

			if line.Result != testCase.wantResult {
				t.Errorf("result = %q (%s), want %q", line.Result, line.Detail, testCase.wantResult)
			}

			// The node the project's containers run on, whatever the line's outcome.
			if line.Node != composeNodeID {
				t.Errorf("node = %q, want %q", line.Node, composeNodeID)
			}

			if testCase.wantDetail != "" && !strings.Contains(line.Detail, testCase.wantDetail) {
				t.Errorf("detail = %q, want it to mention %q", line.Detail, testCase.wantDetail)
			}

			dispatched := disp.calls > 0
			if dispatched != testCase.wantDispatch {
				t.Errorf("dispatched = %v, want %v", dispatched, testCase.wantDispatch)
			}
		})
	}
}

// TestRunner_ComposeTargetsAreOnlyEvaluatedWhenEnabled: the job acts on the kinds it is configured
// for. A Swarm-only job must not touch a Compose workload, and a Compose-only one must not evaluate
// services — that is what makes a single-kind deployment a supported configuration rather than one
// that quietly does the other kind's work.
func TestRunner_ComposeTargetsAreOnlyEvaluatedWhenEnabled(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name    string
		swarm   bool
		compose bool
		want    []string
	}{
		{name: "swarm only", swarm: true, want: []string{"svc-1"}},
		{name: "compose only", compose: true, want: []string{composeWorkloadID()}},
		{
			name: "both kinds", swarm: true, compose: true,
			want: []string{"svc-1", composeWorkloadID()},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := newTestQueries(t)
			insertTestService(t, queries, "svc-1", "agent-1", nil)
			seedComposeWorkload(t, queries)
			seedComposeCapability(t, queries, composeCapabilityFixture(true), "session-1")

			runner := maintenance.NewRunner(
				queries,
				maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
				nil,
				noopAuditor{},
				nil,
				maintenance.NewLockManager(),
				composeJobs(t, testCase.swarm, testCase.compose),
			)
			runner.SetComposeInputs(
				nil,
				&consumerstest.FakeSessions{
					Current: map[string]string{composeAgentID: "session-1"},
				},
			)

			report, err := runner.Run(
				context.Background(),
				maintenance.JobNameDigestRefresh,
				maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
			)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}

			seen := make([]string, 0, len(report.Targets))
			for _, line := range report.Targets {
				seen = append(seen, line.TargetID)
			}

			if len(seen) != len(testCase.want) {
				t.Fatalf("targets = %v, want %v", seen, testCase.want)
			}

			for _, wanted := range testCase.want {
				if !containsString(seen, wanted) {
					t.Errorf("targets = %v, want it to include %q", seen, wanted)
				}
			}
		})
	}
}

// TestRunner_ComposeTargetSelector: the label filters this job kind accepts are the operator's way
// of scoping a run, and a target the selector excludes is not evaluated at all — it is not this
// job's business, which is different from being skipped by it.
func TestRunner_ComposeTargetSelector(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name     string
		include  map[string]string
		exclude  map[string]string
		selected bool
	}{
		{name: "no selector matches everything", selected: true},
		{name: "an include the workload carries", include: map[string]string{"tier": "web"}, selected: true},
		{name: "an include it does not", include: map[string]string{"tier": "db"}},
		{name: "an exclude it carries", exclude: map[string]string{"tier": "web"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := newTestQueries(t)
			seedComposeWorkload(t, queries)
			seedComposeCapability(t, queries, composeCapabilityFixture(true), "session-1")

			jobs := composeJobs(t, false, true)
			for idx := range jobs {
				if jobs[idx].Type == maintenance.JobTypeDigestRefresh {
					jobs[idx].Targets.ComposeContainers.IncludeLabels = testCase.include
					jobs[idx].Targets.ComposeContainers.ExcludeLabels = testCase.exclude
				}
			}

			runner := maintenance.NewRunner(
				queries,
				maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
				nil,
				noopAuditor{},
				nil,
				maintenance.NewLockManager(),
				jobs,
			)
			runner.SetComposeInputs(
				fakeDefaults{},
				&consumerstest.FakeSessions{
					Current: map[string]string{composeAgentID: "session-1"},
				},
			)

			report, err := runner.Run(
				context.Background(),
				maintenance.JobNameDigestRefresh,
				maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
			)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}

			selected := len(report.Targets) == 1
			if selected != testCase.selected {
				t.Errorf("targets = %+v, want selected = %v", report.Targets, testCase.selected)
			}
		})
	}
}

func containsString(values []string, wanted string) bool {
	return slices.Contains(values, wanted)
}

// composeRunner is a runner wired for Compose targets only, so a test's assertions are about the
// Compose half rather than about a Swarm service that happens to be seeded beside it.
func composeRunner(
	t *testing.T,
	queries *db.Queries,
	disp *fakeDispatcher,
	session string,
) *maintenance.Runner {
	t.Helper()

	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, disp, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		composeJobs(t, false, true),
	)

	runner.SetComposeInputs(
		fakeDefaults{},
		&consumerstest.FakeSessions{Current: map[string]string{composeAgentID: session}},
	)

	return runner
}

func composeJobs(t *testing.T, swarm, compose bool) []maintenance.JobDefinition {
	t.Helper()

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 1,
			Targets: config.TargetsConfig{
				SwarmServices:     config.TargetSelectorConfig{Enabled: swarm},
				ComposeContainers: config.TargetSelectorConfig{Enabled: compose},
			},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	return jobs
}

// seedComposeWorkload puts one running Compose instance on one agent, with the image check that
// says its tag now resolves to something newer.
func seedComposeWorkload(t *testing.T, queries *db.Queries) {
	t.Helper()

	ctx := context.Background()

	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       composeAgentID,
		TokenHash:     tokenHash,
		Hostname:      composeAgentID + ".local",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.UpdateAgentStatus(
		ctx, db.UpdateAgentStatusParams{AgentID: composeAgentID, Status: "online"})
	if err != nil {
		t.Fatalf("set agent online: %v", err)
	}

	err = queries.SetAgentProtocolVersion(
		ctx,
		composeAgentID,
		wire.ProtocolVersionComposeCapability,
	)
	if err != nil {
		t.Fatalf("set protocol version: %v", err)
	}

	insertTestNode(t, queries, composeNodeID, "", "")

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID:    "cont-compose-1",
		AgentID:        sql.NullString{String: composeAgentID, Valid: true},
		NodeID:         sql.NullString{String: composeNodeID, Valid: true},
		Name:           "media-web-1",
		ImageRef:       composeImage,
		ImageDigest:    sql.NullString{String: "nginx@sha256:old", Valid: true},
		Status:         "running",
		ComposeProject: sql.NullString{String: composeProject, Valid: true},
		ComposeService: sql.NullString{String: composeService, Valid: true},
		PlatformOS:     sql.NullString{String: "linux", Valid: true},
		PlatformArch:   sql.NullString{String: "amd64", Valid: true},
		Labels:         sql.NullString{String: `{"tier":"web"}`, Valid: true},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed compose container: %v", err)
	}

	// The check that makes this workload a candidate at all: the tag resolves to a digest other
	// than the one running, and it resolved without a credential.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      composeImage,
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:new", Valid: true},
		LastCheckAt:   time.Now().UTC().Unix(),
		LastSuccessAt: sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
		Anonymous:     true,
	})
	if err != nil {
		t.Fatalf("seed image check: %v", err)
	}
}

// deleteComposeImageCheck removes the check that made the workload a candidate, leaving the state
// an image nothing has ever resolved is in.
func deleteComposeImageCheck(t *testing.T, queries *db.Queries) {
	t.Helper()

	err := queries.DeleteImageCheck(context.Background(), composeImage, "linux/amd64")
	if err != nil {
		t.Fatalf("delete image check: %v", err)
	}
}

// setComposeLabels replaces the seeded instance's labels.
func setComposeLabels(t *testing.T, queries *db.Queries, raw string) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    "cont-compose-1",
		AgentID:        sql.NullString{String: composeAgentID, Valid: true},
		NodeID:         sql.NullString{String: composeNodeID, Valid: true},
		Name:           "media-web-1",
		ImageRef:       composeImage,
		ImageDigest:    sql.NullString{String: "nginx@sha256:old", Valid: true},
		Status:         "running",
		ComposeProject: sql.NullString{String: composeProject, Valid: true},
		ComposeService: sql.NullString{String: composeService, Valid: true},
		PlatformOS:     sql.NullString{String: "linux", Valid: true},
		PlatformArch:   sql.NullString{String: "amd64", Valid: true},
		Labels:         sql.NullString{String: raw, Valid: true},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("set compose labels: %v", err)
	}
}

// seedComposeInstance adds another container to the seeded Compose service.
func seedComposeInstance(t *testing.T, queries *db.Queries, id, status, imageRef string) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    id,
		AgentID:        sql.NullString{String: composeAgentID, Valid: true},
		NodeID:         sql.NullString{String: composeNodeID, Valid: true},
		Name:           "media-web-2",
		ImageRef:       imageRef,
		ImageDigest:    sql.NullString{String: "nginx@sha256:old", Valid: true},
		Status:         status,
		ComposeProject: sql.NullString{String: composeProject, Valid: true},
		ComposeService: sql.NullString{String: composeService, Valid: true},
		PlatformOS:     sql.NullString{String: "linux", Valid: true},
		PlatformArch:   sql.NullString{String: "amd64", Valid: true},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed compose instance %q: %v", id, err)
	}
}

// seedComposeCapability stores a capability report the way the hub stores one.
func seedComposeCapability(
	t *testing.T,
	queries *db.Queries,
	capability *composecap.Capability,
	session string,
) {
	t.Helper()

	if capability == nil {
		return
	}

	encoded, err := json.Marshal(capability)
	if err != nil {
		t.Fatalf("encode capability: %v", err)
	}

	err = queries.UpdateAgentComposeCapability(
		context.Background(),
		&db.UpdateAgentComposeCapabilityParams{
			AgentID:        composeAgentID,
			SessionID:      session,
			CapabilityJSON: string(encoded),
			ReportedAt:     time.Now().UTC(),
		},
	)
	if err != nil {
		t.Fatalf("store capability: %v", err)
	}
}

func composeCapabilityFixture(eligible bool) *composecap.Capability {
	project := composecap.Project{ProjectName: composeProject, RefreshEligible: eligible}
	if !eligible {
		project.Reason = "the pinned Compose plugin is not usable"
	}

	return &composecap.Capability{
		CapabilityComplete:  true,
		CredentialsComplete: true,
		Projects:            []composecap.Project{project},
	}
}

func quarantineComposeTarget(t *testing.T, queries *db.Queries) {
	t.Helper()

	ctx := context.Background()

	// Written the only way a quarantine is ever written: as the settlement of an action whose
	// outcome was never resolved. The intent has to exist first, because settling is what claims it.
	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-compose-quarantine",
		Trigger:     string(audit.TriggerSchedule),
		Actor:       "scheduler",
		TargetType:  string(audit.TargetComposeService),
		TargetID:    composeWorkloadID(),
		Action:      string(wire.ActionComposeDigestRefresh),
		StartedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("acquire intent: %v", err)
	}

	_, err = queries.SettleAction(ctx, &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID: "op-compose-quarantine",
			Trigger:     string(audit.TriggerSchedule),
			Actor:       "scheduler",
			TargetType:  string(audit.TargetComposeService),
			TargetID:    composeWorkloadID(),
			Action:      string(wire.ActionComposeDigestRefresh),
			Result:      string(audit.ResultIndeterminate),
			StartedAt:   time.Now().UTC(),
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  string(audit.TargetComposeService),
			TargetID:    composeWorkloadID(),
			OperationID: "op-compose-quarantine",
			Reason:      "outcome indeterminate",
			CreatedAt:   time.Now().UTC(),
		},
	})
	if err != nil {
		t.Fatalf("quarantine target: %v", err)
	}
}

func composeWorkloadID() string {
	return workloadid.Compose(composeAgentID, composeProject, composeService)
}

// fakeDefaults is the label policy with nothing configured, which is what a controller with no
// overrides runs with.
type fakeDefaults struct{}

func (fakeDefaults) Defaults() labels.Defaults { return labels.Defaults{} }
