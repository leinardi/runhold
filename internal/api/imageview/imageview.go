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

// Package imageview is the tracked-image aggregate the images endpoints serve: one row per distinct
// image reference across services and containers, with the check data, update state, release answer
// and per-node platforms folded onto it.
//
// It is a package of its own, beside consumerview and releaseview, so the aggregation can be read
// and tested apart from the HTTP handler that serves it; the per-service state it folds comes from
// internal/imagestate, the same derivation the services and workloads surfaces use.
package imageview

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
)

// Queries is the read surface List needs. *db.Queries satisfies it.
type Queries interface {
	ListImageChecks(ctx context.Context) ([]db.ImageCheck, error)
	ListServices(ctx context.Context) ([]db.Service, error)
	ListContainers(ctx context.Context) ([]db.Container, error)
	ListTasks(ctx context.Context) ([]db.Task, error)
	ListNodes(ctx context.Context) ([]db.Node, error)
	ListImageReleaseChecks(ctx context.Context) ([]db.ImageReleaseCheck, error)
}

// NodePlatformJSON describes a node that runs a given image and the resolved platform digest.
type NodePlatformJSON struct {
	NodeID   string `json:"nodeId"`
	Platform string `json:"platform"`
	Digest   string `json:"digest,omitempty"`
	// SizeBytes is the registry-declared download size of the image built for this node's
	// platform, which is why it sits on the node entry rather than only on the row: an arm64 node
	// and an amd64 node run different manifests of the same reference, and those weigh different
	// amounts. Absent when no successful check has sized that platform.
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
}

// ImageJSON is the JSON shape of a tracked-image aggregate row (GET /api/images).
type ImageJSON struct {
	ImageRef      string             `json:"imageRef"`
	Registry      string             `json:"registry"`
	Repository    string             `json:"repository"`
	Tag           *string            `json:"tag,omitempty"`
	RunningDigest *string            `json:"runningDigest,omitempty"`
	RemoteDigest  *string            `json:"remoteDigest,omitempty"`
	IndexDigest   *string            `json:"indexDigest,omitempty"`
	Platforms     []string           `json:"platforms"`
	Nodes         []NodePlatformJSON `json:"nodes"`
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

// List returns one aggregate row per distinct image reference tracked across services and
// containers, sorted by reference. defaults are the controller-wide label defaults every target's
// policy is read with.
func List(ctx context.Context, queries Queries, defaults labels.Defaults) ([]ImageJSON, error) {
	checks, err := queries.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	services, err := queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	containers, err := queries.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	nodesByImage, err := nodesByImage(ctx, queries)
	if err != nil {
		return nil, fmt.Errorf("build nodes-by-image: %w", err)
	}

	// A release read that fails leaves the aggregate without release fields rather than failing
	// the listing: the Images tab's digest answer is the one operators act on, and losing the
	// whole page over an informational column would be the wrong trade.
	releases, err := queries.ListImageReleaseChecks(ctx)
	if err != nil {
		apierr.LogDegraded("list image release checks", err)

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
		defaults,
	), nil
}

// nodesByImage maps each image reference to the nodes running one of its Swarm tasks, with the
// node's platform and the task's running digest.
func nodesByImage(ctx context.Context, queries Queries) (map[string][]NodePlatformJSON, error) {
	tasks, err := queries.ListTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	nodes, err := queries.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	nodeByID := make(map[string]*db.Node, len(nodes))
	for idx := range nodes {
		nodeByID[nodes[idx].NodeID] = &nodes[idx]
	}

	// seen tracks (imageRef, nodeID) pairs to avoid duplicates.
	seen := make(map[string]struct{})
	result := make(map[string][]NodePlatformJSON)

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

		result[task.ImageRef] = append(result[task.ImageRef], NodePlatformJSON{
			NodeID:   nodeID,
			Platform: node.OS + "/" + node.Arch,
			Digest:   digest,
		})
	}

	return result, nil
}

