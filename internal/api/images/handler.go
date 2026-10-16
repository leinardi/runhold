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

// Package images provides HTTP handlers for image-check endpoints.
package images

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/imageview"
	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
)

const refreshHistorySuffix = "/refresh-history"

// Checker is the subset of imagecheck.Engine used by this handler.
type Checker interface {
	Check(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	CheckAll(ctx context.Context) (imagecheck.Summary, error)
	CheckByRef(ctx context.Context, imageRef string) ([]imagecheck.Result, error)
	// Sweep is CheckAll followed by a release pass. The full-sweep endpoint calls it rather than
	// CheckAll so an operator-triggered sweep answers the same questions a scheduled one does.
	Sweep(ctx context.Context) (imagecheck.Summary, imagecheck.ReleaseSummary, error)
	// CheckReleasesForRefs answers the release question for named references only, which is what
	// the targeted forms need. It runs after the digest check has returned, never before or
	// instead of it.
	CheckReleasesForRefs(
		ctx context.Context,
		refs []string,
		force bool,
	) ([]imagecheck.ReleaseResult, error)
	// DefaultsSource is where label resolution gets the controller-wide policy defaults.
	labels.DefaultsSource
}

// Handler handles image-check HTTP requests.
type Handler struct {
	queries *db.Queries
	engine  Checker
	// bus/staleAfter/registryHosts are optional, set via SetScanRunDiagnostics so existing
	// callers/tests constructing a Handler via New need no change. A nil bus or zero staleAfter
	// disables only PublishStaleImageChecks (both guarded inside that function); an empty/nil
	// registryHosts simply makes WarnUnmatchedRegistryHosts a no-op (it takes no bus at all).
	bus           *eventbus.Bus
	staleAfter    time.Duration
	registryHosts []string
	// diagnosticBudget bounds one end-of-scan-run diagnostic, counted from the moment that
	// diagnostic starts. Set from defaultDiagnosticBudget by New.
	diagnosticBudget time.Duration
}

// defaultDiagnosticBudget is how long one end-of-scan-run diagnostic may take.
//
// It bounds two local reads and a publish, nothing that talks to a registry or a node, so it is
// generous for the work rather than sized against a sweep. It exists at all because a diagnostic
// that outlives the request must still be something that ends: an unbounded context handed to a
// goroutine nobody waits for is how a controller acquires a leak it will never notice.
const defaultDiagnosticBudget = 30 * time.Second

// New creates a Handler whose diagnostics run under defaultDiagnosticBudget.
func New(queries *db.Queries, engine Checker) *Handler {
	return NewWithDiagnosticBudget(queries, engine, defaultDiagnosticBudget)
}

// NewWithDiagnosticBudget creates a Handler whose end-of-scan-run diagnostics get budget. It
// exists so a test can put a sweep on one side of that budget and the diagnostic on the other
// without waiting out the production one.
func NewWithDiagnosticBudget(
	queries *db.Queries,
	engine Checker,
	budget time.Duration,
) *Handler {
	return &Handler{queries: queries, engine: engine, diagnosticBudget: budget}
}

// SetScanRunDiagnostics supplies what CheckAll's full-sweep branch needs to run the two
// end-of-scan-run diagnostics (images.md §9.10.1, §9.10.4) after a manually triggered full scan —
// the same registries[].host list, maintenance.image_scan.stale_after threshold, and event bus the
// scheduled scan job and startup sweep use, so all three scan-run entry points behave consistently.
func (hdl *Handler) SetScanRunDiagnostics(
	bus *eventbus.Bus,
	staleAfter time.Duration,
	registryHosts []string,
) {
	hdl.bus = bus
	hdl.staleAfter = staleAfter
	hdl.registryHosts = registryHosts
}

// checkBody is the optional request body for POST /api/images/check.
type checkBody struct {
	Ref string `json:"ref"`
}

// CheckAll handles POST /api/images/check.
// With body {"ref":"<imageRef>"}: checks the services and containers whose reference has that
// ref's base reference, each under its own reference, and returns []ImageCheckResult.
// Without body (or empty ref): sweeps all services, returns ImageCheckSummary.
//
//nolint:contextcheck // the diagnostics deliberately outlive the request; see diagnosticContext.
func (hdl *Handler) CheckAll(resp http.ResponseWriter, req *http.Request) {
	var body checkBody

	if req.ContentLength > 0 {
		decErr := json.NewDecoder(req.Body).Decode(&body)
		if decErr != nil {
			apierr.WriteError(resp, http.StatusBadRequest, "invalid_body", "invalid request body")

			return
		}
	}

	if body.Ref != "" {
		results, err := hdl.engine.CheckByRef(req.Context(), body.Ref)
		if err != nil {
			apierr.WriteInternal(resp, "image check by ref", err)

			return
		}

		items := hdl.resultsWithReleases(req.Context(), results)

		apierr.WriteJSON(resp, "encode results", items)

		return
	}

	// A full sweep is "a scan run" (images.md §9.10.1/§9.10.4), same as the scheduled scan job and
	// the startup sweep — an operator-triggered CheckAll must not be a silent exception for either
	// end-of-scan-run diagnostic. Both run on a context detached from the request, so a client that
	// has already gotten what it needs and disconnects cannot truncate delivery of a notification
	// that must not go missing.
	//
	// Each builds its own, at the moment it runs. A sweep is minutes of registry round trips; a
	// budget started before it would already be spent by the time the diagnostic it was meant for
	// began, and the diagnostic would report a context failure instead of what it was asked to
	// look at.

	// Deferred so it runs after this CheckAll returns — "a scan run" per images.md §9.10.1 means
	// this attempt's outcome, not a snapshot taken before it — and regardless of that outcome
	// (deferred calls always run), so a registry failure does not also suppress this unrelated,
	// local diagnostic.
	defer func() {
		diagCtx, cancel := hdl.diagnosticContext(req)
		defer cancel()

		imagecheck.WarnUnmatchedRegistryHosts(diagCtx, hdl.queries, hdl.registryHosts)
	}()

	summary, releases, err := hdl.engine.Sweep(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "image check all", err)

		return
	}

	// Unlike the unmatched-host check above, staleness reflects state CheckAll just wrote, so it
	// runs only after CheckAll succeeds.
	staleCtx, cancelStale := hdl.diagnosticContext(req)
	defer cancelStale()

	imagecheck.PublishStaleImageChecks(staleCtx, hdl.queries, hdl.bus, hdl.staleAfter)

	apierr.WriteJSON(resp, "encode summary", summaryToJSON(summary, &releases))
}

