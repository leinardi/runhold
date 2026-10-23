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
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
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

// blockingRegistryClient signals when a resolution starts and then parks until released, so a test
// can act while a sweep is provably mid-flight rather than guessing at timing.
type blockingRegistryClient struct {
	remote   registry.RemoteDigest
	release  chan struct{}
	entered  chan struct{}
	enterOne sync.Once
}

func (bc *blockingRegistryClient) ResolveDigest(
	_ context.Context,
	_ image.Ref,
	_ registry.Platform,
) (registry.RemoteDigest, error) {
	bc.enterOne.Do(func() { bc.entered <- struct{}{} })
	<-bc.release

	return bc.remote, nil
}

// refreshOnListQueries refreshes one image_checks row immediately after reconciliation lists the
// rows for a reference — after the read that judges a row obsolete, before the delete that acts on
// it. That is precisely the window an unconditional delete gets wrong.
type refreshOnListQueries struct {
	*db.Queries

	refreshRef      string
	refreshPlatform string
	refreshed       chan struct{}
	once            sync.Once
}

func (rq *refreshOnListQueries) ListImageChecksForRef(
	ctx context.Context,
	imageRef string,
) ([]db.ImageCheck, error) {
	rows, err := rq.Queries.ListImageChecksForRef(ctx, imageRef)
	if err != nil || imageRef != rq.refreshRef {
		//nolint:wrapcheck // test double: must pass the wrapped call through unchanged
		return rows, err
	}

	rq.once.Do(func() {
		upsertErr := rq.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
			ImageRef:     rq.refreshRef,
			Platform:     rq.refreshPlatform,
			RemoteDigest: sql.NullString{String: "sha256:refreshedconcurrently", Valid: true},
			LastCheckAt:  time.Now().UTC().Unix(),
		})
		if upsertErr == nil {
			close(rq.refreshed)
		}
	})

	//nolint:wrapcheck // test double: must pass the wrapped call through unchanged
	return rows, err
}

// newCheckTestDB opens an in-memory SQLite DB, runs all migrations, and returns Queries.
func newCheckTestDB(t *testing.T) *db.Queries {
	t.Helper()

	return dbtest.Queries(t)
}

// openReadOnlyToggleDB opens an in-memory SQLite DB like newCheckTestDB, but also returns the raw
// *sql.DB so a test can flip it read-only via PRAGMA query_only to force every write to fail
// deterministically while reads keep working.
func openReadOnlyToggleDB(t *testing.T) (*db.Queries, *sql.DB) {
	t.Helper()

	sqlDB := dbtest.Open(t)

	return db.New(sqlDB), sqlDB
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

func TestCheck(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		svcID        string
		imageRef     string
		labelsJSON   string
		client       *fakeRegistryClient
		wantState    string
		wantDecision checkmodel.DecisionClass
	}{
		{
			name:         "SemverPinned",
			svcID:        "svc-semver",
			imageRef:     "nginx:1.27.0",
			client:       &fakeRegistryClient{},
			wantState:    checkmodel.StateSemverPinned,
			wantDecision: checkmodel.DecisionBlocked,
		},
		{
			name:         "DigestPinned",
			svcID:        "svc-digest",
			imageRef:     "nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			client:       &fakeRegistryClient{},
			wantState:    checkmodel.StatePinned,
			wantDecision: checkmodel.DecisionUnsafe,
		},
		{
			// Registry returns a new digest, but monitor policy should still yield StateMonitor.
			name:         "MonitorLabel",
			svcID:        "svc-monitor",
			imageRef:     "nginx:latest",
			labelsJSON:   `{"runhold.update":"monitor-only"}`,
			client:       &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}},
			wantState:    checkmodel.StateMonitor,
			wantDecision: checkmodel.DecisionInformational,
		},
		{
			// Registry should not be called for disabled services; fakeRegistryClient returns zero
			// values. disabled label → StateMonitor + checkmodel.ReasonUpdateDisabled →
			// DecisionSkipped (not Informational).
			name:         "DisabledLabel",
			svcID:        "svc-disabled",
			imageRef:     "nginx:latest",
			labelsJSON:   `{"runhold.update":"disabled"}`,
			client:       &fakeRegistryClient{},
			wantState:    checkmodel.StateMonitor,
			wantDecision: checkmodel.DecisionSkipped,
		},
		{
			// The operator's disabled outranks a tag that looks semver-pinned (labels.md): the
			// label is what is in force, and a pin reading would hide it.
			name:         "DisabledLabelOnSemverPinnedTag",
			svcID:        "svc-disabled-semver",
			imageRef:     "busybox:1.36",
			labelsJSON:   `{"runhold.update":"disabled"}`,
			client:       &fakeRegistryClient{},
			wantState:    checkmodel.StateMonitor,
			wantDecision: checkmodel.DecisionSkipped,
		},
		{
			// A digest pin still wins: the reference names one manifest whatever the label says.
			name:         "DisabledLabelOnDigestPin",
			svcID:        "svc-disabled-digest",
			imageRef:     "busybox@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			labelsJSON:   `{"runhold.update":"disabled"}`,
			client:       &fakeRegistryClient{},
			wantState:    checkmodel.StatePinned,
			wantDecision: checkmodel.DecisionUnsafe,
		},
		{
			// monitor-only stays below the pin.
			name:         "MonitorLabelOnSemverPinnedTag",
			svcID:        "svc-monitor-semver",
			imageRef:     "busybox:1.36",
			labelsJSON:   `{"runhold.update":"monitor-only"}`,
			client:       &fakeRegistryClient{},
			wantState:    checkmodel.StateSemverPinned,
			wantDecision: checkmodel.DecisionBlocked,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := newCheckTestDB(t)
			insertCheckSvc(t, queries, tc.svcID, tc.imageRef, "", tc.labelsJSON)
			svc := fetchCheckSvc(t, queries, tc.svcID)

			eng := New(queries, tc.client, eventbus.New(), labels.Defaults{})

			result, err := eng.Check(context.Background(), svc)
			if err != nil {
				t.Fatalf("Check: %v", err)
			}

			if result.UpdateState != tc.wantState {
				t.Errorf("state: got %q, want %q", result.UpdateState, tc.wantState)
			}

			if result.Decision != tc.wantDecision {
				t.Errorf("decision: got %q, want %q", result.Decision, tc.wantDecision)
			}
		})
	}
}

func TestCheck_AuthFailed(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-auth", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-auth")

	client := &fakeRegistryClient{err: registry.ErrAuthFailed}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateAuthFailed {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StateAuthFailed)
	}

	if result.FailureClass != checkmodel.FailureClassAuth {
		t.Errorf("failure_class: got %q, want %q", result.FailureClass, checkmodel.FailureClassAuth)
	}

	if result.Decision != checkmodel.DecisionUnknown {
		t.Errorf("decision: got %q, want %q", result.Decision, checkmodel.DecisionUnknown)
	}
}