func buildImageAggregates(
	checks []db.ImageCheck,
	services []db.Service,
	containers []db.Container,
	nodesByImage map[string][]NodePlatformJSON,
	releasesByRef map[string]db.ImageReleaseCheck,
	defaults labels.Defaults,
) []ImageJSON {
	agg := make(map[string]*ImageJSON)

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

		// Bare, like a service's: the row keeps the repo digest the agent picked from RepoDigests.
		if img.RunningDigest == nil && cnt.ImageDigest.Valid && cnt.ImageDigest.String != "" {
			digest := image.DigestOf(cnt.ImageDigest.String)
			img.RunningDigest = &digest
		}
	}

	// checks is keyed by the reference the engine actually resolved and checked (imagecheck
	// persistCheck), which can differ from a contributing service's declared ImageRef under a
	// runhold.declared-image override. Group by that resolved key, but look each service's own
	// entry up individually below (via imagestate.ResolvedImageRef) rather than merging this map's buckets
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

	result := make([]ImageJSON, 0, len(agg))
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
func setNodeSizes(img *ImageJSON, checks []db.ImageCheck) {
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
	agg map[string]*ImageJSON,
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

		resolvedRef := imagestate.ResolvedImageRef(svc, defaults)
		svcChecks := checksByResolvedRef[resolvedRef]

		checkData := &ImageJSON{}
		applyCheckData(checkData, svcChecks)

		var releaseRow *db.ImageReleaseCheck

		stored, hasRelease := releasesByRef[resolvedRef]
		if hasRelease {
			releaseRow = &stored
		}

		state, src, rsn := serviceState(img, svc, checkData, releaseRow, defaults)

		if state == "" ||
			imageStatePriority(state) <= imageStatePriority(ptrOrEmpty(img.UpdateState)) {
			continue
		}

		stateCopy := state
		img.UpdateState = &stateCopy

		img.PolicySource = &src
		dec := string(checkmodel.DecisionForState(state, rsn))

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

// serviceState is one service's contribution to its aggregate row: the state imagestate derives for
// the service, including the major-available overlay, from the check data folded for that
// service's own resolved reference (checkData) — never from the row's shared, blended fields,
// which could carry a different service's check under the same declared reference. The caller
// keeps the highest-priority answer across the services sharing the row.
//
// The comparison digest is the row's running digest, which is what this surface has always compared
// against, rather than the service's own.
func serviceState(
	img *ImageJSON,
	svc *db.Service,
	checkData *ImageJSON,
	release *db.ImageReleaseCheck,
	defaults labels.Defaults,
) (state, policySource, reason string) {
	target := checkmodel.TargetFromService(svc)
	target.RunningDigest = ptrOrEmpty(img.RunningDigest)

	return imagestate.DeriveForTarget(&target, foldedCheck(checkData), release, defaults)
}

// foldedCheck restates the check data applyCheckData folded from a service's per-platform rows as
// the single row imagestate derives from: the most recent attempt's failure class and the most
// recent success's remote digest. Nil when the fold found neither, which imagestate reads as "no
// check yet".
func foldedCheck(checkData *ImageJSON) *db.ImageCheck {
	if checkData.FailureClass == nil && checkData.RemoteDigest == nil {
		return nil
	}

	chk := &db.ImageCheck{}

	if checkData.FailureClass != nil {
		chk.FailureClass = sql.NullString{String: *checkData.FailureClass, Valid: true}
	}

	if checkData.RemoteDigest != nil {
		chk.RemoteDigest = sql.NullString{String: *checkData.RemoteDigest, Valid: true}
	}

	return chk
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
	agg map[string]*ImageJSON,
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
	agg map[string]*ImageJSON,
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
			labels.Read(labels.DecodeJSON(svc.Labels.String), defaults),
		)
		rememberResolved(
			resolved,
			svc.ImageRef,
			imagestate.ResolvedImageRef(svc, defaults),
			releasesByRef,
		)
	}

	for idx := range containers {
		cnt := &containers[idx]
		if agg[cnt.ImageRef] == nil {
			continue
		}

		policies[cnt.ImageRef] = append(
			policies[cnt.ImageRef],
			labels.Read(labels.DecodeJSON(cnt.Labels.String), defaults),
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

func getOrCreateAggregate(agg map[string]*ImageJSON, imageRef string) *ImageJSON {
	img, ok := agg[imageRef]
	if ok {
		return img
	}

	img = &ImageJSON{
		ImageRef:         imageRef,
		Platforms:        []string{},
		Nodes:            []NodePlatformJSON{},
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
func applyCheckData(img *ImageJSON, checks []db.ImageCheck) {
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
	case checkmodel.StateAuthFailed, checkmodel.StateForbidden,
		checkmodel.StateRegistryError, checkmodel.StateManifestMismatch, checkmodel.StateNoCredential:
		return prioAuthFailed
	case checkmodel.StateUpdateAvailable:
		return prioUpdateAvailable
	case checkmodel.StateMajorAvailable:
		// Above current, because there is something to tell the operator; below
		// update-available, because that one has an action behind it and this one does not.
		return prioMajorAvailable
	case checkmodel.StateCurrent:
		return 2
	case checkmodel.StateMonitor:
		return 1
	case checkmodel.StatePinned, checkmodel.StateSemverPinned:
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
