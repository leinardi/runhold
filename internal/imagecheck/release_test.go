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
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/testsync"
)

// releaseWaitTimeout bounds how long a test waits for a goroutine to catch up.
const releaseWaitTimeout = 2 * time.Second

// fakeTagLister answers with a fixed tag list, counting the calls so a test can tell a fetch from
// a cache hit, and can be made to block or fail.
type fakeTagLister struct {
	tags  []string
	err   error
	block chan struct{}

	calls atomic.Int64
}

func (ftl *fakeTagLister) ListTags(ctx context.Context, _ image.Ref) ([]string, error) {
	ftl.calls.Add(1)

	if ftl.block != nil {
		select {
		case <-ftl.block:
		case <-ctx.Done():
			//nolint:wrapcheck // the fake mirrors what a canceled listing returns
			return nil, ctx.Err()
		}
	}

	if ftl.err != nil {
		return nil, ftl.err
	}

	return ftl.tags, nil
}

var (
	errTagListUnavailable = errors.New("registry says no")
	errReleaseWriteFailed = errors.New("release persistence unavailable")
)

// failingReleaseQueries is a Queries whose release-detection writes all fail, and whose digest
// half is the real thing. It is how the persistence limb of the D4 separation is tested: what
// release detection cannot store must not disturb what a digest check answers.
type failingReleaseQueries struct {
	*db.Queries
}

func (failingReleaseQueries) UpsertImageTagList(
	context.Context,
	*db.UpsertImageTagListParams,
) error {
	return errReleaseWriteFailed
}

func (failingReleaseQueries) UpsertImageReleaseCheck(
	context.Context,
	*db.UpsertImageReleaseCheckParams,
) error {
	return errReleaseWriteFailed
}

func (failingReleaseQueries) DeleteImageReleaseChecksNotIn(
	context.Context,
	[]string,
	int64,
) error {
	return errReleaseWriteFailed
}

// releaseEngine builds an engine with a real database, a fake registry and a fake tag lister.
func releaseEngine(t *testing.T, lister registry.TagLister) (*Engine, *db.Queries, *eventbus.Bus) {
	t.Helper()

	queries := newCheckTestDB(t)
	bus := eventbus.New()
	eng := New(queries, &fakeRegistryClient{}, bus, labels.Defaults{})

	if lister != nil {
		eng.SetTagLister(lister)
	}

	return eng, queries, bus
}

// releaseRow reads one persisted release row.
func releaseRow(t *testing.T, queries *db.Queries, ref string) *db.ImageReleaseCheck {
	t.Helper()

	row, err := queries.GetImageReleaseCheck(context.Background(), ref)
	if err != nil {
		t.Fatalf("get release check %q: %v", ref, err)
	}

	return row
}

// collectReleaseEvents subscribes to the bus and returns everything published as release.detected.
func collectReleaseEvents(t *testing.T, bus *eventbus.Bus) func() []ReleaseEvent {
	t.Helper()

	sub := bus.Subscribe()
	t.Cleanup(sub.Unsubscribe)

	var (
		mu     sync.Mutex
		events []ReleaseEvent
	)

	go func() {
		for evt := range sub.C() {
			if evt.Type != eventbus.EventReleaseDetected {
				continue
			}

			batch, ok := evt.Payload.([]ReleaseEvent)
			if !ok {
				continue
			}

			mu.Lock()

			events = append(events, batch...)
			mu.Unlock()
		}
	}()

	return func() []ReleaseEvent {
		mu.Lock()
		defer mu.Unlock()

		return append([]ReleaseEvent(nil), events...)
	}
}