func TestCheck_NoCredential(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-no-cred", "ghcr.io/org/app:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-no-cred")

	client := &fakeRegistryClient{err: registry.ErrNoCredential}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateNoCredential {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StateNoCredential)
	}

	if result.FailureClass != checkmodel.FailureClassNoCredential {
		t.Errorf(
			"failure_class: got %q, want %q",
			result.FailureClass,
			checkmodel.FailureClassNoCredential,
		)
	}

	if result.Decision != checkmodel.DecisionUnknown {
		t.Errorf("decision: got %q, want %q", result.Decision, checkmodel.DecisionUnknown)
	}

	if !strings.Contains(result.Reason, "ghcr.io") {
		t.Errorf("reason %q should name the host ghcr.io", result.Reason)
	}
}

// TestCheck_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination verifies
// that two services declaring the identical ImageRef, but each overriding it (runhold.declared-
// image) to a different registry, persist independent image_checks rows. Before engine.go's
// persistCheck keyed by result.ResolvedRef, both would collide on one row keyed by the shared
// declared ImageRef, and whichever service's Check ran last would silently overwrite the other's
// recorded outcome — turning a genuine no-credential gap on one service into an apparently
// resolved, credentialed image on both (images.md §9.10.2).
func TestCheck_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination(
	t *testing.T,
) {
	t.Parallel()

	queries := newCheckTestDB(t)

	const declaredRef = "nginx:latest"

	insertCheckSvc(
		t,
		queries,
		"svc-a",
		declaredRef,
		"",
		`{"runhold.declared-image":"ghcr.io/org/app-a:latest"}`,
	)
	insertCheckSvc(
		t,
		queries,
		"svc-b",
		declaredRef,
		"",
		`{"runhold.declared-image":"ghcr.io/org/app-b:latest"}`,
	)

	svcA := fetchCheckSvc(t, queries, "svc-a")
	svcB := fetchCheckSvc(t, queries, "svc-b")

	// Opposite outcomes for the two overrides: A's registry rejects anonymously (no credential
	// configured for it); B's registry accepts a matched credential.
	clientA := &fakeRegistryClient{err: registry.ErrNoCredential}
	clientB := &fakeRegistryClient{
		remote: registry.RemoteDigest{
			Digest:    "sha256:credentialedsuccess0000000000000000000000",
			Anonymous: false,
		},
	}

	engA := New(queries, clientA, eventbus.New(), labels.Defaults{})
	engB := New(queries, clientB, eventbus.New(), labels.Defaults{})

	resultA, err := engA.Check(context.Background(), svcA)
	if err != nil {
		t.Fatalf("Check A: %v", err)
	}

	resultB, err := engB.Check(context.Background(), svcB)
	if err != nil {
		t.Fatalf("Check B: %v", err)
	}

	if resultA.UpdateState != checkmodel.StateNoCredential {
		t.Errorf("A state: got %q, want %q", resultA.UpdateState, checkmodel.StateNoCredential)
	}

	if resultB.UpdateState != checkmodel.StateUpdateAvailable {
		t.Errorf("B state: got %q, want %q", resultB.UpdateState, checkmodel.StateUpdateAvailable)
	}

	rowA, err := queries.GetImageCheck(
		context.Background(),
		"ghcr.io/org/app-a:latest",
		resultA.Platform,
	)
	if err != nil {
		t.Fatalf("get check A: %v", err)
	}

	if !rowA.FailureClass.Valid || rowA.FailureClass.String != checkmodel.FailureClassNoCredential {
		t.Errorf(
			"row A failure_class: got %v, want %q",
			rowA.FailureClass,
			checkmodel.FailureClassNoCredential,
		)
	}

	if rowA.RemoteDigest.Valid {
		t.Error("row A remote_digest: should remain unset — A never succeeded")
	}

	rowB, err := queries.GetImageCheck(
		context.Background(),
		"ghcr.io/org/app-b:latest",
		resultB.Platform,
	)
	if err != nil {
		t.Fatalf("get check B: %v", err)
	}

	if rowB.Anonymous {
		t.Error("row B anonymous: got true, want false (credentialed success)")
	}

	if !rowB.RemoteDigest.Valid ||
		rowB.RemoteDigest.String != "sha256:credentialedsuccess0000000000000000000000" {
		t.Errorf("row B remote_digest: got %v, want the credentialed digest", rowB.RemoteDigest)
	}

	if rowB.FailureClass.Valid {
		t.Error("row B failure_class: should remain unset — B never failed")
	}
}

func TestCheck_AnonymousSuccess_SetsAnonymousFlag(t *testing.T) {
	t.Parallel()

	const digest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-anon", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-anon")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest, Anonymous: true}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if !result.Anonymous {
		t.Error("Anonymous: got false, want true")
	}

	row, err := queries.GetImageCheck(context.Background(), svc.ImageRef, result.Platform)
	if err != nil {
		t.Fatalf("get check: %v", err)
	}

	if !row.Anonymous {
		t.Error("persisted anonymous: got false, want true")
	}
}

func TestCheck_Current(t *testing.T) {
	t.Parallel()

	const digest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-current", "nginx:latest", digest, "")
	svc := fetchCheckSvc(t, queries, "svc-current")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateCurrent {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StateCurrent)
	}

	if result.Decision != checkmodel.DecisionInformational {
		t.Errorf("decision: got %q, want %q", result.Decision, checkmodel.DecisionInformational)
	}
}

func TestCheck_UpdateAvailable(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-update", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-update")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StateUpdateAvailable)
	}

	if result.Decision != checkmodel.DecisionAllowed {
		t.Errorf("decision: got %q, want %q", result.Decision, checkmodel.DecisionAllowed)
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
		labels.Defaults{},
	)

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StatePinned {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StatePinned)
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
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.ResolvedRef != labelRef {
		t.Errorf("resolvedRef: got %q, want %q", result.ResolvedRef, labelRef)
	}

	// digest matches running digest → current
	if result.UpdateState != checkmodel.StateCurrent {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StateCurrent)
	}
}

// Multi-platform tests -------------------------------------------------------