// CheckService handles POST /api/services/{id}/check — checks one service.
func (hdl *Handler) CheckService(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	result, err := hdl.engine.Check(req.Context(), svc)
	if err != nil {
		apierr.WriteInternal(resp, "image check", err)

		return
	}

	items := hdl.resultsWithReleases(req.Context(), []imagecheck.Result{result})

	apierr.WriteJSON(resp, "encode result", items[0])
}

// resultsWithReleases answers the release question for what the digest check just looked at, and
// merges the two.
//
// The order is the contract: the digest check has already returned, so nothing here can delay or
// alter it. A release failure is reported inside the release object as check-failed and never as
// the endpoint's error — the caller asked whether their image moved, and that question was
// answered.
//
// Nothing is forced. The digest check these results came from reads its own cache too, so forcing
// only the tag list would make one half of the answer fresher than the other for no stated reason.
//
//nolint:funcorder // helper immediately follows the exported handlers it serves
func (hdl *Handler) resultsWithReleases(
	ctx context.Context,
	results []imagecheck.Result,
) []resultJSON {
	items := make([]resultJSON, 0, len(results))
	for idx := range results {
		items = append(items, resultToJSON(&results[idx]))
	}

	refs := make([]string, 0, len(results))
	for idx := range results {
		refs = append(refs, results[idx].ResolvedRef)
	}

	releases, err := hdl.engine.CheckReleasesForRefs(ctx, refs, false)
	if err != nil {
		apierr.LogDegraded("release check for checked refs failed", err)

		// Reported inside the release object rather than as the endpoint's error: the caller asked
		// whether their image moved and that question was answered. check-failed also keeps
		// "Runhold could not find out" distinguishable from "not checked", which an absent object
		// would collapse.
		return withFailedReleases(items, err)
	}

	if len(releases) == 0 {
		// Nothing was checked, so there is nothing to project — and no reason to scan every
		// service and container for labels that would not be read.
		return items
	}

	byRef := make(map[string]imagecheck.ReleaseResult, len(releases))
	for idx := range releases {
		byRef[releases[idx].ImageRef] = releases[idx]
	}

	defaults := hdl.engine.Defaults()
	targetLabels := hdl.targetLabels(ctx)

	for idx := range results {
		pol := labels.Read(labels.DecodeJSON(targetLabels[results[idx].ServiceID]), defaults)

		release, ok := byRef[results[idx].ResolvedRef]
		if !ok {
			// A reference the pass skipped because this target opted out still reports disabled:
			// what a target is told about release detection must not depend on whether some
			// unrelated workload happens to share the reference and keep it in the pass.
			if releaseview.DisabledFor(&pol) {
				view := releaseview.Build(nil, pol)
				items[idx].Release = &view
			}

			continue
		}

		row := release.Row()
		view := releaseview.Build(&row, pol)
		items[idx].Release = &view
	}

	return items
}

