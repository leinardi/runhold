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
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
)

const (
	contentTypeJSON      = "application/json"
	refreshHistorySuffix = "/refresh-history"
)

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
	// Defaults returns the controller-wide policy defaults for label resolution.
	Defaults() labels.Defaults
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
}

// New creates a Handler.
func New(queries *db.Queries, engine Checker) *Handler {
	return &Handler{queries: queries, engine: engine}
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
// With body {"ref":"<imageRef>"}: checks only services using that ref, returns []ImageCheckResult.
// Without body (or empty ref): sweeps all services, returns ImageCheckSummary.
func (hdl *Handler) CheckAll(resp http.ResponseWriter, req *http.Request) {
	var body checkBody

	if req.ContentLength > 0 {
		decErr := json.NewDecoder(req.Body).Decode(&body)
		if decErr != nil {
			apierr.WriteError(resp, http.StatusBadRequest, "invalid_body", "invalid request body")

			return
		}
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	if body.Ref != "" {
		results, err := hdl.engine.CheckByRef(req.Context(), body.Ref)
		if err != nil {
			apierr.WriteInternal(resp, "image check by ref", err)

			return
		}

		items := hdl.resultsWithReleases(req.Context(), results)

		encErr := json.NewEncoder(resp).Encode(items)
		if encErr != nil {
			apierr.WriteInternal(resp, "encode results", encErr)
		}

		return
	}

	// A full sweep is "a scan run" (images.md §9.10.1/§9.10.4), same as the scheduled scan job and
	// the startup sweep — an operator-triggered CheckAll must not be a silent exception for either
	// end-of-scan-run diagnostic. context.WithoutCancel throughout: both checks run regardless of
	// how long CheckAll took, and a client that has already gotten what it needs and disconnects
	// must not truncate delivery of a notification that must not go missing.
	diagCtx := context.WithoutCancel(req.Context())

	// Deferred so it runs after this CheckAll returns — "a scan run" per images.md §9.10.1 means
	// this attempt's outcome, not a snapshot taken before it — and regardless of that outcome
	// (deferred calls always run), so a registry failure does not also suppress this unrelated,
	// local diagnostic.
	defer imagecheck.WarnUnmatchedRegistryHosts(diagCtx, hdl.queries, hdl.registryHosts)

	summary, releases, err := hdl.engine.Sweep(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "image check all", err)

		return
	}

	// Unlike the unmatched-host check above, staleness reflects state CheckAll just wrote, so it
	// runs only after CheckAll succeeds.
	imagecheck.PublishStaleImageChecks(diagCtx, hdl.queries, hdl.bus, hdl.staleAfter)

	encErr := json.NewEncoder(resp).Encode(summaryToJSON(summary, &releases))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode summary", encErr)
	}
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

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(items[0])
	if encErr != nil {
		apierr.WriteInternal(resp, "encode result", encErr)
	}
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
		logger.L().Warn("release check for checked refs failed",
			slog.String("err", err.Error()))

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
		pol := labels.Read(decodeLabelMap(targetLabels[results[idx].ServiceID]), defaults)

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
			Status:        imagecheck.ReleaseStatusCheckFailed,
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

// decodeLabelMap reads a stored label blob. Malformed content yields no labels, for the reason
// imagestate.decodeLabels does the same: a label set nothing can parse is not a policy statement.
func decodeLabelMap(raw string) map[string]string {
	if raw == "" {
		return nil
	}

	var lblMap map[string]string

	_ = json.Unmarshal([]byte(raw), &lblMap)

	return lblMap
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

// nodePlatformJSON describes a node that runs a given image and the resolved platform digest.
type nodePlatformJSON struct {
	NodeID   string `json:"nodeId"`
	Platform string `json:"platform"`
	Digest   string `json:"digest,omitempty"`
	// SizeBytes is the registry-declared download size of the image built for this node's
	// platform, which is why it sits on the node entry rather than only on the row: an arm64 node
	// and an amd64 node run different manifests of the same reference, and those weigh different
	// amounts. Absent when no successful check has sized that platform.
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
}

// imageJSON is the JSON shape of a tracked-image aggregate row (GET /api/images).
type imageJSON struct {
	ImageRef      string             `json:"imageRef"`
	Registry      string             `json:"registry"`
	Repository    string             `json:"repository"`
	Tag           *string            `json:"tag,omitempty"`
	RunningDigest *string            `json:"runningDigest,omitempty"`
	RemoteDigest  *string            `json:"remoteDigest,omitempty"`
	IndexDigest   *string            `json:"indexDigest,omitempty"`
	Platforms     []string           `json:"platforms"`
	Nodes         []nodePlatformJSON `json:"nodes"`
	UpdateState   *string            `json:"updateState,omitempty"`
	PolicySource  *string            `json:"policySource,omitempty"`
	Decision      *string            `json:"decision,omitempty"`
	Reason        *string            `json:"reason,omitempty"`
	FailureClass  *string            `json:"failureClass,omitempty"`
	FailureDetail *string            `json:"failureDetail,omitempty"`
	LastCheckAt   *string            `json:"lastCheckAt,omitempty"`
	LastSuccessAt *string            `json:"lastSuccessAt,omitempty"`
	Anonymous     *bool              `json:"anonymous,omitempty"`
	// SizeBytes is the download size the registry declares for the platform behind the digest this
	// row reports — compressed, and never the size on a node's disk, where layers are shared
	// between images. Absent when no check has established one, which is not the same as zero.
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
	// Release is the folded release answer for this reference. The row behind it is shared by
	// every workload running the reference, so what it reports is folded across them rather than
	// taken from whichever one happened to be first — see releaseview.Aggregate.
	Release          *releaseview.ReleaseJSON `json:"release,omitempty"`
	UsedByServices   []string                 `json:"usedByServices"`
	UsedByContainers []string                 `json:"usedByContainers"`
}

type imageListResponse struct {
	Items []imageJSON `json:"items"`
	Total int         `json:"total"`
}

// List returns one aggregate row per distinct image reference tracked across services and containers.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	limit, offset := apierr.ParsePagination(req)

	items, err := hdl.listImages(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "list images", err)

		return
	}

	total := len(items)
	page := apierr.Paginate(items, offset, limit)

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(imageListResponse{Items: page, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode images", encErr)
	}
}

// GetOrHistory handles GET /api/images/* and dispatches to the image aggregate
// detail or refresh-history list depending on whether the path ends with /refresh-history.
func (hdl *Handler) GetOrHistory(resp http.ResponseWriter, req *http.Request) {
	raw := chi.URLParam(req, "*")
	ref, isHistory := strings.CutSuffix(raw, refreshHistorySuffix)

	if isHistory {
		hdl.serveRefreshHistory(resp, req, ref)

		return
	}

	hdl.serveGet(resp, req, raw)
}

// Get returns the aggregate row for the image reference captured from the wildcard path segment.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	hdl.serveGet(resp, req, chi.URLParam(req, "*"))
}

