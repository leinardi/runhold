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

package imagecheck

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
)

// fakeRegistryClient is a stub registry.Client for unit tests.
type fakeRegistryClient struct {
	remote registry.RemoteDigest
	err    error
}

func (fc *fakeRegistryClient) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	_ registry.Platform,
) (registry.RemoteDigest, error) {
	return fc.remote, fc.err
}

// perPlatformFakeClient returns per-platform results; falls back to the default client for unknown platforms.
type perPlatformFakeClient struct {
	byPlatform map[string]fakeRegistryClient
	fallback   fakeRegistryClient
}

func (pc *perPlatformFakeClient) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	platform registry.Platform,
) (registry.RemoteDigest, error) {
	if fc, ok := pc.byPlatform[platform.String()]; ok {
		return fc.remote, fc.err
	}

	return pc.fallback.remote, pc.fallback.err
}

// newCheckTestDB opens an in-memory SQLite DB, runs all migrations, and returns Queries.
func newCheckTestDB(t *testing.T) *db.Queries {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return db.New(sqlDB)
}

// insertCheckSvc upserts a minimal service row with optional running digest and labels JSON.
func insertCheckSvc(
	t *testing.T,
	queries *db.Queries,
	svcID, imageRef, runningDigest, labelsJSON string,
) {
	t.Helper()

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID:   svcID,
		Name:        svcID,
		Mode:        "replicated",
		ImageRef:    imageRef,
		ImageDigest: sql.NullString{String: runningDigest, Valid: runningDigest != ""},
		Labels:      sql.NullString{String: labelsJSON, Valid: labelsJSON != ""},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service %q: %v", svcID, err)
	}
}

// fetchCheckSvc loads a service row by ID.
func fetchCheckSvc(t *testing.T, queries *db.Queries, svcID string) *db.Service {
	t.Helper()

	svc, err := queries.GetServiceByID(context.Background(), svcID)
	if err != nil {
		t.Fatalf("get service %q: %v", svcID, err)
	}

	return svc
}

// Check end-to-end tests --------------------------------------------------

func TestCheck_SemverPinned(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-semver", "nginx:1.27.0", "", "")
	svc := fetchCheckSvc(t, queries, "svc-semver")

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateSemverPinned {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateSemverPinned)
	}

	if result.Decision != DecisionBlocked {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionBlocked)
	}
}

func TestCheck_DigestPinned(t *testing.T) {
	t.Parallel()

	const ref = "nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-digest", ref, "", "")
	svc := fetchCheckSvc(t, queries, "svc-digest")

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StatePinned {
		t.Errorf("state: got %q, want %q", result.UpdateState, StatePinned)
	}

	if result.Decision != DecisionUnsafe {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionUnsafe)
	}
}

func TestCheck_MonitorLabel(t *testing.T) {
	t.Parallel()

	const labelsJSON = `{"runhold.update":"monitor-only"}`

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-monitor", "nginx:latest", "", labelsJSON)
	svc := fetchCheckSvc(t, queries, "svc-monitor")

	// Registry returns a new digest, but monitor policy should still yield StateMonitor.
	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateMonitor {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateMonitor)
	}

	if result.Decision != DecisionInformational {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionInformational)
	}
}

func TestCheck_DisabledLabel(t *testing.T) {
	t.Parallel()

	const labelsJSON = `{"runhold.update":"disabled"}`

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-disabled", "nginx:latest", "", labelsJSON)
	svc := fetchCheckSvc(t, queries, "svc-disabled")

	// Registry should not be called for disabled services; fakeRegistryClient returns zero values.
	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateMonitor {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateMonitor)
	}
	// disabled label → StateMonitor + reasonUpdateDisabled → DecisionSkipped (not Informational)
	if result.Decision != DecisionSkipped {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionSkipped)
	}
}

func TestCheck_AuthFailed(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-auth", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-auth")

	client := &fakeRegistryClient{err: registry.ErrAuthFailed}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateAuthFailed {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateAuthFailed)
	}

	if result.FailureClass != failureClassAuth {
		t.Errorf("failure_class: got %q, want %q", result.FailureClass, failureClassAuth)
	}

	if result.Decision != DecisionUnknown {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionUnknown)
	}
}

func TestCheck_Current(t *testing.T) {
	t.Parallel()

	const digest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-current", "nginx:latest", digest, "")
	svc := fetchCheckSvc(t, queries, "svc-current")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateCurrent {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateCurrent)
	}

	if result.Decision != DecisionInformational {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionInformational)
	}
}

func TestCheck_UpdateAvailable(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-update", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-update")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateUpdateAvailable)
	}

	if result.Decision != DecisionAllowed {
		t.Errorf("decision: got %q, want %q", result.Decision, DecisionAllowed)
	}
}