// TestCheck_PlatformNoLongerRunning_ReconciledAway verifies that when a service migrates fully
// off a platform (e.g. arm64 tasks are gone, only amd64 remains), the next Check deletes that
// platform's obsolete image_checks row rather than leaving it to permanently outrank the active
// platform's current state — a stale failure on a platform nothing runs on any more must not
// survive forever just because nothing ever explicitly clears it.
func TestCheck_PlatformNoLongerRunning_ReconciledAway(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-platform-migrate"
		digest = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")

	// arm64's task is deliberately old — DeleteStaleTasks below removes it while keeping the
	// amd64 task, simulating the service having migrated off arm64 between scans.
	err := queries.UpsertNode(context.Background(), &db.UpsertNodeParams{
		NodeID: "node-arm64", Hostname: "node-arm64", Role: "worker",
		Availability: "active", Status: "ready", EngineVersion: "27.0.0",
		OS: "linux", Arch: "arm64",
	})
	if err != nil {
		t.Fatalf("upsert arm64 node: %v", err)
	}

	err = queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       "task-arm64",
		ServiceID:    sql.NullString{String: svcID, Valid: true},
		NodeID:       sql.NullString{String: "node-arm64", Valid: true},
		ImageRef:     "nginx:latest",
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert arm64 task: %v", err)
	}

	insertTestNodeAndTask(t, queries, "node-amd64", "task-amd64", svcID, "amd64", "")
	svc := fetchCheckSvc(t, queries, svcID)

	// First scan: amd64 succeeds, arm64 fails with no_credential.
	client := &perPlatformFakeClient{
		byPlatform: map[string]fakeRegistryClient{
			"linux/amd64": {remote: registry.RemoteDigest{Digest: digest}},
			"linux/arm64": {err: registry.ErrNoCredential},
		},
	}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("first Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateNoCredential {
		t.Fatalf(
			"first Check state: got %q, want %q (sanity check on the setup)",
			result.UpdateState, checkmodel.StateNoCredential,
		)
	}

	// The service migrates off arm64 entirely: its task goes terminal (Swarm removed the
	// replica) and ages out; DeleteStaleTasks only ever prunes terminal tasks, so amd64's
	// still-running task is never at risk regardless of the cutoff used here.
	err = queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       "task-arm64",
		ServiceID:    sql.NullString{String: svcID, Valid: true},
		NodeID:       sql.NullString{String: "node-arm64", Valid: true},
		ImageRef:     "nginx:latest",
		CurrentState: "shutdown",
		DesiredState: "shutdown",
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
		FinishedAt:   sql.NullString{String: "2020-01-01T00:00:00Z", Valid: true},
	})
	if err != nil {
		t.Fatalf("mark arm64 task terminal: %v", err)
	}

	err = queries.DeleteStaleTasks(context.Background(), "2021-01-01T00:00:00Z")
	if err != nil {
		t.Fatalf("delete arm64 task: %v", err)
	}

	// Age the row the first scan wrote. Reconciliation deletes only rows untouched since the
	// current check began, and real scans are minutes apart; without this the two checks land in
	// the same second and arm64's row would (correctly) be treated as freshly written.
	err = queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/arm64",
		FailureClass:  sql.NullString{String: checkmodel.FailureClassNoCredential, Valid: true},
		FailureDetail: sql.NullString{String: "no credential", Valid: true},
		LastCheckAt:   time.Now().UTC().Add(-time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("age arm64 check row: %v", err)
	}

	// Second scan: only amd64 is inferred now, and it still succeeds. arm64's stale failure
	// must not survive to contaminate this result.
	result, err = eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("second Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateCurrent {
		t.Errorf(
			"second Check state: got %q, want %q (arm64's stale failure must not outlive the platform migration)",
			result.UpdateState,
			checkmodel.StateCurrent,
		)
	}

	_, getErr := queries.GetImageCheck(context.Background(), "nginx:latest", "linux/arm64")
	if !errors.Is(getErr, sql.ErrNoRows) {
		t.Errorf(
			"arm64 image_checks row should have been reconciled away, got err=%v",
			getErr,
		)
	}
}

// TestCheck_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion verifies that when two services
// resolve to the same reference but each runs on a different single platform (e.g. a split
// amd64/arm64 rollout), checking one service does not reconcile away the image_checks row the
// other service just wrote. reconcilePlatforms only sees the calling service's own inferred
// platform set — without unioning in what sibling services currently run, each check's
// reconciliation would delete the platform row it doesn't recognize as "current", so the two
// services would race each other's rows out of existence regardless of check order.
func TestCheck_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion(t *testing.T) {
	t.Parallel()

	const (
		sharedRef = "nginx:latest"
		digest    = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	)

	queries := newCheckTestDB(t)

	insertCheckSvc(t, queries, "svc-shared-amd64", sharedRef, digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-shared-amd64",
		"task-shared-amd64",
		"svc-shared-amd64",
		"amd64",
		digest,
	)

	insertCheckSvc(t, queries, "svc-shared-arm64", sharedRef, digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-shared-arm64",
		"task-shared-arm64",
		"svc-shared-arm64",
		"arm64",
		digest,
	)

	svcAmd64 := fetchCheckSvc(t, queries, "svc-shared-amd64")
	svcArm64 := fetchCheckSvc(t, queries, "svc-shared-arm64")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err := eng.Check(context.Background(), svcAmd64)
	if err != nil {
		t.Fatalf("Check amd64: %v", err)
	}

	_, err = eng.Check(context.Background(), svcArm64)
	if err != nil {
		t.Fatalf("Check arm64: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), sharedRef, "linux/amd64")
	if getErr != nil {
		t.Errorf(
			"amd64 row should survive svc-shared-arm64's reconciliation, got err=%v",
			getErr,
		)
	}

	_, getErr = queries.GetImageCheck(context.Background(), sharedRef, "linux/arm64")
	if getErr != nil {
		t.Errorf("arm64 row missing after check, got err=%v", getErr)
	}

	// Re-run in the opposite order to confirm the fix isn't order-dependent.
	_, err = eng.Check(context.Background(), svcArm64)
	if err != nil {
		t.Fatalf("re-check arm64: %v", err)
	}

	_, err = eng.Check(context.Background(), svcAmd64)
	if err != nil {
		t.Fatalf("re-check amd64: %v", err)
	}

	_, getErr = queries.GetImageCheck(context.Background(), sharedRef, "linux/amd64")
	if getErr != nil {
		t.Errorf("amd64 row missing after reversed-order check, got err=%v", getErr)
	}

	_, getErr = queries.GetImageCheck(context.Background(), sharedRef, "linux/arm64")
	if getErr != nil {
		t.Errorf(
			"arm64 row should survive svc-shared-amd64's reconciliation, got err=%v",
			getErr,
		)
	}
}

// TestCheck_SharedResolvedRef_SiblingDiscoveryIncomplete_SkipsReconciliation verifies that when a
// sibling service shares this resolvedRef but its own platform set can't be inferred (e.g. it
// currently has no running tasks), reconciliation treats the whole scan as incomplete and deletes
// nothing — rather than deleting a still-relevant platform row just because the sibling that might
// depend on it couldn't be observed this cycle.
func TestCheck_SharedResolvedRef_SiblingDiscoveryIncomplete_SkipsReconciliation(t *testing.T) {
	t.Parallel()

	const (
		sharedRef = "nginx:latest"
		digest    = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	)

	queries := newCheckTestDB(t)

	insertCheckSvc(t, queries, "svc-primary", sharedRef, digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-primary",
		"task-primary",
		"svc-primary",
		"amd64",
		digest,
	)

	// Sibling shares the resolved ref but has no running tasks yet — its platforms can't be
	// inferred, so discovery for this resolvedRef must be treated as incomplete.
	insertCheckSvc(t, queries, "svc-sibling", sharedRef, "", "")

	svcPrimary := fetchCheckSvc(t, queries, "svc-primary")

	// Seed a stale row for a platform that would otherwise look obsolete relative to
	// svc-primary's own amd64 platform.
	seedErr := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:    sharedRef,
		Platform:    "linux/arm64",
		LastCheckAt: time.Now().UTC().Unix(),
	})
	if seedErr != nil {
		t.Fatalf("seed stale arm64 row: %v", seedErr)
	}

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err := eng.Check(context.Background(), svcPrimary)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), sharedRef, "linux/arm64")
	if getErr != nil {
		t.Errorf(
			"arm64 row should survive when sibling discovery is incomplete, got err=%v",
			getErr,
		)
	}
}

