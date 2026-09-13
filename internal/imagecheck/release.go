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
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
	"github.com/leinardi/runhold/internal/semvertag"
)

const (
	// maxReleaseCandidates caps what one row carries. The list is newest-first, so the cap drops
	// the oldest candidates — the ones an operator is least likely to adopt.
	maxReleaseCandidates = 20

	// defaultReleaseCheckInterval is the tag-list TTL used when nothing configured one.
	defaultReleaseCheckInterval = 6 * time.Hour

	// releaseFailureRetry is how long a repository whose tag list could not be fetched is left
	// alone. Without it a failing registry would be asked again by every pass, which is the
	// behavior host backoff exists to prevent — this is the same idea one level up, per repository
	// rather than per host.
	releaseFailureRetry = 30 * time.Minute

	// maxReleaseEventsPerEvent bounds one release.detected payload, for the reason
	// maxStaleImagesPerEvent does: every subscriber receives the whole payload, the browser event
	// stream forwards it verbatim, and the notifier processes it synchronously.
	maxReleaseEventsPerEvent = 100

	// publishReleaseDeadline bounds the chunked publish loop so a lagging subscriber cannot hold
	// up the scan run that called it.
	publishReleaseDeadline = 10 * time.Second

	// emptyJSONArray is what an empty candidate list is stored and reported as. Never null: a
	// list is what every reader expects, and "none" is a real answer.
	emptyJSONArray = "[]"
)

// ReleaseQueries is the persistence release detection needs.  It is separate from the digest
// checks' surface because the two answer different questions and fail independently: a tag list
// that cannot be written must not disturb a digest check that succeeded.
type ReleaseQueries interface {
	UpsertImageTagList(ctx context.Context, params *db.UpsertImageTagListParams) error
	GetImageTagList(ctx context.Context, repository string) (*db.ImageTagList, error)
	UpsertImageReleaseCheck(ctx context.Context, params *db.UpsertImageReleaseCheckParams) error
	GetImageReleaseCheck(ctx context.Context, imageRef string) (*db.ImageReleaseCheck, error)
	ListImageReleaseChecks(ctx context.Context) ([]db.ImageReleaseCheck, error)
	DeleteImageReleaseChecksNotIn(
		ctx context.Context,
		trackedRefs []string,
		checkedBefore int64,
	) error
}

// Release-notification kinds, mirroring the two delivery watermarks they advance. Re-exported here
// so the notifier can read a release event's kind without depending on the persistence layer.
const (
	ReleaseKindMajor      = db.ReleaseKindMajor
	ReleaseKindMinorPatch = db.ReleaseKindMinorPatch
)

// ReleaseCandidate is one tag newer than the running one.
type ReleaseCandidate struct {
	Tag  string `json:"tag"`
	Kind string `json:"kind"`
}

// ReleaseResult is what release detection found for one running reference.
type ReleaseResult struct {
	ImageRef    string
	Repository  string
	RunningTag  string
	Status      string
	LatestPatch string
	LatestMinor string
	LatestMajor string
	Candidates  []ReleaseCandidate
	CheckedAt   time.Time
	// LastSuccessAt is when the answer being reported was actually fetched. A failed pass carries
	// the previous success forward rather than clearing it: the status says Runhold could not find
	// out now, and this says how old the thing it is still showing is. Zero when nothing has ever
	// succeeded.
	LastSuccessAt time.Time
	FailureClass  string
	FailureDetail string
}

// Row is the row this result is stored as: the detection half of image_release_checks, with the
// delivery watermark left to the notifier.
//
// It exists so a freshly computed result and a stored one reach the projection by the same route.
// A response that mapped the result to JSON directly would be a second definition of what a
// release answer looks like, and the two would disagree the first time either was corrected.
func (rr *ReleaseResult) Row() db.ImageReleaseCheck {
	return db.ImageReleaseCheck{
		ImageRef:       rr.ImageRef,
		Repository:     rr.Repository,
		RunningTag:     rr.RunningTag,
		Status:         rr.Status,
		LatestPatch:    nullableTag(rr.LatestPatch),
		LatestMinor:    nullableTag(rr.LatestMinor),
		LatestMajor:    nullableTag(rr.LatestMajor),
		CandidatesJSON: rr.candidatesJSON(),
		CheckedAt:      rr.CheckedAt.Unix(),
		LastSuccessAt:  rr.lastSuccessAt(),
		FailureClass:   nullableTag(rr.FailureClass),
		FailureDetail:  nullableTag(rr.FailureDetail),
	}
}