//nolint:funcorder // helper immediately follows the exported Get method it serves
func (hdl *Handler) serveGet(resp http.ResponseWriter, req *http.Request, ref string) {
	items, err := hdl.listImages(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "get image", err)

		return
	}

	for idx := range items {
		if items[idx].ImageRef == ref {
			resp.Header().Set("Content-Type", contentTypeJSON)

			encErr := json.NewEncoder(resp).Encode(items[idx])
			if encErr != nil {
				apierr.WriteInternal(resp, "encode image", encErr)
			}

			return
		}
	}

	apierr.WriteNotFound(resp)
}

//nolint:funcorder // helper immediately follows the exported List method it serves
func (hdl *Handler) listImages(ctx context.Context) ([]imageJSON, error) {
	checks, err := hdl.queries.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	services, err := hdl.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	containers, err := hdl.queries.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	nodesByImage, err := hdl.buildNodesByImage(ctx)
	if err != nil {
		return nil, fmt.Errorf("build nodes-by-image: %w", err)
	}

	// A release read that fails leaves the aggregate without release fields rather than failing
	// the listing: the Images tab's digest answer is the one operators act on, and losing the
	// whole page over an informational column would be the wrong trade.
	releases, err := hdl.queries.ListImageReleaseChecks(ctx)
	if err != nil {
		logger.L().Warn("list image release checks", slog.String("err", err.Error()))

		releases = nil
	}

	releasesByRef := make(map[string]db.ImageReleaseCheck, len(releases))
	for idx := range releases {
		releasesByRef[releases[idx].ImageRef] = releases[idx]
	}

	return buildImageAggregates(
		checks,
		services,
		containers,
		nodesByImage,
		releasesByRef,
		hdl.engine.Defaults(),
	), nil
}