// TestResolvePerPlatform_PersistFailure_ReportsNotAllPersisted verifies that when a
// current-platform image_checks upsert fails, resolvePerPlatform reports allPersisted=false —
// the signal Check/CheckForce/CheckAll rely on to skip reconciling that resolved reference this
// cycle, so a failed write is never mistaken for evidence that a platform is no longer current.
func TestResolvePerPlatform_PersistFailure_ReportsNotAllPersisted(t *testing.T) {
	t.Parallel()

	const digest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"

	queries, sqlDB := openReadOnlyToggleDB(t)
	insertCheckSvc(t, queries, "svc-persist-fail", "nginx:latest", digest, "")
	svc := fetchCheckSvc(t, queries, "svc-persist-fail")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	ref, parseErr := image.Parse(svc.ImageRef)
	if parseErr != nil {
		t.Fatalf("parse: %v", parseErr)
	}

	policy := labels.Read(nil, eng.Defaults())
	resolveRef, resolvedRefStr := checkmodel.DetermineResolveRef(svc, &policy, ref)

	baseResult := Result{
		ServiceID:   svc.ServiceID,
		ServiceName: svc.Name,
		ImageRef:    svc.ImageRef,
		ResolvedRef: resolvedRefStr,
		CheckedAt:   time.Now().UTC(),
	}

	infos := []platformInfo{{
		platform:      registry.Platform{OS: "linux", Arch: "amd64"},
		runningDigest: digest,
	}}

	_, pragmaErr := sqlDB.ExecContext(context.Background(), "PRAGMA query_only = ON")
	if pragmaErr != nil {
		t.Fatalf("enable query_only: %v", pragmaErr)
	}

	target := checkmodel.TargetFromService(svc)

	_, allPersisted := eng.resolvePerPlatform(
		context.Background(), &target, &policy, resolveRef, infos, &baseResult,
	)

	if allPersisted {
		t.Error("allPersisted: got true, want false when the underlying upsert fails")
	}
}

// TestPersistCheck_UpsertFailure_ReturnsError verifies persistCheck propagates the upsert error
// instead of only logging it — callers that gate reconciliation on this return value depend on it.
func TestPersistCheck_UpsertFailure_ReturnsError(t *testing.T) {
	t.Parallel()

	queries, sqlDB := openReadOnlyToggleDB(t)
	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.Defaults{})

	_, pragmaErr := sqlDB.ExecContext(context.Background(), "PRAGMA query_only = ON")
	if pragmaErr != nil {
		t.Fatalf("enable query_only: %v", pragmaErr)
	}

	result := &Result{
		ResolvedRef: "nginx:latest",
		CheckedAt:   time.Now().UTC(),
	}

	persistErr := eng.persistCheck(context.Background(), result, "linux/amd64")
	if persistErr == nil {
		t.Error("persistCheck: got nil error, want non-nil when the underlying upsert fails")
	}
}

// errUnexpectedRegistry signals a test's perRegistryClient was asked to resolve a registry it was
// not configured for — a test setup bug, not a scenario under test.
var errUnexpectedRegistry = errors.New("perRegistryClient: unexpected registry")

// perRegistryClient resolves a fixed outcome per registry host, letting a test simulate one
// registry succeeding while another fails within the same CheckAll sweep.
type perRegistryClient struct {
	byRegistry map[string]fakeRegistryClient
}

func (pc *perRegistryClient) ResolveDigest(
	ctx context.Context,
	ref image.Ref,
	platform registry.Platform,
) (registry.RemoteDigest, error) {
	fc, ok := pc.byRegistry[ref.Registry]
	if !ok {
		return registry.RemoteDigest{}, errUnexpectedRegistry
	}

	return fc.ResolveDigest(ctx, ref, platform)
}

// TestCheckAll_OneRegistryFailureDoesNotDisturbAnother locks in images.md §9.10.3: a failing
// registry for one service's image must not affect another service's independently successful
// check against a different registry within the same CheckAll sweep — each service's Result and
// persisted image_checks row must reflect only its own registry's outcome.
func TestCheckAll_OneRegistryFailureDoesNotDisturbAnother(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)

	insertCheckSvc(t, queries, "svc-ok", "ghcr.io/acme/good:latest", "sha256:old", "")
	insertCheckSvc(t, queries, "svc-fail", "quay.io/acme/bad:latest", "sha256:old", "")

	client := &perRegistryClient{byRegistry: map[string]fakeRegistryClient{
		"ghcr.io": {
			remote: registry.RemoteDigest{Digest: "sha256:newgood00000000000000000000000000000"},
		},
		"quay.io": {err: registry.ErrAuthFailed},
	}}

	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	summary, err := eng.CheckAll(context.Background())
	if err != nil {
		t.Fatalf("CheckAll: %v", err)
	}

	var (
		gotOK   *Result
		gotFail *Result
	)

	for idx := range summary.Results {
		switch summary.Results[idx].ServiceID {
		case "svc-ok":
			gotOK = &summary.Results[idx]
		case "svc-fail":
			gotFail = &summary.Results[idx]
		}
	}

	if gotOK == nil || gotFail == nil {
		t.Fatalf("expected results for both services, got: %+v", summary.Results)
	}

	if gotOK.UpdateState != checkmodel.StateUpdateAvailable {
		t.Errorf(
			"svc-ok state: got %q, want %q (unaffected by svc-fail's registry failure)",
			gotOK.UpdateState, checkmodel.StateUpdateAvailable,
		)
	}

	if gotOK.FailureClass != "" {
		t.Errorf("svc-ok FailureClass: got %q, want empty", gotOK.FailureClass)
	}

	if gotFail.UpdateState != checkmodel.StateAuthFailed {
		t.Errorf("svc-fail state: got %q, want %q", gotFail.UpdateState, checkmodel.StateAuthFailed)
	}

	// Persisted rows must independently reflect each service's own outcome, not the other's.
	okCheck, err := queries.GetImageCheck(
		context.Background(),
		"ghcr.io/acme/good:latest",
		"linux/amd64",
	)
	if err != nil {
		t.Fatalf("get svc-ok check: %v", err)
	}

	if !okCheck.RemoteDigest.Valid || okCheck.RemoteDigest.String == "" {
		t.Error("svc-ok persisted row: expected a remote digest, got none")
	}

	if okCheck.FailureClass.Valid {
		t.Errorf(
			"svc-ok persisted row: expected no failure class, got %q",
			okCheck.FailureClass.String,
		)
	}

	failCheck, err := queries.GetImageCheck(
		context.Background(),
		"quay.io/acme/bad:latest",
		"linux/amd64",
	)
	if err != nil {
		t.Fatalf("get svc-fail check: %v", err)
	}

	if !failCheck.FailureClass.Valid ||
		failCheck.FailureClass.String != checkmodel.FailureClassAuth {
		t.Errorf(
			"svc-fail persisted row: FailureClass = %+v, want %q",
			failCheck.FailureClass,
			checkmodel.FailureClassAuth,
		)
	}
}