// lastSuccessAt is the stored form of the effective success timestamp.
func (rr *ReleaseResult) lastSuccessAt() sql.NullInt64 {
	if rr.LastSuccessAt.IsZero() {
		return sql.NullInt64{}
	}

	return sql.NullInt64{Int64: rr.LastSuccessAt.Unix(), Valid: true}
}

// candidatesJSON encodes the candidate list the same way persistRelease stores it. Content that
// will not encode yields an empty array rather than an error: the status carries the answer, and
// an unencodable auxiliary field is not worth failing a response over.
func (rr *ReleaseResult) candidatesJSON() string {
	encoded, err := json.Marshal(rr.candidatesOrEmpty())
	if err != nil {
		return emptyJSONArray
	}

	return string(encoded)
}

// ReleaseSummary aggregates one release pass.
type ReleaseSummary struct {
	Checked             int
	MajorAvailable      int
	MinorAvailable      int
	PatchAvailable      int
	None                int
	SchemeNotUnderstood int
	DigestPinned        int
	Failed              int
	Results             []ReleaseResult
}

// ReleaseTargetRef names one workload running a reference a newer release exists for.
type ReleaseTargetRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ReleaseEvent is one entry of the release.detected payload: one image reference per pass, with
// the targets that run it. Kind is db.ReleaseKindMajor or db.ReleaseKindMinorPatch — the two share
// the notification events they map to, and therefore the delivery watermarks.
type ReleaseEvent struct {
	ImageRef   string             `json:"imageRef"`
	Repository string             `json:"repository"`
	Kind       string             `json:"kind"`
	RunningTag string             `json:"runningTag"`
	LatestTag  string             `json:"latestTag"`
	Targets    []ReleaseTargetRef `json:"targets"`
}

// ReleaseChecker is release detection: it lists each tracked repository's tags, caches the listing
// for the configured TTL, compares the running tag against what the repository publishes, persists
// the answer and announces newly detected releases.
//
// The Engine constructs one and embeds it. It shares the engine's persistence, bus and label
// defaults, so a release answer is keyed and gated exactly as the digest check is, but it owns
// none of the digest path and nothing on that path waits on it.
type ReleaseChecker struct {
	queries         Queries
	bus             *eventbus.Bus
	defaults        labels.Defaults
	tagLister       registry.TagLister
	releaseInterval time.Duration
}

// newReleaseChecker builds a release checker with no tag lister, which answers every release check
// with an empty result until SetTagLister installs one.
func newReleaseChecker(
	queries Queries,
	bus *eventbus.Bus,
	defaults labels.Defaults,
) *ReleaseChecker {
	return &ReleaseChecker{queries: queries, bus: bus, defaults: defaults}
}

// SetTagLister installs the tag lister release detection reads repositories
// with.  It is a setter rather than a constructor argument because tag listing
// is optional: an engine without one still performs every digest check, which
// is the part a same-reference refresh depends on.
//
// It must be called during wiring, before the engine is handed to anything that
// runs checks — the handlers, the scan runner, the startup sweep.  The field is
// unsynchronized on purpose: an engine whose lister can change while a sweep is
// reading it has a race, and the fix for that is to finish wiring first, not to
// make the swap atomic.
func (rc *ReleaseChecker) SetTagLister(lister registry.TagLister) {
	rc.tagLister = lister
}

// SetReleaseCheckInterval installs the tag-list TTL.  Like SetTagLister it must be called during
// wiring, before the engine is handed to anything that runs checks.
func (rc *ReleaseChecker) SetReleaseCheckInterval(interval time.Duration) {
	rc.releaseInterval = interval
}

// Sweep runs a full digest check followed by a release check, and reports both.
//
// The order is not arbitrary and the error handling is not symmetric: the digest sweep is what
// image status and same-reference refresh depend on, so only its error is returned, and a release
// failure is logged and reported as an empty release summary. Release detection is informational —
// letting it fail a sweep would let an informational feature break the one that acts.
func (eng *Engine) Sweep(ctx context.Context) (Summary, ReleaseSummary, error) {
	sum, err := eng.CheckAll(ctx)
	if err != nil {
		return sum, ReleaseSummary{}, err
	}

	releases, releaseErr := eng.CheckReleases(ctx)
	if releaseErr != nil {
		logger.L().Warn("release check failed", slog.String("err", releaseErr.Error()))

		return sum, ReleaseSummary{}, nil
	}

	return sum, releases, nil
}

