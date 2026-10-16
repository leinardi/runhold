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
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/consumers/consumerstest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/transport/wire"
)

var errRegistryDown = errors.New("registry unavailable")

// landedDigest (composeoutcome_test.go) is A: what the agent observed running after the refresh.
// movedDigest is B: what the registry resolves when the tag moved again after the pull.
var movedDigest = "sha256:" + strings.Repeat("b", 64)

// scriptedRegistry answers every resolution with one digest, or one error, and counts the calls.
type scriptedRegistry struct {
	mu     sync.Mutex
	digest string
	err    error
	calls  int
}

func (reg *scriptedRegistry) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	_ registry.Platform,
) (registry.RemoteDigest, error) {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	reg.calls++

	if reg.err != nil {
		return registry.RemoteDigest{}, reg.err
	}

	return registry.RemoteDigest{Digest: reg.digest}, nil
}

func (reg *scriptedRegistry) callCount() int {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	return reg.calls
}

// settleWorld is the seeded Compose workload and a refresher whose checks go through the real engine
// against a scripted registry, so the re-check persists exactly what production would.
func settleWorld(t *testing.T, reg *scriptedRegistry) (*db.Queries, *maintenance.Refresher) {
	t.Helper()

	queries, refresher, _ := settleWorldWithBus(t, reg)

	return queries, refresher
}

func settleWorldWithBus(
	t *testing.T,
	reg *scriptedRegistry,
) (*db.Queries, *maintenance.Refresher, *eventbus.Bus) {
	t.Helper()

	queries := newTestQueries(t)
	seedComposeWorkload(t, queries)

	bus := eventbus.New()
	engine := imagecheck.New(queries, reg, bus, labels.Defaults{})

	return queries, maintenance.NewRefresher(queries, engine, &fakeDispatcher{}, nil), bus
}

func composeInstance(t *testing.T, queries *db.Queries) *db.Container {
	t.Helper()

	cont, err := queries.GetContainerByID(context.Background(), "cont-compose-1")
	if err != nil {
		t.Fatalf("get compose instance: %v", err)
	}

	return cont
}

// refreshedResult is the agent's answer to a refresh it ran and observed, reporting digest as the
// running one — in the repo-digest form a Compose agent reads from RepoDigests.
func refreshedResult(digest string) wire.ActionResultPayload {
	reported := ""
	if digest != "" {
		reported = "nginx@" + digest
	}

	return wire.ActionResultPayload{
		OperationID: "op-settle",
		Status:      wire.ActionStatusSuccess,
		ComposeRefresh: &wire.ComposeRefreshResult{
			Version:       wire.ComposeRefreshResultVersion,
			Determination: string(composecli.DeterminationRefreshed),
			Digest:        reported,
			Instances: []wire.ComposeInstanceResult{
				{Number: 1, Refreshed: true, Settled: true},
			},
		},
	}
}

func settle(
	t *testing.T,
	queries *db.Queries,
	refresher *maintenance.Refresher,
	result wire.ActionResultPayload,
) {
	t.Helper()

	err := refresher.SettleComposeRefresh(context.Background(), &maintenance.ComposeSettlement{
		Record: maintenance.DispatchRecord{
			Target: maintenance.TargetRef{
				Type: audit.TargetComposeService,
				ID:   composeWorkloadID(),
				Name: composeProject + "/" + composeService,
			},
			ImageRef:  composeImage,
			OldDigest: "nginx@sha256:old",
			Actor:     "roberto",
			StartedAt: time.Now().UTC(),
			Result:    result,
		},
		Instance: composeInstance(t, queries),
	})
	if err != nil {
		t.Fatalf("SettleComposeRefresh: %v", err)
	}
}

func onlyHistoryRow(t *testing.T, queries *db.Queries) db.ImageUpdateHistory {
	t.Helper()

	runs, err := queries.ListImageUpdateRunsByTarget(
		context.Background(), string(audit.TargetComposeService), composeWorkloadID())
	if err != nil {
		t.Fatalf("list history: %v", err)
	}

	if len(runs) != 1 {
		t.Fatalf("history rows = %d, want 1", len(runs))
	}

	return runs[0]
}

func storedCheck(t *testing.T, queries *db.Queries) db.ImageCheck {
	t.Helper()

	rows, err := queries.ListImageChecksForRef(context.Background(), composeImage)
	if err != nil {
		t.Fatalf("list image checks: %v", err)
	}

	if len(rows) != 1 {
		t.Fatalf("image check rows = %+v, want 1", rows)
	}

	return rows[0]
}