// TestCheckAll_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion mirrors
// TestCheck_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion but drives the scenario through
// CheckAll, which reconciles once per resolved reference from a platform union precomputed for the
// whole sweep (buildPlatformGroups) instead of each worker reconciling inline — verifying that
// optimization doesn't reintroduce the cross-service deletion bug it replaces.
func TestCheckAll_SharedResolvedRef_DisjointPlatforms_NoCrossDeletion(t *testing.T) {
	t.Parallel()

	const (
		sharedRef = "nginx:latest"
		digest    = "sha256:aaaabbbbccccddddeeeeffffaaaabbbbccccddddeeeeffffaaaabbbbccccdddd"
	)

	queries := newCheckTestDB(t)

	insertCheckSvc(t, queries, "svc-all-amd64", sharedRef, digest, "")
	insertTestNodeAndTask(
		t, queries, "node-all-amd64", "task-all-amd64", "svc-all-amd64", "amd64", digest,
	)

	insertCheckSvc(t, queries, "svc-all-arm64", sharedRef, digest, "")
	insertTestNodeAndTask(
		t, queries, "node-all-arm64", "task-all-arm64", "svc-all-arm64", "arm64", digest,
	)

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err := eng.CheckAll(context.Background())
	if err != nil {
		t.Fatalf("CheckAll: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), sharedRef, "linux/amd64")
	if getErr != nil {
		t.Errorf("amd64 row missing after CheckAll, got err=%v", getErr)
	}

	_, getErr = queries.GetImageCheck(context.Background(), sharedRef, "linux/arm64")
	if getErr != nil {
		t.Errorf("arm64 row missing after CheckAll, got err=%v", getErr)
	}
}

// TestCheckAll_PlatformNoLongerRunning_ReconciledAway proves the CheckAll group-reconciliation
// path (buildPlatformGroups + reconcilePlatformGroup) still deletes genuinely obsolete platform
// rows — the completeness/persistence gates added elsewhere must make reconciliation more
// conservative, not disable it entirely.
func TestCheckAll_PlatformNoLongerRunning_ReconciledAway(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-checkall-migrate"
		digest = "sha256:0000111122223333444455556666777788889999aaaabbbbccccddddeeee00"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-checkall-amd64",
		"task-checkall-amd64",
		svcID,
		"amd64",
		digest,
	)

	// A row left by an earlier scan for a platform this service has no task/node for. Its
	// last_check_at is deliberately well before the sweep starts: CheckAll only deletes rows
	// untouched since the sweep began, so a genuinely stale row has to look stale.
	seedErr := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:    "nginx:latest",
		Platform:    "linux/arm64",
		LastCheckAt: time.Now().UTC().Add(-time.Hour).Unix(),
	})
	if seedErr != nil {
		t.Fatalf("seed stale arm64 row: %v", seedErr)
	}

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err := eng.CheckAll(context.Background())
	if err != nil {
		t.Fatalf("CheckAll: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), "nginx:latest", "linux/arm64")
	if !errors.Is(getErr, sql.ErrNoRows) {
		t.Errorf("stale arm64 row should be reconciled away by CheckAll, got err=%v", getErr)
	}
}

// TestCheck_PartialPlatformInference_SkipsReconciliation covers a service whose task list can't be
// fully resolved to platforms: one task sits on a node with no OS/arch collected yet, so inference
// returns only the platforms it could resolve. That subset must not be treated as the service's
// complete platform set — reconciling against it would delete the check row for the platform the
// unresolved task is actually running.
func TestCheck_PartialPlatformInference_SkipsReconciliation(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-partial-infer"
		digest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-partial-amd64",
		"task-partial-amd64",
		svcID,
		"amd64",
		digest,
	)

	// A second node whose platform data hasn't been collected yet (empty OS/arch), with a running
	// task on it. inferPlatforms can't tell what this task runs, so the inferred set is partial.
	nodeErr := queries.UpsertNode(context.Background(), &db.UpsertNodeParams{
		NodeID: "node-partial-unknown", Hostname: "node-partial-unknown", Role: "worker",
		Availability: "active", Status: "ready", EngineVersion: "27.0.0",
		OS: "", Arch: "",
	})
	if nodeErr != nil {
		t.Fatalf("upsert unknown-platform node: %v", nodeErr)
	}

	taskErr := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       "task-partial-unknown",
		ServiceID:    sql.NullString{String: svcID, Valid: true},
		NodeID:       sql.NullString{String: "node-partial-unknown", Valid: true},
		ImageRef:     "nginx:latest",
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if taskErr != nil {
		t.Fatalf("upsert unknown-platform task: %v", taskErr)
	}

	// The row for the platform the unresolved task is really running on. Reconciliation must not
	// delete it just because inference couldn't see that task's node platform.
	seedErr := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:    "nginx:latest",
		Platform:    "linux/arm64",
		LastCheckAt: time.Now().UTC().Add(-time.Hour).Unix(),
	})
	if seedErr != nil {
		t.Fatalf("seed arm64 row: %v", seedErr)
	}

	svc := fetchCheckSvc(t, queries, svcID)
	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), "nginx:latest", "linux/arm64")
	if getErr != nil {
		t.Errorf(
			"arm64 row should survive when a running task's platform couldn't be resolved, got err=%v",
			getErr,
		)
	}
}

// TestInferPlatforms_UnresolvableTask_ReportsIncomplete pins the completeness contract directly:
// a task whose node platform can't be resolved must flip the completeness flag even though the
// other tasks resolve fine and no error is returned.
func TestInferPlatforms_UnresolvableTask_ReportsIncomplete(t *testing.T) {
	t.Parallel()

	const svcID = "svc-infer-complete"

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", "", "")
	insertTestNodeAndTask(t, queries, "node-infer-amd64", "task-infer-amd64", svcID, "amd64", "")

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.Defaults{})

	infos, complete, err := eng.inferPlatforms(context.Background(), svcID)
	if err != nil {
		t.Fatalf("inferPlatforms: %v", err)
	}

	if !complete {
		t.Fatal("complete: got false with every task resolvable, want true")
	}

	if len(infos) != 1 {
		t.Fatalf("infos: got %d platforms, want 1", len(infos))
	}

	// Add a running task with no node ID at all — nothing can resolve its platform.
	taskErr := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       "task-infer-nonode",
		ServiceID:    sql.NullString{String: svcID, Valid: true},
		ImageRef:     "nginx:latest",
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if taskErr != nil {
		t.Fatalf("upsert node-less task: %v", taskErr)
	}

	_, complete, err = eng.inferPlatforms(context.Background(), svcID)
	if err != nil {
		t.Fatalf("inferPlatforms after node-less task: %v", err)
	}

	if complete {
		t.Error("complete: got true with an unresolvable running task, want false")
	}
}