// TestCheckReleases_DetectsNewerRelease is the happy path end to end: the repository's tags are
// fetched once, the highest kind decides the status, the row is written, and the detection is
// published for the notifier to route.
func TestCheckReleases_DetectsNewerRelease(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "1.2.4", "1.3.0", "2.0.0", "latest"}}
	eng, queries, bus := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	events := collectReleaseEvents(t, bus)

	sum, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("CheckReleases: %v", err)
	}

	if sum.Checked != 1 || sum.MajorAvailable != 1 {
		t.Fatalf("summary = %+v, want one checked reference with a major available", sum)
	}

	row := releaseRow(t, queries, "nginx:1.2.3")

	if row.Status != checkmodel.ReleaseStatusMajorAvailable {
		t.Errorf("status = %q, want %q", row.Status, checkmodel.ReleaseStatusMajorAvailable)
	}

	if row.LatestMajor.String != "2.0.0" || row.LatestMinor.String != "1.3.0" ||
		row.LatestPatch.String != "1.2.4" {
		t.Errorf(
			"latest = major %q minor %q patch %q, want 2.0.0 / 1.3.0 / 1.2.4",
			row.LatestMajor.String, row.LatestMinor.String, row.LatestPatch.String,
		)
	}

	if row.Repository != "index.docker.io/library/nginx" {
		t.Errorf("repository = %q, want the canonical host form", row.Repository)
	}

	var candidates []ReleaseCandidate

	err = json.Unmarshal([]byte(row.CandidatesJSON), &candidates)
	if err != nil {
		t.Fatalf("decode candidates: %v", err)
	}

	if len(candidates) != 3 || candidates[0].Tag != "2.0.0" {
		t.Errorf("candidates = %+v, want three, newest first", candidates)
	}

	// Detection never writes the delivery watermark: the notifier does, once it has delivered.
	if row.NotifiedMajor.Valid {
		t.Error("detection advanced the delivery watermark")
	}

	testsync.WaitFor(
		t,
		releaseWaitTimeout,
		"a release event to be published",
		func() bool { return len(events()) > 0 },
	)

	published := events()
	if published[0].Kind != db.ReleaseKindMajor || published[0].LatestTag != "2.0.0" {
		t.Errorf("published %+v, want a major detection for 2.0.0", published[0])
	}

	if len(published[0].Targets) != 1 || published[0].Targets[0].ID != "svc-a" {
		t.Errorf("targets = %+v, want the service that runs it", published[0].Targets)
	}
}

// TestCheckReleases_ReusesTheTagListWithinTheTTL proves one answer serves every reference into a
// repository, and that a second pass inside the TTL asks the registry nothing.
func TestCheckReleases_ReusesTheTagListWithinTheTTL(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")
	insertCheckSvc(t, queries, "svc-b", "nginx:2.0.0", "", "")

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}

	if got := lister.calls.Load(); got != 1 {
		t.Fatalf("tag-list fetches = %d, want 1 — two references share one repository", got)
	}

	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}

	if got := lister.calls.Load(); got != 1 {
		t.Errorf("tag-list fetches after a second pass = %d, want 1 (still inside the TTL)", got)
	}
}

// TestCheckReleases_RefetchesOnceTheTTLExpires ages the stored fetch rather than the clock: the
// TTL is what stops release detection crawling every repository on every pass, so an expired one
// must actually refetch.
func TestCheckReleases_RefetchesOnceTheTTLExpires(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
	eng, queries, _ := releaseEngine(t, lister)
	eng.SetReleaseCheckInterval(time.Hour)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}

	aged := time.Now().UTC().Add(-2 * time.Hour).Unix()

	err = queries.UpsertImageTagList(context.Background(), &db.UpsertImageTagListParams{
		Repository:    "index.docker.io/library/nginx",
		TagsJson:      sql.NullString{String: `["1.2.3","2.0.0"]`, Valid: true},
		FetchedAt:     aged,
		LastSuccessAt: sql.NullInt64{Int64: aged, Valid: true},
	})
	if err != nil {
		t.Fatalf("age the stored tag list: %v", err)
	}

	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}

	if got := lister.calls.Load(); got != 2 {
		t.Errorf("tag-list fetches = %d, want 2 — an expired list must be refetched", got)
	}
}

// TestCheckReleasesForRefs_ForceBypassesTheTTL covers the targeted form: an operator asking for a
// check now is asking Runhold to look now, not to repeat a cached answer.
func TestCheckReleasesForRefs_ForceBypassesTheTTL(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("seed pass: %v", err)
	}

	ref := "nginx:1.2.3"

	cached, err := eng.CheckReleasesForRefs(context.Background(), []string{ref}, false)
	if err != nil {
		t.Fatalf("cached targeted check: %v", err)
	}

	if len(cached) != 1 || cached[0].Status != checkmodel.ReleaseStatusMajorAvailable {
		t.Fatalf("targeted results = %+v, want one major-available", cached)
	}

	if got := lister.calls.Load(); got != 1 {
		t.Errorf("fetches without force = %d, want 1", got)
	}

	_, err = eng.CheckReleasesForRefs(context.Background(), []string{ref}, true)
	if err != nil {
		t.Fatalf("forced targeted check: %v", err)
	}

	if got := lister.calls.Load(); got != 2 {
		t.Errorf("fetches with force = %d, want 2", got)
	}
}