// displayedState is the workload's state as every surface derives it at read time: the container
// inventory currently holds, against the latest check.
func displayedState(t *testing.T, queries *db.Queries) string {
	t.Helper()

	target := checkmodel.TargetFromContainer(composeInstance(t, queries))
	check := storedCheck(t, queries)

	state, _, _ := imagestate.DeriveForTarget(&target, &check, nil, labels.Defaults{})

	return state
}

// replaceInventory is the agent's next inventory: the replacement container, running digest.
func replaceInventory(t *testing.T, queries *db.Queries, digest string) {
	t.Helper()

	cont := composeInstance(t, queries)

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    cont.ContainerID,
		AgentID:        cont.AgentID,
		Name:           cont.Name,
		ImageRef:       cont.ImageRef,
		ImageDigest:    sql.NullString{String: "nginx@" + digest, Valid: true},
		Status:         "running",
		ComposeProject: cont.ComposeProject,
		ComposeService: cont.ComposeService,
		PlatformOS:     cont.PlatformOS,
		PlatformArch:   cont.PlatformArch,
		Labels:         cont.Labels,
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("replace inventory: %v", err)
	}
}

// TestSettleComposeRefresh_RecordsWhatRanThenRechecks: the action result arrives before the agent's
// next inventory. History records A, bare, the moment the refresh settles; the re-check stores the
// registry's answer; and the workload reads current only once inventory reports the replacement
// running what that answer names.
func TestSettleComposeRefresh_RecordsWhatRanThenRechecks(t *testing.T) {
	t.Parallel()

	reg := &scriptedRegistry{digest: landedDigest}
	queries, refresher, bus := settleWorldWithBus(t, reg)
	sub := bus.Subscribe()

	settle(t, queries, refresher, refreshedResult(landedDigest))

	// The console refetches on this, after the 202 it already reacted to: the re-check's answer
	// is what moves the workload off "update available".
	select {
	case evt := <-sub.C():
		if evt.Type != eventbus.EventImageCheckCompleted {
			t.Errorf("event = %q, want %q", evt.Type, eventbus.EventImageCheckCompleted)
		}
	default:
		t.Error("the re-check published no image.check_completed event")
	}

	run := onlyHistoryRow(t, queries)
	if run.Outcome != maintenance.OutcomeApplied || run.NewDigest.String != landedDigest ||
		run.OldDigest.String != "sha256:old" {
		t.Errorf("history = %s, %q → %q; want applied, sha256:old → %q",
			run.Outcome, run.OldDigest.String, run.NewDigest.String, landedDigest)
	}

	if reg.callCount() == 0 {
		t.Fatal("the reference was never re-checked")
	}

	if got := storedCheck(t, queries).RemoteDigest.String; got != landedDigest {
		t.Errorf("stored check = %q, want the re-check's %q", got, landedDigest)
	}

	// Inventory still holds the replaced container: briefly behind, never stale forever.
	if got := displayedState(t, queries); got != checkmodel.StateUpdateAvailable {
		t.Errorf("state before the replacement is reported = %q, want update-available", got)
	}

	replaceInventory(t, queries, landedDigest)

	if got := displayedState(t, queries); got != checkmodel.StateCurrent {
		t.Errorf("state once the replacement runs A = %q, want current", got)
	}
}

// TestSettleComposeRefresh_MovingTagKeepsWhatRan: the tag moved again between the pull and the
// re-check. The record of what the refresh did keeps A; the workload reads update-available against
// B, because B is what the tag names now.
func TestSettleComposeRefresh_MovingTagKeepsWhatRan(t *testing.T) {
	t.Parallel()

	reg := &scriptedRegistry{digest: movedDigest}
	queries, refresher := settleWorld(t, reg)

	settle(t, queries, refresher, refreshedResult(landedDigest))

	if got := onlyHistoryRow(t, queries).NewDigest.String; got != landedDigest {
		t.Errorf("history new digest = %q, want A %q, never the registry's", got, landedDigest)
	}

	outcome, err := maintenance.ComposeOutcomeOf(new(refreshedResult(landedDigest)))
	if err != nil || outcome == nil || outcome.Digest == nil || outcome.Digest.To != landedDigest {
		t.Errorf("audit outcome = %+v (%v), want To = A %q", outcome, err, landedDigest)
	}

	replaceInventory(t, queries, landedDigest)

	if got := storedCheck(t, queries).RemoteDigest.String; got != movedDigest {
		t.Errorf("stored check = %q, want B %q", got, movedDigest)
	}

	if got := displayedState(t, queries); got != checkmodel.StateUpdateAvailable {
		t.Errorf("state = %q, want update-available against B", got)
	}
}