// insertCheckSvcWithDeclared upserts a service with an explicit DeclaredImageRef.
func insertCheckSvcWithDeclared(
	t *testing.T,
	queries *db.Queries,
	svcID, imageRef, declaredImageRef, runningDigest, labelsJSON string,
) {
	t.Helper()

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID:        svcID,
		Name:             svcID,
		Mode:             "replicated",
		ImageRef:         imageRef,
		DeclaredImageRef: sql.NullString{String: declaredImageRef, Valid: declaredImageRef != ""},
		ImageDigest:      sql.NullString{String: runningDigest, Valid: runningDigest != ""},
		Labels:           sql.NullString{String: labelsJSON, Valid: labelsJSON != ""},
		CollectedAt:      time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service %q: %v", svcID, err)
	}
}

// insertTestNodeAndTask inserts a node with the given platform and a running task linking
// that node to the given service. runningDigest is the per-task image digest (may be "").
// Used to seed inferPlatforms.
func insertTestNodeAndTask(
	t *testing.T,
	queries *db.Queries,
	nodeID, taskID, serviceID, arch, runningDigest string,
) {
	t.Helper()

	err := queries.UpsertNode(context.Background(), &db.UpsertNodeParams{
		NodeID:        nodeID,
		Hostname:      nodeID,
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          arch,
	})
	if err != nil {
		t.Fatalf("upsert node %q: %v", nodeID, err)
	}

	err = queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       taskID,
		ServiceID:    sql.NullString{String: serviceID, Valid: true},
		NodeID:       sql.NullString{String: nodeID, Valid: true},
		ImageRef:     "nginx:latest",
		ImageDigest:  sql.NullString{String: runningDigest, Valid: runningDigest != ""},
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert task %q: %v", taskID, err)
	}
}

// Declared image ref tests ---------------------------------------------------

func TestCheck_DeclaredImageRef_DigestPinned(t *testing.T) {
	t.Parallel()

	// ImageRef uses a floating tag; DeclaredImageRef carries the same tag@digest
	// that the operator pinned in the stack file → whole service is digest-pinned.
	const declaredRef = "nginx:latest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	queries := newCheckTestDB(t)
	insertCheckSvcWithDeclared(t, queries, "svc-decl-pin", "nginx:latest", declaredRef, "", "")
	svc := fetchCheckSvc(t, queries, "svc-decl-pin")

	// Registry must not be called — the service is effectively digest-pinned via its stack spec.
	eng := New(
		queries,
		&fakeRegistryClient{err: registry.ErrAuthFailed},
		eventbus.New(),
		labels.UpdateUnspecified,
	)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StatePinned {
		t.Errorf("state: got %q, want %q", result.UpdateState, StatePinned)
	}

	if result.ResolvedRef != declaredRef {
		t.Errorf("resolvedRef: got %q, want %q", result.ResolvedRef, declaredRef)
	}
}

func TestCheck_DeclaredImage_Label(t *testing.T) {
	t.Parallel()

	// ImageRef is nginx:latest but the label overrides the resolution target.
	const (
		labelRef   = "ghcr.io/org/img:stable"
		labelsJSON = `{"runhold.declared-image":"ghcr.io/org/img:stable"}`
		digest     = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-label-ref", "nginx:latest", digest, labelsJSON)
	svc := fetchCheckSvc(t, queries, "svc-label-ref")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.ResolvedRef != labelRef {
		t.Errorf("resolvedRef: got %q, want %q", result.ResolvedRef, labelRef)
	}

	// digest matches running digest → current
	if result.UpdateState != StateCurrent {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateCurrent)
	}
}

// Multi-platform tests -------------------------------------------------------

func TestCheck_MultiPlatform_WorstStateWins(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-multi-worst"
		digest = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(t, queries, "node-amd64", "task-amd64", svcID, "amd64", "")
	insertTestNodeAndTask(t, queries, "node-arm64", "task-arm64", svcID, "arm64", "")
	svc := fetchCheckSvc(t, queries, svcID)

	client := &perPlatformFakeClient{
		byPlatform: map[string]fakeRegistryClient{
			"linux/amd64": {remote: registry.RemoteDigest{Digest: digest}}, // current
			"linux/arm64": {err: registry.ErrAuthFailed},                   // auth-failed
		},
	}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	// auth-failed has higher priority than current → aggregate must be auth-failed.
	if result.UpdateState != StateAuthFailed {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateAuthFailed)
	}
}

func TestCheck_MultiPlatform_UpdateAvailableWins(t *testing.T) {
	t.Parallel()

	const (
		svcID     = "svc-multi-update"
		digest    = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
		newDigest = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(t, queries, "node2-amd64", "task2-amd64", svcID, "amd64", "")
	insertTestNodeAndTask(t, queries, "node2-arm64", "task2-arm64", svcID, "arm64", "")
	svc := fetchCheckSvc(t, queries, svcID)

	client := &perPlatformFakeClient{
		byPlatform: map[string]fakeRegistryClient{
			"linux/amd64": {remote: registry.RemoteDigest{Digest: digest}},    // current
			"linux/arm64": {remote: registry.RemoteDigest{Digest: newDigest}}, // update-available
		},
	}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	// update-available has higher priority than current → aggregate must be update-available.
	if result.UpdateState != StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateUpdateAvailable)
	}
}