// CheckReleases looks for newer releases of every tracked reference and returns the aggregate.
//
// It never touches the digest path: nothing here reads or writes image_checks, and no caller of
// Check, CheckForce, CheckByRef, CheckImage or CheckAll waits on a tag list. A registry that is
// slow, rate-limiting or refusing tag listing therefore cannot delay or alter the digest
// resolution a same-reference refresh performs immediately before applying it.
//
// An engine with no tag lister answers an empty summary: release detection is optional, and an
// engine without one still performs every digest check.
func (rc *ReleaseChecker) CheckReleases(ctx context.Context) (ReleaseSummary, error) {
	if rc.tagLister == nil {
		return ReleaseSummary{}, nil
	}

	works, err := rc.releaseWork(ctx, nil)
	if err != nil {
		return ReleaseSummary{}, err
	}

	// Captured before any check runs: reconciliation only deletes rows last checked before the
	// pass began, so a row written by a targeted check while this ran is never taken for a
	// leftover.
	passStart := time.Now().UTC().Unix()

	previous := rc.previousReleaseChecks(ctx, nil)
	results := rc.runReleasePass(ctx, works, previous, false)

	tracked := make([]string, 0, len(works))
	for _, work := range works {
		tracked = append(tracked, work.refStr)
	}

	err = rc.queries.DeleteImageReleaseChecksNotIn(ctx, tracked, passStart)
	if err != nil {
		logger.L().Warn("reconcile release checks failed", slog.String("err", err.Error()))
	}

	rc.publishReleaseDetections(ctx, works, results, previous)

	return releaseSummary(results), nil
}

// CheckReleasesForRefs checks only the given resolved references, for the targeted forms of the
// check endpoints.
//
// force bypasses the tag-list TTL and the per-repository retry delay, because an operator asking
// for a check now is asking Runhold to look now. It does not bypass host backoff: that is the
// registry's own instruction, and honoring it is not Runhold's to waive.
//
// Untracked rows are left alone. Reconciliation deletes what nothing runs any more, and this pass
// saw only the references it was asked about — it has no basis for that judgment.
func (rc *ReleaseChecker) CheckReleasesForRefs(
	ctx context.Context,
	refs []string,
	force bool,
) ([]ReleaseResult, error) {
	if rc.tagLister == nil || len(refs) == 0 {
		return nil, nil
	}

	wanted := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		wanted[ref] = struct{}{}
	}

	works, err := rc.releaseWork(ctx, wanted)
	if err != nil {
		return nil, err
	}

	previous := rc.previousReleaseChecks(ctx, refs)
	results := rc.runReleasePass(ctx, works, previous, force)

	rc.publishReleaseDetections(ctx, works, results, previous)

	return results, nil
}

// releaseWork is one reference release detection has to answer for, and everything the pass needs
// about it: the repository its tags come from, the tag it runs, and the workloads that run it.
type releaseWork struct {
	ref        image.Ref
	refStr     string
	repository string
	runningTag string
	// versioned reports whether the running tag is a version this scheme reads. When it is not,
	// the answer is scheme-not-understood and the repository is never listed on its account:
	// whether a tag is a version is a fact about the tag, and no tag list can change it.
	versioned bool
	targets   []ReleaseTargetRef
}