// withFailedReleases reports a release check that could not run as check-failed on every result it
// was asked about.
func withFailedReleases(items []resultJSON, cause error) []resultJSON {
	for idx := range items {
		items[idx].Release = &releaseview.ReleaseJSON{
			Status:        checkmodel.ReleaseStatusCheckFailed,
			RunningTag:    items[idx].ImageRef,
			Candidates:    []releaseview.Candidate{},
			FailureDetail: &[]string{cause.Error()}[0],
			PolicySource:  string(labels.SourceDefault),
		}
	}

	return items
}

// targetLabels maps every check target's id to its raw label blob, so a release answer is
// projected under the policy of the workload it is about rather than under the defaults.
//
// A lookup that fails yields no labels, which means the controller-wide defaults apply — the same
// answer as a target carrying none.
//
//nolint:funcorder // helper immediately follows the exported handlers it serves
func (hdl *Handler) targetLabels(ctx context.Context) map[string]string {
	targetLabels := map[string]string{}

	services, err := hdl.queries.ListServices(ctx)
	if err == nil {
		for idx := range services {
			targetLabels[services[idx].ServiceID] = services[idx].Labels.String
		}
	}

	containers, err := hdl.queries.ListContainers(ctx)
	if err == nil {
		for idx := range containers {
			targetLabels[containers[idx].ContainerID] = containers[idx].Labels.String
		}
	}

	return targetLabels
}

type resultJSON struct {
	ServiceID     string `json:"serviceId"`
	ServiceName   string `json:"serviceName"`
	ImageRef      string `json:"imageRef"`
	Platform      string `json:"platform"`
	UpdateState   string `json:"updateState"`
	PolicySource  string `json:"policySource"`
	Reason        string `json:"reason,omitempty"`
	Decision      string `json:"decision,omitempty"`
	RemoteDigest  string `json:"remoteDigest,omitempty"`
	IndexDigest   string `json:"indexDigest,omitempty"`
	FailureClass  string `json:"failureClass,omitempty"`
	FailureDetail string `json:"failureDetail,omitempty"`
	// Release is what release detection found for this reference, absent when it was not asked.
	// A release failure lives inside it as check-failed rather than failing the endpoint: the
	// digest answer beside it is the one callers act on.
	Release *releaseview.ReleaseJSON `json:"release,omitempty"`
}

