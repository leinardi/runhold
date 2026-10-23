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

// Package imageview is the tracked-image aggregate the images endpoints serve: one row per base
// reference (image.BaseRefOf) across services and containers, with the check data, update state,
// release answer and per-node platforms folded onto it.
//
// It is a package of its own, beside consumerview and releaseview, so the aggregation can be read
// and tested apart from the HTTP handler that serves it; the per-workload state it folds comes from
// internal/imagestate, the same derivation the services and workloads surfaces use.
package imageview

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/consumerview"
	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/composeplan"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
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
	// UsedBy names what UsedByServices and UsedByContainers list by ID, services first: an ID is a
	// string nobody recognizes, and the row's consumers are read by name.
	UsedBy []consumerview.Consumer `json:"usedBy"`
}

// List returns one aggregate row per base reference tracked across services and containers, sorted
// by reference. defaults are the controller-wide label defaults every target's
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

// nodesByImage maps each row's base reference to the nodes running one of its Swarm tasks, with the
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

	// seen tracks (row, node, digest) triples to avoid duplicates.
	seen := make(map[string]struct{})
	result := make(map[string][]NodePlatformJSON)

	for idx := range tasks {
		task := &tasks[idx]

		if !task.NodeID.Valid || task.NodeID.String == "" {
			continue
		}

		nodeID := task.NodeID.String
		row := image.BaseRefOf(task.ImageRef)
		// The digest is part of the key: one row spans every digest of its tag, and a node midway
		// through a rollout runs two of them.
		key := row + "\x00" + nodeID + "\x00" + task.ImageDigest.String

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

		result[row] = append(result[row], NodePlatformJSON{
			NodeID: nodeID,
			// The spelling a check row's platform uses, so setNodeSizes finds the node's size.
			Platform: registry.NormalizePlatform(node.OS, node.Arch).String(),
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

	// The services each row lists, so a Swarm task's container is not listed again beside its own
	// service: the service is the workload, and listing both counts one workload twice.
	listedServices := make(map[*ImageJSON]map[string]bool)

	for idx := range services {
		svc := &services[idx]
		img := getOrCreateAggregate(agg, svc.ImageRef)
		img.UsedByServices = append(img.UsedByServices, svc.ServiceID)
		img.UsedBy = append(
			img.UsedBy,
			consumerview.Consumer{
				Type: string(consumers.ConsumerService),
				ID:   svc.ServiceID,
				Name: svc.Name,
			},
		)

		if listedServices[img] == nil {
			listedServices[img] = make(map[string]bool)
		}

		listedServices[img][svc.ServiceID] = true

		// Shown, never compared: a row can hold workloads on several digests, and each one's state
		// is derived from its own.
		if img.RunningDigest == nil && svc.ImageDigest.Valid && svc.ImageDigest.String != "" {
			digest := svc.ImageDigest.String
			img.RunningDigest = &digest
		}
	}

	addContainerRows(agg, containers, listedServices)

	// checks is keyed by the reference the engine actually resolved and checked (imagecheck
	// persistCheck), which can differ from a workload's declared ImageRef under a
	// runhold.declared-image override. Each workload looks its own entry up under its own resolved
	// reference rather than this map's buckets being merged onto rows: a blanket merge by resolved
	// key would create an orphaned row whenever a resolved ref differs from every declared ref, and
	// would let one workload's checks blend into another's on a row they share.
	checksByResolvedRef := make(map[string][]db.ImageCheck, len(checks))
	for idx := range checks {
		resolvedRef := checks[idx].ImageRef
		checksByResolvedRef[resolvedRef] = append(checksByResolvedRef[resolvedRef], checks[idx])
	}

	for row, nodes := range nodesByImage {
		img := getOrCreateAggregate(agg, row)
		img.Nodes = nodes
	}

	byRow := contributorsByRow(services, containers, checksByResolvedRef, releasesByRef, defaults)

	for row, contributors := range byRow {
		applyContributors(agg[row], contributors, defaults)
	}

	applyReleaseToAggregates(agg, byRow, releasesByRef, defaults)

	result := make([]ImageJSON, 0, len(agg))
	for _, img := range agg {
		result = append(result, *img)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ImageRef < result[j].ImageRef
	})

	return result
}

// contributor is one workload's claim on a row: what it runs, and the check and release rows the
// engine stored under the reference it resolved for that workload.
type contributor struct {
	target      checkmodel.CheckTarget
	resolvedRef string
	checks      []db.ImageCheck
	release     *db.ImageReleaseCheck
	// stateless is a container that runs the image without being a workload of its own: a Swarm
	// task's, or a `compose run` one-off. It has no state to fold, but its checks can still be the
	// row's when nothing else on the row has any.
	stateless bool
}

// contributorsByRow is everything that runs each row's image: the services, then the containers. A
// Swarm task's container is its service's instance, whose state the service already answers, and a
// `compose run` one-off is nobody's deployment; both count among the row's users, as stateless
// contributors with no state of their own to fold.
//
// Each contributor keeps its own reference: the row groups by base reference, while policy and
// registry resolution read what the workload declares.
func contributorsByRow(
	services []db.Service,
	containers []db.Container,
	checksByResolvedRef map[string][]db.ImageCheck,
	releasesByRef map[string]db.ImageReleaseCheck,
	defaults labels.Defaults,
) map[string][]contributor {
	byRow := make(map[string][]contributor)

	add := func(target checkmodel.CheckTarget, stateless bool) {
		resolved := imagestate.ResolvedRefForTarget(&target, defaults)
		entry := contributor{
			target:      target,
			resolvedRef: resolved,
			checks:      checksByResolvedRef[resolved],
			stateless:   stateless,
		}

		if stored, ok := releasesByRef[resolved]; ok {
			entry.release = &stored
		}

		row := image.BaseRefOf(target.ImageRef)
		byRow[row] = append(byRow[row], entry)
	}

	for idx := range services {
		add(checkmodel.TargetFromService(&services[idx]), false)
	}

	for idx := range containers {
		// Skipped as buildImageAggregates skips it: a contributor with no row to land on.
		if imagecheck.NamesNoRepository(&containers[idx]) {
			continue
		}

		add(
			checkmodel.TargetFromContainer(&containers[idx]),
			!composeplan.IsBacking(&containers[idx]),
		)
	}

	return byRow
}

// applyContributors folds a row's contributors into its state: each one's state is derived from its
// own running digest and the whole of its own check — both digests and the failure class — and the
// most actionable state wins, so one stale workload makes the row stale however many others are
// current. The winner's check data becomes the row's displayed digests, failure and timestamps;
// showing one workload's state beside another's registry answer would describe a check nobody ran.
//
// A row whose contributors produced no state still shows check data when one of them has any: an
// image can have rows from a past check while nothing that runs it has an answer yet.
func applyContributors(img *ImageJSON, contributors []contributor, defaults labels.Defaults) {
	var winner, fallback *contributor

	for idx := range contributors {
		entry := &contributors[idx]

		if fallback == nil && len(entry.checks) > 0 {
			fallback = entry
		}

		if entry.stateless {
			continue
		}

		state, src, rsn := imagestate.DeriveForTarget(
			&entry.target, imagestate.WorstCheck(entry.checks), entry.release, defaults)

		if state == "" ||
			imageStatePriority(state) <= imageStatePriority(ptrOrEmpty(img.UpdateState)) {
			continue
		}

		winner = entry

		stateCopy := state
		img.UpdateState = &stateCopy

		img.PolicySource = &src
		dec := string(checkmodel.DecisionForState(state, rsn))

		img.Decision = &dec

		img.Reason = nil
		if rsn != "" {
			img.Reason = &rsn
		}
	}

	if winner == nil {
		winner = fallback
	}

	if winner == nil {
		return
	}

	checkData := &ImageJSON{}
	applyCheckData(checkData, winner.checks)

	// Never nil: the schema says this is a list, and a row whose winner has no check rows yet has an
	// empty one rather than no answer at all.
	img.Platforms = orEmptyStrings(checkData.Platforms)
	img.RemoteDigest = checkData.RemoteDigest
	img.IndexDigest = checkData.IndexDigest
	img.Anonymous = checkData.Anonymous
	img.FailureClass = checkData.FailureClass
	img.FailureDetail = checkData.FailureDetail
	img.LastCheckAt = checkData.LastCheckAt
	img.LastSuccessAt = checkData.LastSuccessAt
	img.SizeBytes = checkData.SizeBytes
	setNodeSizes(img, winner.checks)

	// The running digest the row shows is the winner's, the one its state was derived from: the
	// first workload aggregated may run another digest, and "running x, remote y, current" read
	// beside each other would contradict the verdict.
	if running := image.DigestOf(winner.target.RunningDigest); running != "" {
		img.RunningDigest = &running
	}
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
	byRow map[string][]contributor,
	releasesByRef map[string]db.ImageReleaseCheck,
	defaults labels.Defaults,
) {
	for row, contributors := range byRow {
		img := agg[row]
		if img == nil {
			continue
		}

		policies := make([]labels.Policy, 0, len(contributors))
		resolved := map[string]string{}

		for idx := range contributors {
			entry := &contributors[idx]

			policies = append(policies,
				labels.Read(labels.DecodeJSON(entry.target.Labels), defaults))
			rememberResolved(resolved, row, entry.resolvedRef, releasesByRef)
		}

		releaseRow, ok := releasesByRef[resolved[row]]
		if !ok {
			continue
		}

		view := releaseview.Aggregate(&releaseRow, policies)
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

// addContainerRows adds each container to its image's row. listedServices holds the services each
// row already lists, so a Swarm task's container is not listed again beside its own service.
func addContainerRows(
	agg map[string]*ImageJSON,
	containers []db.Container,
	listedServices map[*ImageJSON]map[string]bool,
) {
	for idx := range containers {
		cnt := &containers[idx]
		// A container whose reference is its image ID names no image anyone could pull; as a row it
		// would read as docker.io/library/sha256. An agent that keeps the declared reference never
		// reports one; an older agent, or a container run from an ID, still can.
		if imagecheck.NamesNoRepository(cnt) {
			continue
		}

		img := getOrCreateAggregate(agg, cnt.ImageRef)

		// Bare, like a service's: the row keeps the repo digest the agent picked from RepoDigests.
		// Read before the consumer skip below: a task container still knows its digest when its
		// service's spec does not.
		if img.RunningDigest == nil && cnt.ImageDigest.Valid && cnt.ImageDigest.String != "" {
			digest := image.DigestOf(cnt.ImageDigest.String)
			img.RunningDigest = &digest
		}

		if cnt.SwarmServiceID.Valid && listedServices[img][cnt.SwarmServiceID.String] {
			continue
		}

		img.UsedByContainers = append(img.UsedByContainers, cnt.ContainerID)
		img.UsedBy = append(
			img.UsedBy,
			consumerview.Consumer{
				Type: string(consumers.ConsumerContainer),
				ID:   cnt.ContainerID,
				Name: cnt.Name,
			},
		)
	}
}

// getOrCreateAggregate is the row for a reference's base reference, so every spelling of one image
// lands on one row.
func getOrCreateAggregate(agg map[string]*ImageJSON, imageRef string) *ImageJSON {
	row := image.BaseRefOf(imageRef)

	img, ok := agg[row]
	if ok {
		return img
	}

	img = &ImageJSON{
		ImageRef:         row,
		Platforms:        []string{},
		Nodes:            []NodePlatformJSON{},
		UsedByServices:   []string{},
		UsedByContainers: []string{},
		UsedBy:           []consumerview.Consumer{},
	}

	parsed, parseErr := image.Parse(row)
	if parseErr == nil {
		img.Registry = parsed.Registry
		img.Repository = parsed.Repository

		if parsed.HasTag {
			tag := parsed.Tag
			img.Tag = &tag
		}
	}

	agg[row] = img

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