// releaseWork builds the reference set, deduplicated across targets.
//
// A reference no active target uses is absent rather than checked: a target whose release policy
// is off, or whose update policy is disabled, has asked not to be told, and asking the registry
// anyway would spend a rate-limit budget on an answer nobody will see. Its row is then removed by
// reconciliation, and the projection derives "disabled" per target from policy alone.
//
// only, when not nil, keeps just the references it names — the targeted forms answer for what they
// were asked about and do the work for nothing else.
func (rc *ReleaseChecker) releaseWork(
	ctx context.Context,
	only map[string]struct{},
) ([]*releaseWork, error) {
	svcs, err := rc.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	targets := make([]checkmodel.CheckTarget, 0, len(svcs))
	for idx := range svcs {
		targets = append(targets, checkmodel.TargetFromService(&svcs[idx]))
	}

	targets = append(targets, containerTargets(ctx, rc.queries, rc.defaults)...)

	byRef := make(map[string]*releaseWork, len(targets))
	order := make([]string, 0, len(targets))

	for idx := range targets {
		target := &targets[idx]

		parsed, parseErr := image.Parse(target.ImageRef)
		if parseErr != nil {
			continue
		}

		policy := labels.Read(
			labels.DecodeJSONStrict(target.Labels),
			rc.defaults,
		)
		if policy.ReleaseCheck == labels.ReleaseCheckOff || policy.Update == labels.UpdateDisabled {
			continue
		}

		resolveRef, resolvedRefStr := checkmodel.DetermineResolveRefForTarget(
			target,
			&policy,
			parsed,
		)

		if only != nil {
			_, wanted := only[resolvedRefStr]
			if !wanted {
				continue
			}
		}

		work, seen := byRef[resolvedRefStr]
		if !seen {
			_, versioned := semvertag.Parse(resolveRef.Tag)
			work = &releaseWork{
				ref:        resolveRef,
				refStr:     resolvedRefStr,
				repository: repositoryKey(resolveRef),
				runningTag: resolveRef.Tag,
				versioned:  resolveRef.HasTag && versioned,
			}
			byRef[resolvedRefStr] = work
			order = append(order, resolvedRefStr)
		}

		work.targets = append(work.targets, ReleaseTargetRef{ID: target.ID, Name: target.Name})
	}

	works := make([]*releaseWork, 0, len(order))
	for _, refStr := range order {
		works = append(works, byRef[refStr])
	}

	return works, nil
}

// repositoryKey is the tag list's key: one answer serves every reference into the same repository,
// and the canonical host is what makes two spellings of one registry the same repository.
func repositoryKey(ref image.Ref) string {
	host, err := hostnorm.Normalize(ref.Registry)
	if err != nil {
		host = ref.Registry
	}

	return host + "/" + ref.Repository
}

// runReleasePass fetches each repository's tags once and computes every reference into it.
//
// Concurrency is per repository rather than per reference, which is what makes one tag list serve
// all of its references; the per-host gate inside the registry client orders what reaches any one
// registry.
func (rc *ReleaseChecker) runReleasePass(
	ctx context.Context,
	works []*releaseWork,
	previous map[string]db.ImageReleaseCheck,
	force bool,
) []ReleaseResult {
	byRepository := make(map[string][]*releaseWork, len(works))
	index := make(map[*releaseWork]int, len(works))
	results := make([]ReleaseResult, len(works))

	for idx, work := range works {
		index[work] = idx

		// A reference with no version question does not list its repository. A digest-only
		// reference names an immutable manifest; a running tag that is not a version this scheme
		// reads is scheme-not-understood whatever the registry publishes. Either way, fetching
		// tens of thousands of tags to answer a question the reference does not pose would spend a
		// rate-limit budget for nothing.
		if !work.versioned {
			results[idx] = computeRelease(work, tagListing{}, priorRelease(previous, work.refStr))
			rc.persistRelease(ctx, &results[idx])
			metrics.RecordReleaseCheck()

			continue
		}

		byRepository[work.repository] = append(byRepository[work.repository], work)
	}

	grp, gCtx := errgroup.WithContext(ctx)
	grp.SetLimit(checkConcurrency)

	for repository, members := range byRepository {
		grp.Go(func() error {
			listing := rc.tagsForRepository(gCtx, repository, members[0], force)

			for _, work := range members {
				result := computeRelease(work, listing, priorRelease(previous, work.refStr))
				results[index[work]] = result

				rc.persistRelease(gCtx, &result)
				metrics.RecordReleaseCheck()
			}

			return nil
		})
	}

	// The workers never return an error: a repository that cannot be listed is one reference's
	// answer, not the pass's (images.md §9.10.3).
	_ = grp.Wait()

	return results
}

// tagListing is what one repository's listing produced: the tags to compare against, and the
// failure to report when they are not a fresh answer.
//
// The two are not exclusive. A listing that failed while a previous one is still stored yields
// both: the comparison runs against what Runhold last saw, and the failure travels with it so the
// operator is told the answer is not current rather than being shown an error in place of the
// release they already knew about.
type tagListing struct {
	tags          []string
	failureClass  string
	failureDetail string
}