// TestSettleComposeRefresh_RecheckFailureChangesNothing: the registry is down right after a
// refresh that succeeded. The refresh stays applied with A, and the last good check row stands —
// no failure class, the same digest — rather than the image reading as a registry failure.
func TestSettleComposeRefresh_RecheckFailureChangesNothing(t *testing.T) {
	t.Parallel()

	reg := &scriptedRegistry{err: errRegistryDown}
	queries, refresher := settleWorld(t, reg)

	before := storedCheck(t, queries)

	settle(t, queries, refresher, refreshedResult(landedDigest))

	run := onlyHistoryRow(t, queries)
	if run.Outcome != maintenance.OutcomeApplied || run.NewDigest.String != landedDigest {
		t.Errorf("history = %s/%q, want applied with A", run.Outcome, run.NewDigest.String)
	}

	if reg.callCount() == 0 {
		t.Fatal("the reference was never re-checked")
	}

	after := storedCheck(t, queries)
	if after.RemoteDigest != before.RemoteDigest || after.FailureClass.Valid ||
		after.LastCheckAt != before.LastCheckAt {
		t.Errorf(
			"check row after a failed re-check = %+v, want the last good one %+v",
			after,
			before,
		)
	}
}

// TestSettleComposeRefresh_NoReportedDigestIsUnconfirmed: an agent that could not confirm what is
// running. Nothing is inferred — not from the registry, not from inventory: history carries no new
// digest and the audit outcome names none, which the console renders as "running digest not
// confirmed".
func TestSettleComposeRefresh_NoReportedDigestIsUnconfirmed(t *testing.T) {
	t.Parallel()

	reg := &scriptedRegistry{digest: landedDigest}
	queries, refresher := settleWorld(t, reg)

	settle(t, queries, refresher, refreshedResult(""))

	run := onlyHistoryRow(t, queries)
	if run.Outcome != maintenance.OutcomeApplied || run.NewDigest.Valid {
		t.Errorf("history = %s/%v, want applied with no new digest", run.Outcome, run.NewDigest)
	}

	outcome, err := maintenance.ComposeOutcomeOf(new(refreshedResult("")))
	if err != nil || outcome == nil || outcome.Digest == nil ||
		outcome.Digest.Change != audit.DigestRefreshed || outcome.Digest.To != "" {
		t.Errorf("audit outcome = %+v (%v), want refreshed with no digest", outcome, err)
	}
}

// TestSettleComposeRefresh_NoRecheckWhenNothingRan: a refresh the node refused changed nothing, so
// there is no new image to ask the registry about.
func TestSettleComposeRefresh_NoRecheckWhenNothingRan(t *testing.T) {
	t.Parallel()

	reg := &scriptedRegistry{digest: landedDigest}
	queries, refresher := settleWorld(t, reg)

	settle(t, queries, refresher, wire.ActionResultPayload{
		OperationID: "op-refused",
		Status:      wire.ActionStatusFailure,
		ComposeRefresh: &wire.ComposeRefreshResult{
			Version:       wire.ComposeRefreshResultVersion,
			Determination: string(composecli.DeterminationRefused),
			Refusal:       "instances-not-all-running",
		},
	})

	if reg.callCount() != 0 {
		t.Errorf("registry calls = %d, want none after a refusal", reg.callCount())
	}
}

// TestRunner_ComposeRefreshSettlesThroughTheSharedCompletion: the scheduled path ends the way the
// manual one does — history with the observed digest, bare, then a re-check of the reference whose
// running digest is the observed one rather than the replaced container's.
func TestRunner_ComposeRefreshSettlesThroughTheSharedCompletion(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	seedComposeWorkload(t, queries)
	seedComposeCapability(t, queries, composeCapabilityFixture(true), "session-settle")

	checker := &fakeChecker{}
	disp := &fakeDispatcher{compose: refreshedResult(landedDigest).ComposeRefresh}

	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, checker, disp, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		composeJobs(t, false, true),
	)
	runner.SetComposeInputs(
		fakeDefaults{},
		&consumerstest.FakeSessions{Current: map[string]string{composeAgentID: "session-settle"}},
	)

	_, err := runner.Run(context.Background(), maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := onlyHistoryRow(t, queries).NewDigest.String; got != landedDigest {
		t.Errorf("history new digest = %q, want the bare observed %q", got, landedDigest)
	}

	rechecks := checker.recheckedTargets()
	if len(rechecks) != 1 {
		t.Fatalf("re-checks = %d, want 1", len(rechecks))
	}

	if rechecks[0].ImageRef != composeImage || rechecks[0].RunningDigest != landedDigest {
		t.Errorf("re-check target = %q running %q, want %q running %q",
			rechecks[0].ImageRef, rechecks[0].RunningDigest, composeImage, landedDigest)
	}

	for _, platform := range rechecks[0].Platforms {
		if platform.RunningDigest != landedDigest {
			t.Errorf(
				"platform %s running %q, want the observed digest",
				platform.Platform,
				platform.RunningDigest,
			)
		}
	}
}