// TestCheck_MultiPlatform_PerPlatformDigest verifies that each platform's remote digest is
// compared against that platform's own task running digest rather than the service-level digest.
// Without per-platform digest comparison, a service where amd64 and arm64 run different
// digests would produce false update-available states.
func TestCheck_MultiPlatform_PerPlatformDigest(t *testing.T) {
	t.Parallel()

	const (
		svcID       = "svc-multi-perplat"
		digestAmd64 = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		digestArm64 = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	)

	queries := newCheckTestDB(t)
	// Service-level digest is the amd64 one — but arm64 runs a legitimately different digest.
	insertCheckSvc(t, queries, svcID, "nginx:latest", digestAmd64, "")
	insertTestNodeAndTask(
		t,
		queries,
		"pp-amd64",
		"pp-task-amd64",
		svcID,
		"amd64",
		digestAmd64,
	)
	insertTestNodeAndTask(
		t,
		queries,
		"pp-arm64",
		"pp-task-arm64",
		svcID,
		"arm64",
		digestArm64,
	)
	svc := fetchCheckSvc(t, queries, svcID)

	// Remote returns the same digest each platform currently runs → both are current.
	client := &perPlatformFakeClient{
		byPlatform: map[string]fakeRegistryClient{
			"linux/amd64": {remote: registry.RemoteDigest{Digest: digestAmd64}},
			"linux/arm64": {remote: registry.RemoteDigest{Digest: digestArm64}},
		},
	}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	// Both platforms match their own running digest → aggregate must be current.
	// Without per-platform digest comparison, arm64 would be compared against digestAmd64
	// (the service-level digest) and would incorrectly return update-available.
	if result.UpdateState != StateCurrent {
		t.Errorf(
			"state: got %q, want %q — arm64 digest likely compared against wrong running digest",
			result.UpdateState,
			StateCurrent,
		)
	}
}

func TestCheck_ConfigDefaultPolicy_SourceReportedAsConfig(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-cfg-default", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-cfg-default")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.UpdateMonitorOnly)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != StateMonitor {
		t.Errorf("state: got %q, want %q", result.UpdateState, StateMonitor)
	}

	if result.PolicySource != string(labels.SourceConfig) {
		t.Errorf("policySource: got %q, want %q", result.PolicySource, labels.SourceConfig)
	}
}

// TestUpsertImageCheck_SuccessThenFailure_PreservesSuccessFields verifies that the
// COALESCE logic in image_checks.sql keeps remote_digest, index_digest, and
// last_success_at from a prior successful check when a subsequent check fails.
func TestUpsertImageCheck_SuccessThenFailure_PreservesSuccessFields(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	const (
		imageRef     = "nginx:latest"
		platform     = "linux/amd64"
		remoteDigest = "sha256:success1111"
		indexDigest  = "sha256:index1111"
	)

	now := time.Now().UTC().Unix()

	// Step 1: upsert a successful check.
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      imageRef,
		Platform:      platform,
		RemoteDigest:  sql.NullString{String: remoteDigest, Valid: true},
		IndexDigest:   sql.NullString{String: indexDigest, Valid: true},
		LastCheckAt:   now,
		LastSuccessAt: sql.NullInt64{Int64: now, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert success: %v", err)
	}

	// Step 2: upsert a failing check (no remote/index digest, no last_success_at).
	failNow := now + 60

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      imageRef,
		Platform:      platform,
		RemoteDigest:  sql.NullString{},
		IndexDigest:   sql.NullString{},
		FailureClass:  sql.NullString{String: "auth", Valid: true},
		FailureDetail: sql.NullString{String: "registry returned 401", Valid: true},
		LastCheckAt:   failNow,
		LastSuccessAt: sql.NullInt64{},
	})
	if err != nil {
		t.Fatalf("upsert failure: %v", err)
	}

	// Step 3: read back and assert COALESCE preserved previous success fields.
	row, err := queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("get check: %v", err)
	}

	if !row.RemoteDigest.Valid || row.RemoteDigest.String != remoteDigest {
		t.Errorf(
			"remote_digest: got %v, want %q (success value must be preserved)",
			row.RemoteDigest,
			remoteDigest,
		)
	}

	if !row.IndexDigest.Valid || row.IndexDigest.String != indexDigest {
		t.Errorf(
			"index_digest: got %v, want %q (success value must be preserved)",
			row.IndexDigest,
			indexDigest,
		)
	}

	if !row.LastSuccessAt.Valid || row.LastSuccessAt.Int64 != now {
		t.Errorf(
			"last_success_at: got %v, want %d (success timestamp must be preserved)",
			row.LastSuccessAt,
			now,
		)
	}

	// Failure fields must be updated to the new values.
	if !row.FailureClass.Valid || row.FailureClass.String != "auth" {
		t.Errorf("failure_class: got %v, want %q", row.FailureClass, "auth")
	}

	if row.LastCheckAt != failNow {
		t.Errorf("last_check_at: got %d, want %d", row.LastCheckAt, failNow)
	}
}