func (tls tagListing) failed() bool {
	return tls.failureClass != ""
}

// priorRelease is the row this reference had before the pass, or nil when it had none.
func priorRelease(previous map[string]db.ImageReleaseCheck, ref string) *db.ImageReleaseCheck {
	row, ok := previous[ref]
	if !ok {
		return nil
	}

	return &row
}

// tagsForRepository returns the repository's tags, from cache when the cache is still good.
//
// Reuse is bounded by the TTL, and a repository whose last fetch failed is left alone until its
// retry time. force skips both — an operator asking for a check now is asking Runhold to look now
// — but not host backoff, which the transport enforces underneath.
func (rc *ReleaseChecker) tagsForRepository(
	ctx context.Context,
	repository string,
	sample *releaseWork,
	force bool,
) tagListing {
	now := time.Now().UTC()
	cached, hasCache := rc.cachedTagList(ctx, repository)

	var stale []string

	if hasCache {
		tags, fresh := reusableTags(cached, now, rc.tagListTTL())
		if fresh && !force {
			return tagListing{tags: tags}
		}

		stale = tags

		deferred := cached.NextAttemptAt.Valid &&
			now.Before(time.Unix(cached.NextAttemptAt.Int64, 0))
		if deferred && !force {
			return recordedTagListFailure(cached, stale)
		}
	}

	tags, err := rc.tagLister.ListTags(ctx, sample.ref)
	if err != nil {
		rc.persistTagListFailure(ctx, repository, now, err)

		return tagListing{
			tags:          stale,
			failureClass:  classifyFailure(err),
			failureDetail: err.Error(),
		}
	}

	rc.persistTagList(ctx, repository, now, tags)

	return tagListing{tags: tags}
}

// cachedTagList reads the stored tag list, treating a read failure as a cache miss: the fetch that
// follows is the safe answer, and refusing to check because the cache could not be read would turn
// a storage hiccup into a reporting outage.
func (rc *ReleaseChecker) cachedTagList(
	ctx context.Context,
	repository string,
) (*db.ImageTagList, bool) {
	row, err := rc.queries.GetImageTagList(ctx, repository)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logger.L().Warn("read cached tag list failed",
				slog.String("repository", repository),
				slog.String("err", err.Error()))
		}

		return nil, false
	}

	return row, true
}

// reusableTags reports the cached tags and whether they are still inside the TTL.
func reusableTags(row *db.ImageTagList, now time.Time, ttl time.Duration) ([]string, bool) {
	if !row.TagsJson.Valid {
		return nil, false
	}

	var tags []string

	err := json.Unmarshal([]byte(row.TagsJson.String), &tags)
	if err != nil {
		return nil, false
	}

	if !row.LastSuccessAt.Valid {
		return tags, false
	}

	fresh := now.Sub(time.Unix(row.LastSuccessAt.Int64, 0)) < ttl

	return tags, fresh
}

// recordedTagListFailure carries the failure a deferred repository is still serving out.
//
// The class comes from the stored row rather than being re-derived: the pass that actually reached
// the registry classified it per §9.9, and re-classifying an error rebuilt from text would flatten
// rate_limited or no_credential into transport on every pass inside the retry window — the row
// would degrade from correct to wrong the longer the failure lasted.
//
// A row deferred with no recorded failure still reports one. Every write sets the three columns
// together so it should not happen, but answering "nothing newer" from a listing that never ran is
// the one thing this path must never do.
func recordedTagListFailure(row *db.ImageTagList, stale []string) tagListing {
	listing := tagListing{
		tags:          stale,
		failureClass:  row.FailureClass.String,
		failureDetail: row.FailureDetail.String,
	}

	if listing.failureClass == "" {
		listing.failureClass = checkmodel.FailureClassTransport
	}

	if listing.failureDetail == "" {
		listing.failureDetail = "tag list unavailable; repository is waiting for its retry window"
	}

	return listing
}

func (rc *ReleaseChecker) tagListTTL() time.Duration {
	if rc.releaseInterval <= 0 {
		return defaultReleaseCheckInterval
	}

	return rc.releaseInterval
}