// TestCheckAll_GatedService_KeepsItsDefaultPlatformRow covers a policy-gated (digest-pinned)
// service that runs on arm64: it records a single default linux/amd64 row regardless of where it
// runs. Reconciliation unions the platforms each check actually wrote, so that freshly written row
// must survive the very sweep that produced it — an earlier design unioned inferred running
// platforms instead (arm64), which deleted the row immediately after writing it.
func TestCheckAll_GatedService_KeepsItsDefaultPlatformRow(t *testing.T) {
	t.Parallel()

	const (
		svcID     = "svc-gated-arm64"
		pinnedRef = "nginx@sha256:3333333333333333333333333333333333333333333333333333333333333333"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, pinnedRef, "", "")
	insertTestNodeAndTask(t, queries, "node-gated-arm64", "task-gated-arm64", svcID, "arm64", "")

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.Defaults{})

	_, err := eng.CheckAll(context.Background())
	if err != nil {
		t.Fatalf("CheckAll: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), pinnedRef, "linux/amd64")
	if getErr != nil {
		t.Errorf(
			"the default-platform row a gated service just wrote must survive its own sweep, got err=%v",
			getErr,
		)
	}
}

// TestCheck_GatedSibling_KeepsItsDefaultPlatformRow is the inline-path counterpart to
// TestCheckAll_GatedService_KeepsItsDefaultPlatformRow: a floating service reconciling its resolved
// reference must account for a policy-gated sibling by the default-platform row that sibling really
// writes, not by the platforms it happens to run on — otherwise it deletes the sibling's row.
func TestCheck_GatedSibling_KeepsItsDefaultPlatformRow(t *testing.T) {
	t.Parallel()

	const (
		sharedRef = "nginx:latest"
		digest    = "sha256:5555555555555555555555555555555555555555555555555555555555555555"
	)

	queries := newCheckTestDB(t)

	// Floating service, running on arm64 only.
	insertCheckSvc(t, queries, "svc-floating", sharedRef, digest, "")
	insertTestNodeAndTask(
		t, queries, "node-floating-arm64", "task-floating-arm64", "svc-floating", "arm64", digest,
	)

	// Sibling resolving to the same reference but update-disabled, so it records a single
	// linux/amd64 row even though it too runs on arm64.
	insertCheckSvc(t, queries, "svc-gated", sharedRef, digest, `{"runhold.update":"disabled"}`)
	insertTestNodeAndTask(
		t, queries, "node-gated-arm64b", "task-gated-arm64b", "svc-gated", "arm64", digest,
	)

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	svcGated := fetchCheckSvc(t, queries, "svc-gated")

	_, err := eng.Check(context.Background(), svcGated)
	if err != nil {
		t.Fatalf("Check gated: %v", err)
	}

	svcFloating := fetchCheckSvc(t, queries, "svc-floating")

	_, err = eng.Check(context.Background(), svcFloating)
	if err != nil {
		t.Fatalf("Check floating: %v", err)
	}

	_, getErr := queries.GetImageCheck(context.Background(), sharedRef, "linux/amd64")
	if getErr != nil {
		t.Errorf(
			"the gated sibling's default-platform row must survive the floating service's reconciliation, got err=%v",
			getErr,
		)
	}

	_, getErr = queries.GetImageCheck(context.Background(), sharedRef, "linux/arm64")
	if getErr != nil {
		t.Errorf("the floating service's arm64 row is missing, got err=%v", getErr)
	}
}

// TestReconcile_RowRefreshedBetweenListAndDelete_NotDeleted closes the read-then-delete race: the
// row is genuinely stale when reconciliation lists it, so it is selected for deletion, but a
// concurrent check refreshes it before the delete runs. Deciding staleness in Go and then deleting
// unconditionally would discard that fresh state; the delete re-checks last_check_at itself, so the
// refreshed row survives.
func TestReconcile_RowRefreshedBetweenListAndDelete_NotDeleted(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-toctou"
		digest = "sha256:6666666666666666666666666666666666666666666666666666666666666666"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-toctou-amd64",
		"task-toctou-amd64",
		svcID,
		"amd64",
		digest,
	)

	// Stale when listed: old timestamp, and no service runs arm64, so reconciliation will select
	// it for deletion.
	seedErr := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:    "nginx:latest",
		Platform:    "linux/arm64",
		LastCheckAt: time.Now().UTC().Add(-time.Hour).Unix(),
	})
	if seedErr != nil {
		t.Fatalf("seed stale arm64 row: %v", seedErr)
	}

	racing := &refreshOnListQueries{
		Queries:         queries,
		refreshRef:      "nginx:latest",
		refreshPlatform: "linux/arm64",
		refreshed:       make(chan struct{}),
	}

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(racing, client, eventbus.New(), labels.Defaults{})

	_, err := eng.CheckAll(context.Background())
	if err != nil {
		t.Fatalf("CheckAll: %v", err)
	}

	select {
	case <-racing.refreshed:
	default:
		t.Fatal("the concurrent refresh never ran — the test never reached the race it covers")
	}

	row, getErr := queries.GetImageCheck(context.Background(), "nginx:latest", "linux/arm64")
	if getErr != nil {
		t.Fatalf("row refreshed between list and delete must survive, got err=%v", getErr)
	}

	if !row.RemoteDigest.Valid || row.RemoteDigest.String != "sha256:refreshedconcurrently" {
		t.Errorf(
			"surviving row should hold the concurrently refreshed state, got remote_digest=%v",
			row.RemoteDigest,
		)
	}
}

// TestCheckAll_ConcurrentlyWrittenRow_NotDeleted covers a row persisted while a sweep is running,
// for a service the sweep's snapshot never saw. It contributes nothing to the platform union, so
// only the sweep-start fence keeps it alive: rows touched since the sweep began are never deleted.
func TestCheckAll_ConcurrentlyWrittenRow_NotDeleted(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-fence"
		digest = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(
		t,
		queries,
		"node-fence-amd64",
		"task-fence-amd64",
		svcID,
		"amd64",
		digest,
	)

	// Stands in for a row a concurrent Check wrote mid-sweep: current timestamp, platform outside
	// this sweep's union. A row from before the sweep would be deleted; this one must not be.
	blockingClient := &blockingRegistryClient{
		remote:  registry.RemoteDigest{Digest: digest},
		release: make(chan struct{}),
		entered: make(chan struct{}, 1),
	}
	eng := New(queries, blockingClient, eventbus.New(), labels.Defaults{})

	done := make(chan error, 1)

	go func() {
		_, sweepErr := eng.CheckAll(context.Background())
		done <- sweepErr
	}()

	<-blockingClient.entered

	writeErr := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:    "nginx:latest",
		Platform:    "linux/arm64",
		LastCheckAt: time.Now().UTC().Unix(),
	})
	if writeErr != nil {
		t.Fatalf("concurrent write: %v", writeErr)
	}

	close(blockingClient.release)

	sweepErr := <-done
	if sweepErr != nil {
		t.Fatalf("CheckAll: %v", sweepErr)
	}

	_, getErr := queries.GetImageCheck(context.Background(), "nginx:latest", "linux/arm64")
	if getErr != nil {
		t.Errorf("row written during the sweep must survive it, got err=%v", getErr)
	}
}