type summaryJSON struct {
	Checked         int          `json:"checked"`
	Current         int          `json:"current"`
	UpdateAvailable int          `json:"updateAvailable"`
	AuthFailed      int          `json:"authFailed"`
	Pinned          int          `json:"pinned"`
	Monitor         int          `json:"monitor"`
	Releases        releasesJSON `json:"releases"`
	Results         []resultJSON `json:"results"`
}

// releasesJSON counts the release pass that ran alongside the sweep. It is separate from the
// digest counters because the two answer different questions, and a release failure never makes a
// digest check fail.
type releasesJSON struct {
	Checked             int `json:"checked"`
	MajorAvailable      int `json:"majorAvailable"`
	MinorAvailable      int `json:"minorAvailable"`
	PatchAvailable      int `json:"patchAvailable"`
	Failed              int `json:"failed"`
	SchemeNotUnderstood int `json:"schemeNotUnderstood"`
}

func resultToJSON(res *imagecheck.Result) resultJSON {
	return resultJSON{
		ServiceID:     res.ServiceID,
		ServiceName:   res.ServiceName,
		ImageRef:      res.ImageRef,
		Platform:      res.Platform,
		UpdateState:   res.UpdateState,
		PolicySource:  res.PolicySource,
		Reason:        res.Reason,
		Decision:      string(res.Decision),
		RemoteDigest:  res.RemoteDigest,
		IndexDigest:   res.IndexDigest,
		FailureClass:  res.FailureClass,
		FailureDetail: res.FailureDetail,
	}
}

func summaryToJSON(sum imagecheck.Summary, releases *imagecheck.ReleaseSummary) summaryJSON {
	items := make([]resultJSON, 0, len(sum.Results))

	for idx := range sum.Results {
		items = append(items, resultToJSON(&sum.Results[idx]))
	}

	return summaryJSON{
		Checked:         sum.Checked,
		Current:         sum.Current,
		UpdateAvailable: sum.UpdateAvailable,
		AuthFailed:      sum.AuthFailed,
		Pinned:          sum.Pinned,
		Monitor:         sum.Monitor,
		Releases: releasesJSON{
			Checked:             releases.Checked,
			MajorAvailable:      releases.MajorAvailable,
			MinorAvailable:      releases.MinorAvailable,
			PatchAvailable:      releases.PatchAvailable,
			Failed:              releases.Failed,
			SchemeNotUnderstood: releases.SchemeNotUnderstood,
		},
		Results: items,
	}
}

// List returns one aggregate row per distinct image reference tracked across services and containers.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	limit, offset := apierr.ParsePagination(req)

	items, err := imageview.List(req.Context(), hdl.queries, hdl.engine.Defaults())
	if err != nil {
		apierr.WriteInternal(resp, "list images", err)

		return
	}

	total := len(items)
	page := apierr.Paginate(items, offset, limit)

	apierr.WriteList(resp, "encode images", page, total)
}

// GetOrHistory handles GET /api/images/* and dispatches to the image aggregate
// detail or refresh-history list depending on whether the path ends with /refresh-history.
func (hdl *Handler) GetOrHistory(resp http.ResponseWriter, req *http.Request) {
	raw := decodeImageRef(chi.URLParam(req, "*"))
	ref, isHistory := strings.CutSuffix(raw, refreshHistorySuffix)

	if isHistory {
		hdl.serveRefreshHistory(resp, req, ref)

		return
	}

	hdl.serveGet(resp, req, raw)
}

// decodeImageRef undoes the percent-encoding a client may have applied to an image reference.
//
// A reference carries two characters a URL path gives its own meaning to: the slashes of a
// multi-segment repository and the colon before the tag. A client that escapes them -- the console
// builds these URLs with encodeURIComponent, which escapes both -- sends
// ghcr.io%2Forg%2Fapp%3Av1, and chi routes on the raw path whenever one is set, so the captured
// parameter is still escaped. Matching that against a stored reference never succeeds, and the
// answer is a 404 for an image that is right there.
//
// Decoding is unambiguous because a reference cannot contain a percent: the grammar allows letters,
// digits and the punctuation . _ - / : @ and nothing else. A malformed escape is left as it came,
// which then answers 404 -- the same thing it means.
func decodeImageRef(raw string) string {
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return raw
	}

	return decoded
}