func (rc *ReleaseChecker) persistTagList(
	ctx context.Context,
	repository string,
	now time.Time,
	tags []string,
) {
	encoded, err := json.Marshal(tags)
	if err != nil {
		logger.L().Warn("encode tag list failed",
			slog.String("repository", repository),
			slog.String("err", err.Error()))

		return
	}

	err = rc.queries.UpsertImageTagList(ctx, &db.UpsertImageTagListParams{
		Repository:    repository,
		TagsJson:      sql.NullString{String: string(encoded), Valid: true},
		FetchedAt:     now.Unix(),
		LastSuccessAt: sql.NullInt64{Int64: now.Unix(), Valid: true},
	})
	if err != nil {
		logger.L().Warn("persist tag list failed",
			slog.String("repository", repository),
			slog.String("err", err.Error()))
	}
}

func (rc *ReleaseChecker) persistTagListFailure(
	ctx context.Context,
	repository string,
	now time.Time,
	cause error,
) {
	err := rc.queries.UpsertImageTagList(ctx, &db.UpsertImageTagListParams{
		Repository:    repository,
		FetchedAt:     now.Unix(),
		FailureClass:  sql.NullString{String: classifyFailure(cause), Valid: true},
		FailureDetail: sql.NullString{String: cause.Error(), Valid: true},
		NextAttemptAt: sql.NullInt64{
			Int64: now.Add(releaseFailureRetry).Unix(),
			Valid: true,
		},
	})
	if err != nil {
		logger.L().Warn("persist tag list failure failed",
			slog.String("repository", repository),
			slog.String("err", err.Error()))
	}
}

// computeRelease turns one repository's tags into one reference's release status.
//
// The order of the first three answers is deliberate. Whether a reference poses a version question
// at all is decided before anything about the registry is considered: a digest-only reference and
// an unreadable running tag are facts about the reference, and reporting either as check-failed
// would ask an operator to fix a registry that is behaving perfectly.
func computeRelease(
	work *releaseWork,
	listing tagListing,
	previous *db.ImageReleaseCheck,
) ReleaseResult {
	checkedAt := time.Now().UTC()
	result := ReleaseResult{
		ImageRef:      work.refStr,
		Repository:    work.repository,
		RunningTag:    work.runningTag,
		CheckedAt:     checkedAt,
		LastSuccessAt: successTimestamp(listing, previous, checkedAt),
		FailureClass:  listing.failureClass,
		FailureDetail: listing.failureDetail,
	}

	// A digest-only reference names an immutable manifest: there is no version to compare.
	if !work.ref.HasTag {
		result.Status = checkmodel.ReleaseStatusDigestPinned
		result.FailureClass = ""
		result.FailureDetail = ""
		result.LastSuccessAt = checkedAt

		return result
	}

	// A running tag this scheme cannot read has no comparison to make, whatever the repository
	// publishes.
	if !work.versioned {
		result.Status = checkmodel.ReleaseStatusSchemeNotUnderstood
		result.FailureClass = ""
		result.FailureDetail = ""
		result.LastSuccessAt = checkedAt

		return result
	}

	// Nothing to compare against and a failure to explain why: "could not find out", which is a
	// different claim from "nothing newer".
	if len(listing.tags) == 0 && listing.failed() {
		result.Status = checkmodel.ReleaseStatusCheckFailed

		return result
	}

	candidates := semvertag.Candidates(work.runningTag, listing.tags)
	result.Status = checkmodel.ReleaseStatusNone

	for _, cand := range candidates {
		result.Candidates = append(result.Candidates, ReleaseCandidate{
			Tag:  cand.Tag,
			Kind: string(cand.Kind),
		})
	}

	if len(result.Candidates) > maxReleaseCandidates {
		result.Candidates = result.Candidates[:maxReleaseCandidates]
	}

	result.LatestPatch = latestTagOfKind(candidates, semvertag.KindPatch)
	result.LatestMinor = latestTagOfKind(candidates, semvertag.KindMinor)
	result.LatestMajor = latestTagOfKind(candidates, semvertag.KindMajor)

	switch {
	case result.LatestMajor != "":
		result.Status = checkmodel.ReleaseStatusMajorAvailable
	case result.LatestMinor != "":
		result.Status = checkmodel.ReleaseStatusMinorAvailable
	case result.LatestPatch != "":
		result.Status = checkmodel.ReleaseStatusPatchAvailable
	}

	return result
}