// TestCheck_MultiPlatform covers how a service running on several platforms aggregates its
// per-platform answers into one state.
func TestCheck_MultiPlatform(t *testing.T) {
	t.Parallel()

	const (
		digestD   = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
		digestE   = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
		digestF   = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
		digestAmd = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		digestArm = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	)

	type platformTask struct {
		nodeID, taskID, arch, runningDigest string
	}

	cases := []struct {
		name       string
		svcID      string
		svcDigest  string
		tasks      []platformTask
		byPlatform map[string]fakeRegistryClient
		wantState  string
		failMsg    string
	}{
		{
			// auth-failed has higher priority than current → aggregate must be auth-failed.
			name:      "WorstStateWins",
			svcID:     "svc-multi-worst",
			svcDigest: digestD,
			tasks: []platformTask{
				{"node-amd64", "task-amd64", "amd64", ""},
				{"node-arm64", "task-arm64", "arm64", ""},
			},
			byPlatform: map[string]fakeRegistryClient{
				"linux/amd64": {remote: registry.RemoteDigest{Digest: digestD}}, // current
				"linux/arm64": {err: registry.ErrAuthFailed},                    // auth-failed
			},
			wantState: checkmodel.StateAuthFailed,
			failMsg:   "state: got %q, want %q",
		},
		{
			// update-available has higher priority than current → aggregate must be update-available.
			name:      "UpdateAvailableWins",
			svcID:     "svc-multi-update",
			svcDigest: digestE,
			tasks: []platformTask{
				{"node2-amd64", "task2-amd64", "amd64", ""},
				{"node2-arm64", "task2-arm64", "arm64", ""},
			},
			byPlatform: map[string]fakeRegistryClient{
				"linux/amd64": {remote: registry.RemoteDigest{Digest: digestE}}, // current
				"linux/arm64": {remote: registry.RemoteDigest{Digest: digestF}}, // update-available
			},
			wantState: checkmodel.StateUpdateAvailable,
			failMsg:   "state: got %q, want %q",
		},
		{
			// PerPlatformDigest verifies that each platform's remote digest is compared against that
			// platform's own task running digest rather than the service-level digest. Without
			// per-platform digest comparison, a service where amd64 and arm64 run different digests
			// would produce false update-available states.
			//
			// The service-level digest is the amd64 one, but arm64 runs a legitimately different
			// digest, and the remote returns the same digest each platform currently runs, so both
			// are current. Without per-platform comparison arm64 would be compared against the
			// service-level digest and would incorrectly return update-available.
			name:      "PerPlatformDigest",
			svcID:     "svc-multi-perplat",
			svcDigest: digestAmd,
			tasks: []platformTask{
				{"pp-amd64", "pp-task-amd64", "amd64", digestAmd},
				{"pp-arm64", "pp-task-arm64", "arm64", digestArm},
			},
			byPlatform: map[string]fakeRegistryClient{
				"linux/amd64": {remote: registry.RemoteDigest{Digest: digestAmd}},
				"linux/arm64": {remote: registry.RemoteDigest{Digest: digestArm}},
			},
			wantState: checkmodel.StateCurrent,
			failMsg:   "state: got %q, want %q — arm64 digest likely compared against wrong running digest",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := newCheckTestDB(t)
			insertCheckSvc(t, queries, tc.svcID, "nginx:latest", tc.svcDigest, "")

			for _, task := range tc.tasks {
				insertTestNodeAndTask(
					t,
					queries,
					task.nodeID,
					task.taskID,
					tc.svcID,
					task.arch,
					task.runningDigest,
				)
			}

			svc := fetchCheckSvc(t, queries, tc.svcID)

			client := &perPlatformFakeClient{byPlatform: tc.byPlatform}
			eng := New(queries, client, eventbus.New(), labels.Defaults{})

			result, err := eng.Check(context.Background(), svc)
			if err != nil {
				t.Fatalf("Check: %v", err)
			}

			if result.UpdateState != tc.wantState {
				t.Errorf(tc.failMsg, result.UpdateState, tc.wantState)
			}
		})
	}
}

func TestCheck_ConfigDefaultPolicy_SourceReportedAsConfig(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-cfg-default", "nginx:latest", "sha256:old", "")
	svc := fetchCheckSvc(t, queries, "svc-cfg-default")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{Update: labels.UpdateMonitorOnly})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateMonitor {
		t.Errorf("state: got %q, want %q", result.UpdateState, checkmodel.StateMonitor)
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

// TestUpsertImageCheck_AnonymousLifecycle verifies image_checks.anonymous is set on an
// anonymous success, preserved through a subsequent failure (not reset to false), and
// cleared once a later check succeeds with a matched credential (images.md §9.10.2).
func TestUpsertImageCheck_AnonymousLifecycle(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	const (
		imageRef = "ghcr.io/org/app:latest"
		platform = "linux/amd64"
	)

	now := time.Now().UTC().Unix()

	// Step 1: an anonymous success sets anonymous = true.
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      imageRef,
		Platform:      platform,
		RemoteDigest:  sql.NullString{String: "sha256:anon1111", Valid: true},
		LastCheckAt:   now,
		LastSuccessAt: sql.NullInt64{Int64: now, Valid: true},
		Anonymous:     true,
	})
	if err != nil {
		t.Fatalf("upsert anonymous success: %v", err)
	}

	row, err := queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("get check: %v", err)
	}

	if !row.Anonymous {
		t.Fatal("anonymous: got false after anonymous success, want true")
	}

	// Step 2: a failure must not reset anonymous — it only reflects the last success.
	failNow := now + 60

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      imageRef,
		Platform:      platform,
		FailureClass:  sql.NullString{String: "transport", Valid: true},
		FailureDetail: sql.NullString{String: "connection reset", Valid: true},
		LastCheckAt:   failNow,
		Anonymous:     false, // irrelevant on a failed check; must be ignored, not applied
	})
	if err != nil {
		t.Fatalf("upsert failure: %v", err)
	}

	row, err = queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("get check after failure: %v", err)
	}

	if !row.Anonymous {
		t.Error(
			"anonymous: got false after a failed check, want true (preserved from last success)",
		)
	}

	// Step 3: a later credentialed success clears anonymous.
	credNow := failNow + 60

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      imageRef,
		Platform:      platform,
		RemoteDigest:  sql.NullString{String: "sha256:cred2222", Valid: true},
		LastCheckAt:   credNow,
		LastSuccessAt: sql.NullInt64{Int64: credNow, Valid: true},
		Anonymous:     false,
	})
	if err != nil {
		t.Fatalf("upsert credentialed success: %v", err)
	}

	row, err = queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("get check after credentialed success: %v", err)
	}

	if row.Anonymous {
		t.Error("anonymous: got true after a credentialed success, want false (cleared)")
	}
}

// countingRegistryClient answers every resolution the same way and counts how many it was asked.
type countingRegistryClient struct {
	fakeRegistryClient

	mu    sync.Mutex
	calls int
}