// TestCheckReleasesForRefs_LeavesUntrackedRowsAlone: the targeted form saw only what it was asked
// about, so it has no basis for deciding what nothing runs any more.
func TestCheckReleasesForRefs_LeavesUntrackedRowsAlone(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	err := queries.UpsertImageReleaseCheck(context.Background(), &db.UpsertImageReleaseCheckParams{
		ImageRef:       "other:1.0.0",
		Repository:     "index.docker.io/library/other",
		RunningTag:     "1.0.0",
		Status:         checkmodel.ReleaseStatusNone,
		CandidatesJSON: "[]",
		CheckedAt:      time.Now().UTC().Unix(),
	})
	if err != nil {
		t.Fatalf("seed unrelated row: %v", err)
	}

	_, err = eng.CheckReleasesForRefs(
		context.Background(),
		[]string{"nginx:1.2.3"},
		false,
	)
	if err != nil {
		t.Fatalf("targeted check: %v", err)
	}

	_ = releaseRow(t, queries, "other:1.0.0")
}

// TestCheckReleases_ReconcilesUntrackedRefs is the other half: a full pass does know what is
// tracked, so a reference nothing runs any more loses its row.
func TestCheckReleases_ReconcilesUntrackedRefs(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3"}}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	err := queries.UpsertImageReleaseCheck(context.Background(), &db.UpsertImageReleaseCheckParams{
		ImageRef:       "gone:1.0.0",
		Repository:     "index.docker.io/library/gone",
		RunningTag:     "1.0.0",
		Status:         checkmodel.ReleaseStatusNone,
		CandidatesJSON: "[]",
		CheckedAt:      time.Now().UTC().Add(-time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("seed departed row: %v", err)
	}

	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("CheckReleases: %v", err)
	}

	_, err = queries.GetImageReleaseCheck(context.Background(), "gone:1.0.0")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("departed row: got %v, want it removed", err)
	}
}

// TestCheckReleases_StatusVocabulary covers the answers that are facts about the repository or the
// reference rather than a version comparison.
func TestCheckReleases_StatusVocabulary(t *testing.T) {
	const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	tests := []struct {
		name       string
		imageRef   string
		want       string
		wantLister bool
	}{
		{
			// No version question, so no repository listing: the answer is the same whatever the
			// registry publishes.
			name:     "a floating tag is not a version this scheme reads",
			imageRef: "nginx:latest",
			want:     checkmodel.ReleaseStatusSchemeNotUnderstood,
		},
		{
			name:     "a digest-only reference has no version to compare",
			imageRef: "nginx@" + digest,
			want:     checkmodel.ReleaseStatusDigestPinned,
		},
		{
			name:       "a repository with nothing newer",
			imageRef:   "nginx:2.0.0",
			want:       checkmodel.ReleaseStatusNone,
			wantLister: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
			eng, queries, _ := releaseEngine(t, lister)

			insertCheckSvc(t, queries, "svc-a", tc.imageRef, "", "")

			sum, err := eng.CheckReleases(context.Background())
			if err != nil {
				t.Fatalf("CheckReleases: %v", err)
			}

			if len(sum.Results) != 1 {
				t.Fatalf("results = %+v, want one", sum.Results)
			}

			if sum.Results[0].Status != tc.want {
				t.Errorf("status = %q, want %q", sum.Results[0].Status, tc.want)
			}

			fetched := lister.calls.Load() > 0
			if fetched != tc.wantLister {
				t.Errorf("tag list fetched = %v, want %v", fetched, tc.wantLister)
			}
		})
	}
}

// TestCheckReleases_FailureIsRecordedAndBacksOff: a repository Runhold could not list is
// check-failed, which is not the same claim as none, and it is left alone until its retry time
// rather than asked again by the next pass.
func TestCheckReleases_FailureIsRecordedAndBacksOff(t *testing.T) {
	lister := &fakeTagLister{err: errTagListUnavailable}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}

	row := releaseRow(t, queries, "nginx:1.2.3")
	if row.Status != checkmodel.ReleaseStatusCheckFailed {
		t.Errorf("status = %q, want %q", row.Status, checkmodel.ReleaseStatusCheckFailed)
	}

	if row.LastSuccessAt.Valid {
		t.Error("a failed check recorded a success")
	}

	list, err := queries.GetImageTagList(context.Background(), "index.docker.io/library/nginx")
	if err != nil {
		t.Fatalf("get tag list: %v", err)
	}

	if !list.NextAttemptAt.Valid || list.NextAttemptAt.Int64 <= time.Now().UTC().Unix() {
		t.Errorf("next_attempt_at = %v, want a future retry time", list.NextAttemptAt)
	}

	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}

	if got := lister.calls.Load(); got != 1 {
		t.Errorf("fetches = %d, want 1 — a failing repository is left alone until its retry", got)
	}
}