// successTimestamp is when the answer being reported was actually fetched: now when this pass
// produced it, and the previously stored success when it did not.
//
// Carrying it forward is what lets a failed status still say how old the thing beside it is. The
// alternative — clearing it — would make a rate-limited registry look like a reference nothing has
// ever successfully checked.
func successTimestamp(
	listing tagListing,
	previous *db.ImageReleaseCheck,
	checkedAt time.Time,
) time.Time {
	if !listing.failed() {
		return checkedAt
	}

	if previous != nil && previous.LastSuccessAt.Valid {
		return time.Unix(previous.LastSuccessAt.Int64, 0).UTC()
	}

	return time.Time{}
}

func latestTagOfKind(cands []semvertag.Candidate, kind semvertag.Kind) string {
	latest, ok := semvertag.Latest(cands, kind)
	if !ok {
		return ""
	}

	return latest.Tag
}

// persistRelease writes the detection half of the row. The delivery watermark is the notifier's,
// and this statement does not name it (D6).
func (rc *ReleaseChecker) persistRelease(ctx context.Context, result *ReleaseResult) {
	encoded, err := json.Marshal(result.candidatesOrEmpty())
	if err != nil {
		logger.L().Warn("encode release candidates failed",
			slog.String("imageRef", result.ImageRef),
			slog.String("err", err.Error()))

		return
	}

	err = rc.queries.UpsertImageReleaseCheck(ctx, &db.UpsertImageReleaseCheckParams{
		ImageRef:       result.ImageRef,
		Repository:     result.Repository,
		RunningTag:     result.RunningTag,
		Status:         result.Status,
		LatestPatch:    nullableTag(result.LatestPatch),
		LatestMinor:    nullableTag(result.LatestMinor),
		LatestMajor:    nullableTag(result.LatestMajor),
		CandidatesJSON: string(encoded),
		CheckedAt:      result.CheckedAt.Unix(),
		LastSuccessAt:  result.lastSuccessAt(),
		FailureClass:   nullableTag(result.FailureClass),
		FailureDetail:  nullableTag(result.FailureDetail),
	})
	if err != nil {
		logger.L().Warn("persist release check failed",
			slog.String("imageRef", result.ImageRef),
			slog.String("err", err.Error()))
	}
}

// candidatesOrEmpty keeps the stored JSON an array rather than null, so every reader sees the same
// shape whether or not anything newer exists.
func (rr *ReleaseResult) candidatesOrEmpty() []ReleaseCandidate {
	if rr.Candidates == nil {
		return []ReleaseCandidate{}
	}

	return rr.Candidates
}