//nolint:funcorder // helper immediately follows the exported GetOrHistory method it serves
func (hdl *Handler) serveGet(resp http.ResponseWriter, req *http.Request, ref string) {
	items, err := imageview.List(req.Context(), hdl.queries, hdl.engine.Defaults())
	if err != nil {
		apierr.WriteInternal(resp, "get image", err)

		return
	}

	// The row is the base reference, so any spelling of the image finds it.
	row := image.BaseRefOf(ref)

	for idx := range items {
		if items[idx].ImageRef == row {
			apierr.WriteJSON(resp, "encode image", items[idx])

			return
		}
	}

	apierr.WriteNotFound(resp)
}

// RefreshHistoryByParam returns the refresh history for a single-segment image ref
// captured via the named {imageRef} path parameter.
//
// chi prefers a named segment over a wildcard, so this is the route a one-segment reference
// reaches; GetOrHistory serves the multi-segment ones. Both spellings end in the same lookup.
func (hdl *Handler) RefreshHistoryByParam(resp http.ResponseWriter, req *http.Request) {
	hdl.serveRefreshHistory(resp, req, decodeImageRef(chi.URLParam(req, "imageRef")))
}

// RefreshHistoryFailed returns the most recent failed digest-refresh runs across all services.
func (hdl *Handler) RefreshHistoryFailed(resp http.ResponseWriter, req *http.Request) {
	const defaultLimit = 50

	runs, err := hdl.queries.ListRecentFailedImageUpdateRuns(req.Context(), defaultLimit)
	if err != nil {
		apierr.WriteInternal(resp, "list failed refresh runs", err)

		return
	}

	items := releaseview.RefreshRuns(runs)

	encErr := apierr.EncodeJSON(resp, http.StatusOK, apierr.ListJSON[releaseview.RefreshRunJSON]{
		Items: items,
		Total: len(items),
	})
	if encErr != nil {
		logger.L().
			Warn("encode failed refresh history response", slog.String("err", encErr.Error()))
	}
}

func (hdl *Handler) serveRefreshHistory(
	resp http.ResponseWriter,
	req *http.Request,
	imageRef string,
) {
	runs, err := hdl.queries.ListImageUpdateRunsByImage(req.Context(), imageRef)
	if err != nil {
		apierr.WriteInternal(resp, "list refresh runs for image", err)

		return
	}

	items := releaseview.RefreshRuns(runs)

	encErr := apierr.EncodeJSON(resp, http.StatusOK, apierr.ListJSON[releaseview.RefreshRunJSON]{
		Items: items,
		Total: len(items),
	})
	if encErr != nil {
		// Not LogDegraded: the status line is already sent, so the request did fail, and a write to
		// a hung-up socket fails with a stream error that does not wrap context.Canceled — a client
		// disconnect would still warn. A shared LogEncodeFailure is the follow-up for that.
		logger.L().Warn("encode refresh history response", slog.String("err", encErr.Error()))
	}
}

// diagnosticContext returns the context one end-of-scan-run diagnostic runs on, and must be called
// at the moment that diagnostic starts rather than anywhere earlier.
//
// It keeps the request's values -- the identity and anything else layered on -- and drops its
// cancellation, because a client that has what it needs and closes the tab has not withdrawn a
// notification the operator is owed. The budget then starts here, so what the sweep spent is not
// deducted from what the diagnostic gets.
//
// No operation semantics: these are reads. Nothing is dispatched, nothing is audited, nothing is
// leased, so opctx.Detach would be claiming a mutation that does not exist.
func (hdl *Handler) diagnosticContext(req *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(req.Context()), hdl.diagnosticBudget)
}