// TestCheckReleases_SkipsDisabledTargets: a target whose release policy is off, or whose update
// policy is disabled, has asked not to be told. Asking the registry anyway would spend a
// rate-limit budget on an answer nobody will see.
func TestCheckReleases_SkipsDisabledTargets(t *testing.T) {
	tests := []struct {
		name   string
		labels string
	}{
		{"release checks off", `{"runhold.release-check":"off"}`},
		{"updates disabled", `{"runhold.update":"disabled"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
			eng, queries, _ := releaseEngine(t, lister)

			insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", tc.labels)

			sum, err := eng.CheckReleases(context.Background())
			if err != nil {
				t.Fatalf("CheckReleases: %v", err)
			}

			if sum.Checked != 0 {
				t.Errorf("checked = %d, want 0", sum.Checked)
			}

			if got := lister.calls.Load(); got != 0 {
				t.Errorf("tag-list fetches = %d, want 0", got)
			}
		})
	}
}

// TestCheckReleases_PublishesUntilTheWatermarkMoves is the delivery-gated contract from the
// emitter's side: publishing proves only that the bus accepted the event, so the same detection is
// re-published on every pass until the notifier records a delivery — and a higher release is
// published again even after one was.
func TestCheckReleases_PublishesUntilTheWatermarkMoves(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
	eng, queries, bus := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	events := collectReleaseEvents(t, bus)
	ref := "nginx:1.2.3"

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}

	testsync.WaitFor(
		t,
		releaseWaitTimeout,
		"the first release event",
		func() bool { return len(events()) == 1 },
	)

	// Nobody delivered anything, so the detection is still outstanding and is published again.
	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}

	testsync.WaitFor(
		t,
		releaseWaitTimeout,
		"the second release event",
		func() bool { return len(events()) == 2 },
	)

	// The notifier's mark is what stops it.
	err = queries.MarkImageReleaseNotified(context.Background(), ref, db.ReleaseKindMajor, "2.0.0")
	if err != nil {
		t.Fatalf("mark notified: %v", err)
	}

	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("third pass: %v", err)
	}

	if got := len(events()); got != 2 {
		t.Errorf("events after the watermark moved = %d, want 2", got)
	}

	// A higher major is a new fact, and is published even though 2.0.0 was already delivered.
	lister.tags = append(lister.tags, "3.0.0")

	_, err = eng.CheckReleasesForRefs(context.Background(), []string{ref}, true)
	if err != nil {
		t.Fatalf("forced targeted check: %v", err)
	}

	testsync.WaitFor(
		t,
		releaseWaitTimeout,
		"the third release event",
		func() bool { return len(events()) == 3 },
	)

	published := events()
	if published[2].LatestTag != "3.0.0" {
		t.Errorf("latest published = %q, want 3.0.0", published[2].LatestTag)
	}
}

// TestReleaseChecksNeverBlockDigestChecks is the D4 invariant, and the reason release detection is
// a separate pass at all: a tag lister that hangs or fails must not delay or alter the digest
// resolution a same-reference refresh performs immediately before applying it.
func TestReleaseChecksNeverBlockDigestChecks(t *testing.T) {
	blocked := &fakeTagLister{
		tags:  []string{"1.2.3", "2.0.0"},
		block: make(chan struct{}),
	}

	queries := newCheckTestDB(t)
	client := &fakeRegistryClient{
		remote: registry.RemoteDigest{Digest: "sha256:bbbb"},
	}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})
	eng.SetTagLister(blocked)

	// A floating tag, so the digest check really reaches the registry rather than stopping at the
	// semver-pinned policy gate — the point is that the answer arrives, not that it is skipped.
	insertCheckSvc(t, queries, "svc-a", "nginx:stable", "sha256:aaaa", "")
	svc := fetchCheckSvc(t, queries, "svc-a")

	// A versioned reference alongside it, since that is what makes the release pass list a
	// repository at all — and therefore what makes it block.
	insertCheckSvc(t, queries, "svc-b", "other:1.2.3", "", "")

	release := make(chan struct{})

	go func() {
		defer close(release)

		_, _ = eng.CheckReleases(context.Background())
	}()

	// The tag lister is inside its blocking call before the digest check runs, so any coupling
	// between the two would show up here as a hang rather than as a race.
	testsync.WaitFor(
		t,
		releaseWaitTimeout,
		"the tag lister to block",
		func() bool { return blocked.calls.Load() > 0 },
	)

	started := time.Now()

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check while a tag listing is blocked: %v", err)
	}

	if elapsed := time.Since(started); elapsed > time.Second {
		t.Errorf("Check took %s while a tag listing was blocked", elapsed)
	}

	if result.RemoteDigest != "sha256:bbbb" || result.FailureClass != "" {
		t.Errorf("digest check result = %+v, want the registry's answer, unaffected", result)
	}

	forced, err := eng.CheckForce(context.Background(), svc)
	if err != nil {
		t.Fatalf("CheckForce while a tag listing is blocked: %v", err)
	}

	if forced.RemoteDigest != "sha256:bbbb" {
		t.Errorf("forced check result = %+v, want the registry's answer, unaffected", forced)
	}

	close(blocked.block)
	<-release
}

// TestReleasePersistenceFailureLeavesDigestChecksAlone is the persistence limb of D4: a release
// pass whose every write fails must still answer, and must leave the digest path — the one a
// same-reference refresh runs on — exactly as it was.
func TestReleasePersistenceFailureLeavesDigestChecksAlone(t *testing.T) {
	queries := newCheckTestDB(t)
	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:bbbb"}}
	eng := New(failingReleaseQueries{Queries: queries}, client, eventbus.New(), labels.Defaults{})
	eng.SetTagLister(&fakeTagLister{tags: []string{"1.2.3", "2.0.0"}})

	insertCheckSvc(t, queries, "svc-a", "nginx:stable", "sha256:aaaa", "")
	svc := fetchCheckSvc(t, queries, "svc-a")

	sum, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("CheckReleases with failing persistence: %v", err)
	}

	if sum.Checked != 1 {
		t.Errorf("checked = %d, want 1 — the pass still answers", sum.Checked)
	}

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check after a failed release write: %v", err)
	}

	if result.RemoteDigest != "sha256:bbbb" || result.FailureClass != "" {
		t.Errorf("digest check result = %+v, want the registry's answer, unaffected", result)
	}

	// And the digest check's own row is written, through the half of the interface that works.
	checks, err := queries.ListImageChecksForRef(context.Background(), "nginx:stable")
	if err != nil {
		t.Fatalf("list image checks: %v", err)
	}

	if len(checks) == 0 {
		t.Error("the digest check persisted nothing while release persistence was failing")
	}
}

// TestCheckReleases_FloatingTagIsNotAFailure: whether a running tag is a version is a fact about
// the tag, so a repository Runhold could not list must not turn "latest" into check-failed — and a
// reference with no version question must not have its repository listed at all.
func TestCheckReleases_FloatingTagIsNotAFailure(t *testing.T) {
	lister := &fakeTagLister{err: errTagListUnavailable}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:latest", "", "")

	sum, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("CheckReleases: %v", err)
	}

	if len(sum.Results) != 1 ||
		sum.Results[0].Status != checkmodel.ReleaseStatusSchemeNotUnderstood {
		t.Fatalf("results = %+v, want scheme-not-understood", sum.Results)
	}

	if sum.Results[0].FailureClass != "" {
		t.Errorf("failure class = %q, want none — the registry did nothing wrong",
			sum.Results[0].FailureClass)
	}

	if got := lister.calls.Load(); got != 0 {
		t.Errorf("tag-list fetches = %d, want 0 — there is no version question to answer", got)
	}
}

// TestCheckReleases_DeferredFailureKeepsItsClass: the pass that reached the registry classified
// the failure per §9.9. Re-deriving it from a rebuilt error would flatten rate_limited into
// transport on every pass inside the retry window, so the row would degrade the longer the
// failure lasted.
func TestCheckReleases_DeferredFailureKeepsItsClass(t *testing.T) {
	lister := &fakeTagLister{err: registry.ErrRateLimited}
	eng, queries, _ := releaseEngine(t, lister)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}

	first := releaseRow(t, queries, "nginx:1.2.3")
	if first.FailureClass.String != "rate_limited" {
		t.Fatalf("failure class = %q, want rate_limited", first.FailureClass.String)
	}

	// The second pass is inside the retry window, so it serves the recorded failure out again.
	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}

	second := releaseRow(t, queries, "nginx:1.2.3")
	if second.FailureClass.String != "rate_limited" {
		t.Errorf("failure class after a deferred pass = %q, want rate_limited",
			second.FailureClass.String)
	}

	if second.Status != checkmodel.ReleaseStatusCheckFailed {
		t.Errorf("status = %q, want %q", second.Status, checkmodel.ReleaseStatusCheckFailed)
	}
}

// TestCheckReleases_StaleListStillAnswers: a repository that failed after a successful listing is
// still compared against what Runhold last saw. Replacing a known release with an error would tell
// the operator less than Runhold knows, and the failure travels with the answer so its age is not
// hidden either.
func TestCheckReleases_StaleListStillAnswers(t *testing.T) {
	lister := &fakeTagLister{tags: []string{"1.2.3", "2.0.0"}}
	eng, queries, _ := releaseEngine(t, lister)
	eng.SetReleaseCheckInterval(time.Hour)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	_, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("first pass: %v", err)
	}

	answered := releaseRow(t, queries, "nginx:1.2.3").LastSuccessAt
	aged := time.Now().UTC().Add(-2 * time.Hour).Unix()

	err = queries.UpsertImageTagList(context.Background(), &db.UpsertImageTagListParams{
		Repository:    "index.docker.io/library/nginx",
		TagsJson:      sql.NullString{String: `["1.2.3","2.0.0"]`, Valid: true},
		FetchedAt:     aged,
		LastSuccessAt: sql.NullInt64{Int64: aged, Valid: true},
	})
	if err != nil {
		t.Fatalf("age the stored tag list: %v", err)
	}

	lister.err = registry.ErrRateLimited

	_, err = eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("second pass: %v", err)
	}

	row := releaseRow(t, queries, "nginx:1.2.3")
	if row.Status != checkmodel.ReleaseStatusMajorAvailable {
		t.Errorf("status = %q, want the release the stale list still shows", row.Status)
	}

	if row.FailureClass.String != "rate_limited" {
		t.Errorf("failure class = %q, want the failure to travel with the stale answer",
			row.FailureClass.String)
	}

	if row.LastSuccessAt != answered {
		t.Errorf(
			"last_success_at = %v, want it left at %v — nothing succeeded in this pass",
			row.LastSuccessAt, answered,
		)
	}
}

// TestCheckReleases_WithoutATagListerIsANoop: release detection is optional, and an engine without
// a lister still performs every digest check.
func TestCheckReleases_WithoutATagListerIsANoop(t *testing.T) {
	eng, queries, _ := releaseEngine(t, nil)

	insertCheckSvc(t, queries, "svc-a", "nginx:1.2.3", "", "")

	sum, err := eng.CheckReleases(context.Background())
	if err != nil {
		t.Fatalf("CheckReleases: %v", err)
	}

	if sum.Checked != 0 {
		t.Errorf("checked = %d, want 0", sum.Checked)
	}
}

func TestReleaseExceedsWatermark(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		version   string
		watermark string
		want      bool
	}{
		{"nothing detected", "", "2.0.0", false},
		{"never notified", "2.0.0", "", true},
		{"same version", "2.0.0", "2.0.0", false},
		{"older version", "1.9.9", "2.0.0", false},
		{"single-digit rollover is numeric", "10", "9", true},
		{"minor rollover is numeric", "1.10.0", "1.9.9", true},
		{"v prefix does not change the comparison", "v2.0.1", "v2.0.0", true},
		{"a stable release outranks its prerelease", "2.0.0", "2.0.0-rc1", true},
		{"an unreadable watermark counts as never notified", "2.0.0", "garbage", true},
		{"an unreadable version is not newer than anything", "garbage", "1.0.0", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := ReleaseExceedsWatermark(tc.version, tc.watermark)
			if got != tc.want {
				t.Errorf(
					"ReleaseExceedsWatermark(%q, %q) = %v, want %v",
					tc.version, tc.watermark, got, tc.want,
				)
			}
		})
	}
}