func nullableTag(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

// previousReleaseChecks reads the delivery watermarks as they stood before this pass, keyed by
// reference.
//
// A full pass reads the table once — it needs the whole set anyway, and one query is one lock on a
// single-writer database. A targeted pass reads only the references it was asked about: an HTTP
// check for one service has no reason to scan every release row in the deployment.
func (rc *ReleaseChecker) previousReleaseChecks(
	ctx context.Context,
	refs []string,
) map[string]db.ImageReleaseCheck {
	if refs != nil {
		return rc.previousReleaseChecksFor(ctx, refs)
	}

	rows, err := rc.queries.ListImageReleaseChecks(ctx)
	if err != nil {
		logger.L().Warn("read previous release checks failed", slog.String("err", err.Error()))

		return nil
	}

	previous := make(map[string]db.ImageReleaseCheck, len(rows))
	for idx := range rows {
		previous[rows[idx].ImageRef] = rows[idx]
	}

	return previous
}

func (rc *ReleaseChecker) previousReleaseChecksFor(
	ctx context.Context,
	refs []string,
) map[string]db.ImageReleaseCheck {
	previous := make(map[string]db.ImageReleaseCheck, len(refs))

	for _, ref := range refs {
		row, err := rc.queries.GetImageReleaseCheck(ctx, ref)
		if err != nil {
			// A reference with no row has never been notified about, which is what an absent
			// entry already means.
			if !errors.Is(err, sql.ErrNoRows) {
				logger.L().Warn("read previous release check failed",
					slog.String("imageRef", ref),
					slog.String("err", err.Error()))
			}

			continue
		}

		previous[ref] = *row
	}

	return previous
}

// publishReleaseDetections emits one event per reference whose newest release is past the
// watermark for its kind.
//
// The watermark is not advanced here, and this is the whole point of the split: publishing only
// proves the bus accepted the event. The notifier advances it after a route matched and every
// resolved channel delivered, so a release that reached nobody is re-evaluated on the next pass
// rather than recorded as sent.
func (rc *ReleaseChecker) publishReleaseDetections(
	ctx context.Context,
	works []*releaseWork,
	results []ReleaseResult,
	previous map[string]db.ImageReleaseCheck,
) {
	if rc.bus == nil {
		return
	}

	events := make([]ReleaseEvent, 0, len(results))

	for idx := range results {
		result := &results[idx]
		prev := previous[result.ImageRef]

		major := result.LatestMajor
		if ReleaseExceedsWatermark(major, prev.NotifiedMajor.String) {
			events = append(events, releaseEvent(works[idx], result, db.ReleaseKindMajor, major))
		}

		minorPatch := newerOf(result.LatestMinor, result.LatestPatch)
		if ReleaseExceedsWatermark(minorPatch, prev.NotifiedMinorPatch.String) {
			events = append(
				events,
				releaseEvent(works[idx], result, db.ReleaseKindMinorPatch, minorPatch),
			)
		}
	}

	if len(events) == 0 {
		return
	}

	publishCtx, cancel := context.WithTimeout(ctx, publishReleaseDeadline)
	defer cancel()

	for start := 0; start < len(events); start += maxReleaseEventsPerEvent {
		end := min(start+maxReleaseEventsPerEvent, len(events))

		delivered := rc.bus.PublishBlocking(publishCtx, eventbus.Event{
			Type:    eventbus.EventReleaseDetected,
			Payload: events[start:end],
		}, perSubscriberPublishTimeout)
		if !delivered {
			logger.L().Warn("release.detected event may not have reached every subscriber",
				slog.Int("chunkStart", start), slog.Int("chunkEnd", end))
		}
	}
}

func releaseEvent(
	work *releaseWork,
	result *ReleaseResult,
	kind, latestTag string,
) ReleaseEvent {
	return ReleaseEvent{
		ImageRef:   result.ImageRef,
		Repository: result.Repository,
		Kind:       kind,
		RunningTag: result.RunningTag,
		LatestTag:  latestTag,
		Targets:    work.targets,
	}
}

// newerOf returns whichever of two tags is the newer version, comparing numerically rather than
// lexically. The minor and patch watermarks are one column because they are one notification.
func newerOf(left, right string) string {
	if left == "" {
		return right
	}

	if right == "" {
		return left
	}

	if ReleaseExceedsWatermark(right, left) {
		return right
	}

	return left
}

// ReleaseExceedsWatermark reports whether version is newer than an already-delivered one.
//
// The comparison is numeric, never lexical: "10" is newer than "9" and "1.10.0" is newer than
// "1.9.9", both of which a string comparison gets backwards. A stored watermark that no longer
// parses counts as never notified — the alternative is suppressing a real release because an old
// row is unreadable.
//
// It is exported because the notifier applies the same rule from another package: one helper, so
// the emitter and the notifier cannot disagree about what "already told them" means.
func ReleaseExceedsWatermark(version, watermark string) bool {
	if version == "" {
		return false
	}

	if watermark == "" {
		return true
	}

	parsedVersion, versionParsed := semvertag.Parse(version)
	if !versionParsed {
		return false
	}

	parsedWatermark, watermarkParsed := semvertag.Parse(watermark)
	if !watermarkParsed {
		return true
	}

	return semvertag.Compare(parsedVersion, parsedWatermark) > 0
}

func releaseSummary(results []ReleaseResult) ReleaseSummary {
	sum := ReleaseSummary{Checked: len(results), Results: results}

	for idx := range results {
		switch results[idx].Status {
		case checkmodel.ReleaseStatusMajorAvailable:
			sum.MajorAvailable++
		case checkmodel.ReleaseStatusMinorAvailable:
			sum.MinorAvailable++
		case checkmodel.ReleaseStatusPatchAvailable:
			sum.PatchAvailable++
		case checkmodel.ReleaseStatusNone:
			sum.None++
		case checkmodel.ReleaseStatusSchemeNotUnderstood:
			sum.SchemeNotUnderstood++
		case checkmodel.ReleaseStatusDigestPinned:
			sum.DigestPinned++
		case checkmodel.ReleaseStatusCheckFailed:
			sum.Failed++
		}
	}

	return sum
}