func (cc *countingRegistryClient) ResolveDigest(
	ctx context.Context,
	ref image.Ref,
	platform registry.Platform,
) (registry.RemoteDigest, error) {
	cc.mu.Lock()
	cc.calls++
	cc.mu.Unlock()

	return cc.fakeRegistryClient.ResolveDigest(ctx, ref, platform)
}

// TestCheckTargets_AsksEachQuestionOnce: containers that ask the same question — reference,
// platform, policy and running digest — are one registry call however many there are, which is
// what keeps a refusing registry from being hit once per container. Each still gets its own
// answer, in order and under its own identity, and one whose reference will not parse carries its
// error instead.
func TestCheckTargets_AsksEachQuestionOnce(t *testing.T) {
	t.Parallel()

	const (
		running = "sha256:running0000000000000000000000000000000000000000000000000000000"
		other   = "sha256:other000000000000000000000000000000000000000000000000000000000"
	)

	queries := newCheckTestDB(t)
	client := &countingRegistryClient{
		fakeRegistryClient: fakeRegistryClient{err: registry.ErrAuthFailed},
	}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	target := func(id, digest string) checkmodel.CheckTarget {
		return checkmodel.CheckTarget{
			ID:            id,
			Name:          id,
			ImageRef:      "ghcr.io/acme/app:latest",
			RunningDigest: digest,
			Platforms: []checkmodel.TargetPlatform{{
				Platform:      registry.Platform{OS: "linux", Arch: "amd64"},
				RunningDigest: digest,
			}},
			PlatformsComplete: true,
		}
	}

	targets := []checkmodel.CheckTarget{
		target("ctr-a", running),
		target("ctr-b", running),
		target("ctr-c", other),
		{ID: "ctr-bad", ImageRef: "::not a ref::"},
	}

	checks, err := eng.CheckTargets(context.Background(), targets)
	if err != nil {
		t.Fatalf("CheckTargets: %v", err)
	}

	if len(checks) != len(targets) {
		t.Fatalf("got %d answers, want %d", len(checks), len(targets))
	}

	for idx, id := range []string{"ctr-a", "ctr-b", "ctr-c"} {
		if checks[idx].Result.ServiceID != id || checks[idx].Err != nil {
			t.Errorf("answer %d = %s (err %v), want %s with no error",
				idx, checks[idx].Result.ServiceID, checks[idx].Err, id)
		}

		if checks[idx].Result.UpdateState != checkmodel.StateAuthFailed {
			t.Errorf("%s state = %q, want %q", id, checks[idx].Result.UpdateState,
				checkmodel.StateAuthFailed)
		}
	}

	if checks[3].Err == nil || checks[3].Result.ServiceID != "ctr-bad" {
		t.Errorf("ctr-bad = %+v, want its own parse error", checks[3])
	}

	// ctr-a and ctr-b are one question; ctr-c runs another digest and is a second.
	if client.calls != 2 {
		t.Errorf("registry calls = %d, want 2", client.calls)
	}
}

// TestCheckTargets_LeavesOtherPlatformsRowsAlone: CheckTargets sweeps only the targets it was
// handed. A Swarm service sharing the reference on a platform none of them runs keeps its row —
// a partial sweep cannot know that platform is obsolete, so it must not reconcile it away.
func TestCheckTargets_LeavesOtherPlatformsRowsAlone(t *testing.T) {
	t.Parallel()

	const ref = "ghcr.io/acme/app:latest"

	queries := newCheckTestDB(t)

	err := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      ref,
		Platform:      "linux/arm64",
		RemoteDigest:  sql.NullString{String: "sha256:servicearm64", Valid: true},
		LastCheckAt:   time.Now().UTC().Add(-time.Hour).Unix(),
		LastSuccessAt: sql.NullInt64{Int64: time.Now().UTC().Add(-time.Hour).Unix(), Valid: true},
	})
	if err != nil {
		t.Fatalf("seed the service's arm64 row: %v", err)
	}

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:remote"}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err = eng.CheckTargets(context.Background(), []checkmodel.CheckTarget{{
		ID:       "ctr-amd64",
		ImageRef: ref,
		Platforms: []checkmodel.TargetPlatform{{
			Platform: registry.Platform{OS: "linux", Arch: "amd64"},
		}},
		PlatformsComplete: true,
	}})
	if err != nil {
		t.Fatalf("CheckTargets: %v", err)
	}

	_, err = queries.GetImageCheck(context.Background(), ref, "linux/arm64")
	if err != nil {
		t.Errorf("the service's arm64 row is gone after a container-only sweep: %v", err)
	}

	_, err = queries.GetImageCheck(context.Background(), ref, "linux/amd64")
	if err != nil {
		t.Errorf("the container's own amd64 row was not written: %v", err)
	}
}

// TestCheckByRef_ChecksEverySpellingOfTheImage: the Images tab's Check action names its row's base
// reference. A stack service whose spec reads tag@digest runs that image, so it is checked — under
// its own reference — and a service on another tag is not.
func TestCheckByRef_ChecksEverySpellingOfTheImage(t *testing.T) {
	t.Parallel()

	const digest = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000"

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-stack", "ghcr.io/acme/app:stable@"+digest, digest, "")
	insertCheckSvc(t, queries, "svc-other-tag", "ghcr.io/acme/app:edge", digest, "")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: digest}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	results, err := eng.CheckByRef(context.Background(), "ghcr.io/acme/app:stable")
	if err != nil {
		t.Fatalf("CheckByRef: %v", err)
	}

	if len(results) != 1 || results[0].ServiceID != "svc-stack" {
		t.Fatalf("results = %+v, want the stack service alone", results)
	}

	if results[0].ImageRef != "ghcr.io/acme/app:stable@"+digest {
		t.Errorf("checked %q, want the service's own reference", results[0].ImageRef)
	}
}

// TestCheckForce_DisabledOutranksASemverPin: the force path restores the gate it bypassed, and that
// gate is the one the scheduled check reports. A disabled label on a semver-looking tag is the
// disabled gate, so a forced refresh is recorded as overriding the label, not a pin.
func TestCheckForce_DisabledOutranksASemverPin(t *testing.T) {
	t.Parallel()

	const remote = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

	cases := []struct {
		name       string
		labelsJSON string
		wantState  string
	}{
		{"disabled", `{"runhold.update":"disabled"}`, checkmodel.StateMonitor},
		{"monitor_only", `{"runhold.update":"monitor-only"}`, checkmodel.StateSemverPinned},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := newCheckTestDB(t)
			insertCheckSvc(t, queries, "svc-force", "busybox:1.36", "", tc.labelsJSON)

			client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: remote}}
			eng := New(queries, client, eventbus.New(), labels.Defaults{})

			result, err := eng.CheckForce(
				context.Background(),
				fetchCheckSvc(t, queries, "svc-force"),
			)
			if err != nil {
				t.Fatalf("CheckForce: %v", err)
			}

			if result.UpdateState != tc.wantState {
				t.Errorf("state = %q, want %q", result.UpdateState, tc.wantState)
			}

			if result.RemoteDigest != remote {
				t.Errorf(
					"remote digest = %q, want the forced resolution's %q",
					result.RemoteDigest,
					remote,
				)
			}
		})
	}
}