//nolint:funcorder // helper immediately follows the exported List method it serves
func (hdl *Handler) buildNodesByImage(ctx context.Context) (map[string][]nodePlatformJSON, error) {
	tasks, err := hdl.queries.ListTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	nodes, err := hdl.queries.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	nodeByID := make(map[string]*db.Node, len(nodes))
	for idx := range nodes {
		nodeByID[nodes[idx].NodeID] = &nodes[idx]
	}

	// seen tracks (imageRef, nodeID) pairs to avoid duplicates.
	seen := make(map[string]struct{})
	result := make(map[string][]nodePlatformJSON)

	for idx := range tasks {
		task := &tasks[idx]

		if !task.NodeID.Valid || task.NodeID.String == "" {
			continue
		}

		nodeID := task.NodeID.String
		key := task.ImageRef + "\x00" + nodeID

		if _, dup := seen[key]; dup {
			continue
		}

		seen[key] = struct{}{}

		node, ok := nodeByID[nodeID]
		if !ok || node.OS == "" || node.Arch == "" {
			continue
		}

		digest := ""
		if task.ImageDigest.Valid {
			digest = task.ImageDigest.String
		}

		result[task.ImageRef] = append(result[task.ImageRef], nodePlatformJSON{
			NodeID:   nodeID,
			Platform: node.OS + "/" + node.Arch,
			Digest:   digest,
		})
	}

	return result, nil
}

// RefreshHistory returns the digest-refresh operation history for an image reference
// captured from the wildcard path segment.
func (hdl *Handler) RefreshHistory(resp http.ResponseWriter, req *http.Request) {
	hdl.serveRefreshHistory(resp, req, chi.URLParam(req, "*"))
}

// RefreshHistoryByParam returns the refresh history for a single-segment image ref
// captured via the named {imageRef} path parameter.
func (hdl *Handler) RefreshHistoryByParam(resp http.ResponseWriter, req *http.Request) {
	hdl.serveRefreshHistory(resp, req, chi.URLParam(req, "imageRef"))
}

// RefreshHistoryFailed returns the most recent failed digest-refresh runs across all services.
func (hdl *Handler) RefreshHistoryFailed(resp http.ResponseWriter, req *http.Request) {
	const defaultLimit = 50

	runs, err := hdl.queries.ListRecentFailedImageUpdateRuns(req.Context(), defaultLimit)
	if err != nil {
		apierr.WriteInternalError(resp, err)

		return
	}

	items := make([]refreshRunJSON, 0, len(runs))
	for idx := range runs {
		items = append(items, refreshRunToJSON(&runs[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(struct {
		Items []refreshRunJSON `json:"items"`
		Total int              `json:"total"`
	}{Items: items, Total: len(items)})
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
		apierr.WriteInternalError(resp, err)

		return
	}

	items := make([]refreshRunJSON, 0, len(runs))
	for idx := range runs {
		items = append(items, refreshRunToJSON(&runs[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(struct {
		Items []refreshRunJSON `json:"items"`
		Total int              `json:"total"`
	}{Items: items, Total: len(items)})
	if encErr != nil {
		logger.L().Warn("encode refresh history response", slog.String("err", encErr.Error()))
	}
}

// refreshRunJSON is the JSON shape for a single digest-refresh history entry.
type refreshRunJSON struct {
	ID string `json:"id"`
	// TargetType, TargetID and TargetName are the run's target identity, the same triple the audit
	// log uses. ServiceID is kept beside them for the targets that have one -- every existing
	// client reads it -- and is absent for a Compose workload, which has no service ID rather than
	// one worth guessing at.
	TargetType string  `json:"targetType"`
	TargetID   string  `json:"targetId"`
	TargetName *string `json:"targetName,omitempty"`
	ServiceID  *string `json:"serviceId,omitempty"`
	ImageRef   string  `json:"imageRef"`
	OldDigest  *string `json:"oldDigest,omitempty"`
	NewDigest  *string `json:"newDigest,omitempty"`
	Outcome    string  `json:"outcome"`
	// Decision is the policy-decision class the outcome maps to. Required by the contract, and
	// derived through the one mapping both history endpoints share rather than restated here.
	Decision      string  `json:"decision"`
	FailureClass  *string `json:"failureClass,omitempty"`
	FailureDetail *string `json:"failureDetail,omitempty"`
	Actor         string  `json:"actor"`
	StartedAt     string  `json:"startedAt"`
	FinishedAt    *string `json:"finishedAt,omitempty"`
}

func refreshRunToJSON(run *db.ImageUpdateHistory) refreshRunJSON {
	rec := refreshRunJSON{
		ID:         run.ID,
		TargetType: run.TargetType,
		TargetID:   run.TargetID,
		ImageRef:   run.ImageRef,
		Outcome:    run.Outcome,
		Decision:   maintenance.DecisionOfOutcome(run.Outcome),
		Actor:      run.Actor,
		StartedAt:  time.Unix(run.StartedAt, 0).UTC().Format(time.RFC3339),
	}

	if run.TargetName.Valid {
		rec.TargetName = &run.TargetName.String
	}

	// Only for a target that actually has a service ID: answering with a Compose workload's ID
	// here would hand a client something it would then look up as a Swarm service.
	if run.TargetType == string(audit.TargetService) {
		rec.ServiceID = &run.TargetID
	}

	if run.OldDigest.Valid {
		rec.OldDigest = &run.OldDigest.String
	}

	if run.NewDigest.Valid {
		rec.NewDigest = &run.NewDigest.String
	}

	if run.FailureClass.Valid {
		rec.FailureClass = &run.FailureClass.String
	}

	if run.FailureDetail.Valid {
		rec.FailureDetail = &run.FailureDetail.String
	}

	if run.FinishedAt.Valid {
		ts := time.Unix(run.FinishedAt.Int64, 0).UTC().Format(time.RFC3339)
		rec.FinishedAt = &ts
	}

	return rec
}

func buildImageAggregates(
	checks []db.ImageCheck,
	services []db.Service,
	containers []db.Container,
	nodesByImage map[string][]nodePlatformJSON,
	releasesByRef map[string]db.ImageReleaseCheck,
	defaults labels.Defaults,
) []imageJSON {
	agg := make(map[string]*imageJSON)

	for idx := range services {
		svc := &services[idx]
		img := getOrCreateAggregate(agg, svc.ImageRef)
		img.UsedByServices = append(img.UsedByServices, svc.ServiceID)

		if img.RunningDigest == nil && svc.ImageDigest.Valid && svc.ImageDigest.String != "" {
			digest := svc.ImageDigest.String
			img.RunningDigest = &digest
		}
	}

	for idx := range containers {
		cnt := &containers[idx]
		img := getOrCreateAggregate(agg, cnt.ImageRef)
		img.UsedByContainers = append(img.UsedByContainers, cnt.ContainerID)

		if img.RunningDigest == nil && cnt.ImageDigest.Valid && cnt.ImageDigest.String != "" {
			digest := cnt.ImageDigest.String
			img.RunningDigest = &digest
		}
	}

	// checks is keyed by the reference the engine actually resolved and checked (engine.go
	// persistCheck), which can differ from a contributing service's declared ImageRef under a
	// runhold.declared-image override. Group by that resolved key, but look each service's own
	// entry up individually below (via resolvedImageRef) rather than merging this map's buckets
	// directly onto the declared-ref-keyed aggregate — a blanket merge by resolved key would
	// create a second, orphaned aggregate row whenever a resolved ref differs from every
	// declared ref, and would let one service's checks blend into another's under a shared
	// declared ref that happens to collide only by name.
	checksByResolvedRef := make(map[string][]db.ImageCheck, len(checks))
	for idx := range checks {
		resolvedRef := checks[idx].ImageRef
		checksByResolvedRef[resolvedRef] = append(checksByResolvedRef[resolvedRef], checks[idx])
	}

	for imageRef, nodes := range nodesByImage {
		img := getOrCreateAggregate(agg, imageRef)
		img.Nodes = nodes
	}

	applyCheckDataToServiceAggregates(agg, services, checksByResolvedRef, releasesByRef, defaults)
	applyCheckDataToContainerOnlyAggregates(agg, containers, checksByResolvedRef)
	applyReleaseToAggregates(agg, services, containers, releasesByRef, defaults)

	result := make([]imageJSON, 0, len(agg))
	for _, img := range agg {
		result = append(result, *img)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ImageRef < result[j].ImageRef
	})

	return result
}

// setNodeSizes gives each node entry the size of the image built for that node's platform, from
// one service's checks.
//
// The row-level size answers "how big is this image", which one number can only answer for one
// platform: a cluster running the same reference on amd64 and arm64 nodes has two answers, and the
// node entry is where each belongs.
//
// It is driven by the same service whose check data the row reports, and it overwrites rather than
// filling gaps. Two services can declare one reference and resolve to different images through a
// runhold.declared-image override, and stamping the loser's per-platform sizes onto the winner's
// row would describe an image this row does not otherwise report — the same cross-contamination
// the per-service check lookup exists to prevent.
func setNodeSizes(img *imageJSON, checks []db.ImageCheck) {
	if len(img.Nodes) == 0 {
		return
	}

	sizes := make(map[string]int64, len(checks))

	for idx := range checks {
		chk := &checks[idx]
		if chk.SizeBytes.Valid {
			sizes[chk.Platform] = chk.SizeBytes.Int64
		}
	}

	for idx := range img.Nodes {
		node := &img.Nodes[idx]
		node.SizeBytes = nil

		if size, ok := sizes[node.Platform]; ok {
			node.SizeBytes = &size
		}
	}
}

// applyCheckDataToServiceAggregates picks, per service, the highest-priority update state among
// its checks and applies that winning check's data (digest/failure/anonymous/timestamps) onto the
// service's own aggregate — see buildImageAggregates' checksByResolvedRef comment for why this
// must be per-service rather than a blanket merge by resolved key.
func applyCheckDataToServiceAggregates(
	agg map[string]*imageJSON,
	services []db.Service,
	checksByResolvedRef map[string][]db.ImageCheck,
	releasesByRef map[string]db.ImageReleaseCheck,
	defaults labels.Defaults,
) {
	for idx := range services {
		svc := &services[idx]
		img := agg[svc.ImageRef]

		if img == nil {
			continue
		}

		resolvedRef := resolvedImageRef(svc, defaults)
		svcChecks := checksByResolvedRef[resolvedRef]

		state, src, rsn, checkData := deriveImageStateForService(img, svc, svcChecks, defaults)

		var releaseRow *db.ImageReleaseCheck

		stored, hasRelease := releasesByRef[resolvedRef]
		if hasRelease {
			releaseRow = &stored
		}

		state, rsn = overlayServiceRelease(state, rsn, svc, releaseRow, defaults)

		if state == "" ||
			imageStatePriority(state) <= imageStatePriority(ptrOrEmpty(img.UpdateState)) {
			continue
		}

		stateCopy := state
		img.UpdateState = &stateCopy

		img.PolicySource = &src
		dec := string(imagecheck.DecisionForState(state, rsn))

		img.Decision = &dec
		if rsn != "" {
			img.Reason = &rsn
		}

		// The winning service's own check data becomes the aggregate's displayed digest/
		// failure/anonymous fields — the previous shared, declared-ref-keyed merge could show
		// one service's registry state (including no-credential/anonymous) on a row backed by
		// a different service's actual check.
		// Never nil: the schema says this is a list, and an aggregate whose winning service has no
		// check rows yet has an empty one rather than no answer at all.
		img.Platforms = orEmptyStrings(checkData.Platforms)
		img.RemoteDigest = checkData.RemoteDigest
		img.IndexDigest = checkData.IndexDigest
		img.Anonymous = checkData.Anonymous
		img.FailureClass = checkData.FailureClass
		img.FailureDetail = checkData.FailureDetail
		img.LastCheckAt = checkData.LastCheckAt
		img.LastSuccessAt = checkData.LastSuccessAt
		img.SizeBytes = checkData.SizeBytes
		setNodeSizes(img, svcChecks)
	}
}

// overlayServiceRelease applies the same major-available rule the per-target surfaces apply, so
// the Images tab and the Workloads list cannot disagree about the same image.
//
// It is applied per contributing service rather than once per aggregate, because the rule reads
// that service's own policy: a service that turned release detection off is not raised by a
// release it declined, even when a sibling service running the same image is.
func overlayServiceRelease(
	state, reason string,
	svc *db.Service,
	release *db.ImageReleaseCheck,
	defaults labels.Defaults,
) (overlaidState, overlaidReason string) {
	if release == nil {
		return state, reason
	}

	pol := labels.Read(decodeLabelMap(svc.Labels.String), defaults)

	overlaid, overlayReason, applies := imagestate.MajorAvailableOverlay(state, release, &pol)
	if !applies {
		return state, reason
	}

	return overlaid, overlayReason
}

// applyCheckDataToContainerOnlyAggregates fills in check-derived fields (lastCheckAt,
// lastSuccessAt, digests, failure info) for an aggregate whose ImageRef no current service
// resolves to, so buildImageAggregates' services loop never touched it — it can still have real
// image_checks rows: a service that used to declare this exact reference may have been removed
// while a container using it remains (the same situation imagecheck.PublishStaleImageChecks
// accounts for when deciding this row is still tracked, not orphaned). Containers carry no
// runhold.declared-image/DeclaredImageRef override, so their own ImageRef is already the resolved
// key to look up — no update-state/decision/policy fields apply here (those need a service's
// labels.Policy), only the check-derived fields applyCheckData fills in.
func applyCheckDataToContainerOnlyAggregates(
	agg map[string]*imageJSON,
	containers []db.Container,
	checksByResolvedRef map[string][]db.ImageCheck,
) {
	for idx := range containers {
		cnt := &containers[idx]
		img := agg[cnt.ImageRef]

		if img == nil || img.LastCheckAt != nil {
			continue
		}

		cntChecks := checksByResolvedRef[cnt.ImageRef]
		if len(cntChecks) == 0 {
			continue
		}

		applyCheckData(img, cntChecks)
	}
}

// applyReleaseToAggregates folds one release row onto the aggregate row that shares its reference.
//
// The Images tab shows one row per reference, and that row has no single policy: the workloads
// running it can each have their own. So the answer is folded rather than picked — the detection
// stands while any of them still wants it, and the policy source is reported as mixed when they
// reached theirs from different places. A reference every workload has opted out of reports
// disabled, which is the honest reading of "nobody is asking".
//
// The row is looked up under the reference the engine actually resolved and checked, which a
// runhold.declared-image override can point somewhere other than the declared one — the same
// lookup rule the check data beside it uses.
func applyReleaseToAggregates(
	agg map[string]*imageJSON,
	services []db.Service,
	containers []db.Container,
	releasesByRef map[string]db.ImageReleaseCheck,
	defaults labels.Defaults,
) {
	policies := make(map[string][]labels.Policy, len(agg))
	resolved := make(map[string]string, len(agg))

	for idx := range services {
		svc := &services[idx]
		if agg[svc.ImageRef] == nil {
			continue
		}

		policies[svc.ImageRef] = append(
			policies[svc.ImageRef],
			labels.Read(decodeLabelMap(svc.Labels.String), defaults),
		)
		rememberResolved(resolved, svc.ImageRef, resolvedImageRef(svc, defaults), releasesByRef)
	}

	for idx := range containers {
		cnt := &containers[idx]
		if agg[cnt.ImageRef] == nil {
			continue
		}

		policies[cnt.ImageRef] = append(
			policies[cnt.ImageRef],
			labels.Read(decodeLabelMap(cnt.Labels.String), defaults),
		)
		// A container carries no declared-image override, so its own reference is the resolved key.
		rememberResolved(resolved, cnt.ImageRef, cnt.ImageRef, releasesByRef)
	}

	for imageRef, img := range agg {
		row, ok := releasesByRef[resolved[imageRef]]
		if !ok {
			continue
		}

		view := releaseview.Aggregate(&row, policies[imageRef])
		img.Release = &view
	}
}

// rememberResolved records which resolved reference an aggregate's release row is read from,
// preferring one that actually has a row. Users of a declared reference normally resolve to the
// same place; when a declared-image override makes them differ, the answer comes from a resolved
// reference release detection has actually looked at rather than from one it has never seen.
func rememberResolved(
	resolved map[string]string,
	declaredRef, resolvedRef string,
	releasesByRef map[string]db.ImageReleaseCheck,
) {
	current, seen := resolved[declaredRef]
	if seen {
		_, currentHasRow := releasesByRef[current]
		if currentHasRow {
			return
		}
	}

	resolved[declaredRef] = resolvedRef
}

// orEmptyStrings keeps a JSON array an array. A null where the contract says list reads as "no
// information" to a client, which is a different statement from "none".
func orEmptyStrings(values []string) []string {
	if values == nil {
		return []string{}
	}

	return values
}

func getOrCreateAggregate(agg map[string]*imageJSON, imageRef string) *imageJSON {
	img, ok := agg[imageRef]
	if ok {
		return img
	}

	img = &imageJSON{
		ImageRef:         imageRef,
		Platforms:        []string{},
		Nodes:            []nodePlatformJSON{},
		UsedByServices:   []string{},
		UsedByContainers: []string{},
	}

	parsed, parseErr := image.Parse(imageRef)
	if parseErr == nil {
		img.Registry = parsed.Registry
		img.Repository = parsed.Repository

		if parsed.HasTag {
			tag := parsed.Tag
			img.Tag = &tag
		}
	}

	agg[imageRef] = img

	return img
}

// applyCheckData folds per-platform image_checks rows into one image-level aggregate. checks is
// ordered by last_check_at DESC (ListImageChecks), so "first row seen" is "most recently
// attempted" — the right criterion for FailureClass/FailureDetail/LastCheckAt (the latest attempt,
// whether it succeeded or not), but the wrong one for RemoteDigest/IndexDigest/Anonymous: those
// describe the last *successful* resolution, which is not necessarily the most recently *checked*
// platform. Picking the digest of a stale-but-once-successful platform while a different,
// more-recently-succeeded platform's digest and credential state are ignored would report an
// aggregate that no single check actually produced. bestSuccess tracks the row with the greatest
// last_success_at instead, so RemoteDigest, IndexDigest, and Anonymous always come from the same,
// most-recently-succeeded row.
// resolvedImageRef reproduces the same reference the engine actually resolved and persisted
// image_checks under (engine.go DetermineResolveRef / persistCheck), so a lookup by this value
// matches the check rows for this specific service rather than colliding with another service
// that happens to share the same declared ImageRef but carries a different override.
func resolvedImageRef(svc *db.Service, defaults labels.Defaults) string {
	parsed, _ := image.Parse(svc.ImageRef)

	var lblMap map[string]string
	if svc.Labels.Valid {
		_ = json.Unmarshal([]byte(svc.Labels.String), &lblMap)
	}

	pol := labels.Read(lblMap, defaults)
	_, resolvedRefStr := imagecheck.DetermineResolveRef(svc, &pol, parsed)

	return resolvedRefStr
}

func applyCheckData(img *imageJSON, checks []db.ImageCheck) {
	var bestSuccess *db.ImageCheck

	for idx := range checks {
		chk := &checks[idx]
		img.Platforms = append(img.Platforms, chk.Platform)

		if chk.LastSuccessAt.Valid &&
			(bestSuccess == nil || chk.LastSuccessAt.Int64 > bestSuccess.LastSuccessAt.Int64) {
			bestSuccess = chk
		}

		if img.FailureClass == nil && chk.FailureClass.Valid {
			cls := chk.FailureClass.String
			img.FailureClass = &cls
		}

		if img.FailureDetail == nil && chk.FailureDetail.Valid {
			detail := chk.FailureDetail.String
			img.FailureDetail = &detail
		}

		if img.LastCheckAt == nil {
			lastCheck := time.Unix(chk.LastCheckAt, 0).UTC().Format(time.RFC3339)
			img.LastCheckAt = &lastCheck
		}
	}

	if bestSuccess == nil {
		return
	}

	if bestSuccess.RemoteDigest.Valid {
		digest := bestSuccess.RemoteDigest.String
		img.RemoteDigest = &digest
	}

	if bestSuccess.IndexDigest.Valid {
		digest := bestSuccess.IndexDigest.String
		img.IndexDigest = &digest
	}

	if bestSuccess.LastSuccessAt.Valid {
		lastSuccess := time.Unix(bestSuccess.LastSuccessAt.Int64, 0).UTC().Format(time.RFC3339)
		img.LastSuccessAt = &lastSuccess
	}

	if bestSuccess.SizeBytes.Valid {
		size := bestSuccess.SizeBytes.Int64
		img.SizeBytes = &size
	}

	anon := bestSuccess.Anonymous
	img.Anonymous = &anon
}

// Priority levels for imageStatePriority. Higher = more actionable.
const (
	prioAuthFailed      = 5
	prioUpdateAvailable = 4
	prioMajorAvailable  = 3
)

// imageStatePriority returns a numeric priority for a given update state so that
// the most actionable state wins when multiple services share the same image ref.
// Higher number = higher priority.
func imageStatePriority(state string) int {
	switch state {
	case imagecheck.StateAuthFailed, imagecheck.StateForbidden,
		imagecheck.StateRegistryError, imagecheck.StateManifestMismatch, imagecheck.StateNoCredential:
		return prioAuthFailed
	case imagecheck.StateUpdateAvailable:
		return prioUpdateAvailable
	case imagecheck.StateMajorAvailable:
		// Above current, because there is something to tell the operator; below
		// update-available, because that one has an action behind it and this one does not.
		return prioMajorAvailable
	case imagecheck.StateCurrent:
		return 2
	case imagecheck.StateMonitor:
		return 1
	case imagecheck.StatePinned, imagecheck.StateSemverPinned:
		return 0
	default:
		return -1
	}
}

func ptrOrEmpty(ptr *string) string {
	if ptr == nil {
		return ""
	}

	return *ptr
}

// deriveImageStateForService returns the update state, policy source, and reason for a single
// service's contribution to an image aggregate, plus the check data (checkData) behind that
// state — folded from svcChecks, which the caller has already looked up under this specific
// service's own resolved reference (resolvedImageRef), not the shared declared img.ImageRef.
// Two services can declare the same img.ImageRef but resolve to different images via a
// runhold.declared-image override; deriving state from img's shared, blended fields instead of
// this service's own svcChecks would let one service's check data leak into another's reported
// state. The caller is responsible for choosing the highest-priority result across all services
// that share the same image ref, and for copying checkData onto the aggregate only when this
// service's state wins that comparison.
func deriveImageStateForService(
	img *imageJSON,
	svc *db.Service,
	svcChecks []db.ImageCheck,
	defaults labels.Defaults,
) (state, policySource, reason string, checkData *imageJSON) {
	checkData = &imageJSON{}
	applyCheckData(checkData, svcChecks)

	parsed, parseErr := image.Parse(img.ImageRef)

	var lblMap map[string]string

	if svc.Labels.Valid {
		jsonErr := json.Unmarshal([]byte(svc.Labels.String), &lblMap)
		if jsonErr != nil {
			lblMap = nil
		}
	}

	pol := labels.Read(lblMap, defaults)
	polSrc := string(pol.UpdateSource)

	// Pin classification must use the effective resolved reference (runhold.declared-image label
	// or DeclaredImageRef override), not the base img.ImageRef — a pinned base reference with a
	// floating override is checked against the override (engine.go DetermineResolveRef doc), so
	// classifying off the base ref alone can call a floating, actively-checked image "pinned" and
	// hide its real state (including a recorded no-credential/auth failure) entirely.
	if parseErr == nil {
		resolveRef, _ := imagecheck.DetermineResolveRef(svc, &pol, parsed)
		pinPolicySource := polSrc

		if pol.UpdateSource != labels.SourceLabel {
			pinPolicySource = string(labels.SourceInferred)
		}

		if image.IsDigestPinned(resolveRef) {
			return imagecheck.StatePinned, pinPolicySource,
				"image is digest-pinned with an immutable reference", checkData
		}

		if image.IsSemverPinned(resolveRef) {
			return imagecheck.StateSemverPinned, pinPolicySource,
				fmt.Sprintf(
					"%q is a semver-pinned tag; same-reference digest refresh not applicable",
					resolveRef.Tag,
				), checkData
		}
	}

	// runhold.update=disabled means "stop observing entirely" — a stale cached failure from
	// before the label was set must not leak through. This is the one case that legitimately
	// takes priority over a recorded failure.
	if pol.Update == labels.UpdateDisabled {
		return imagecheck.StateMonitor, polSrc, "update checks disabled by runhold.update=disabled label", checkData
	}

	// A recorded registry failure always surfaces, even under monitor-only policy: monitor mode
	// still runs checks and depends on registry connectivity, so hiding a no-credential or
	// auth-failed check behind "monitor" is exactly the silent-degradation images.md §9.10.2
	// exists to prevent. host is derived the same way the engine resolved it (declared-image
	// override aware), not from img.ImageRef alone, so the message names the registry actually
	// checked.
	if checkData.FailureClass != nil {
		resolveRef, _ := imagecheck.DetermineResolveRef(svc, &pol, parsed)
		failureClass := *checkData.FailureClass

		return imagecheck.FailureState(failureClass), polSrc,
			imagecheck.FailureReason(failureClass, resolveRef.Registry), checkData
	}

	if pol.Update == labels.UpdateMonitorOnly {
		return imagecheck.StateMonitor, polSrc, "monitor-only policy; showing status without updating", checkData
	}

	if checkData.RemoteDigest != nil {
		runningDigest := ptrOrEmpty(img.RunningDigest)

		if runningDigest != "" && runningDigest == *checkData.RemoteDigest {
			return imagecheck.StateCurrent, polSrc,
				"running digest matches remote digest; image is up to date", checkData
		}

		return imagecheck.StateUpdateAvailable, polSrc,
			fmt.Sprintf(
				"%q is a floating tag; remote digest differs from running digest",
				img.ImageRef,
			), checkData
	}

	return "", polSrc, "", checkData
}
