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

package dockerclient

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/leinardi/runhold/internal/labels"
)

// networkNameNone is the daemon's built-in "none" network, unrelated to the
// "none" swarm-role string used elsewhere in this package (client.go).
const networkNameNone = "none"

// builtinNetworkNames are the daemon-created networks that are never prune candidates.
var builtinNetworkNames = map[string]bool{
	"bridge":        true,
	"host":          true,
	networkNameNone: true,
}

// PrunePolicy configures a single node-local Docker prune run (real or dry-run).
// It is the decoded form of the node.prune wire action's Params.
type PrunePolicy struct {
	// Until excludes resources newer than this age from pruning. Zero means no age filter.
	Until time.Duration
	// Containers enables stopped-container pruning.
	Containers bool
	// Networks enables unused-network pruning.
	Networks bool
	// Images enables unused-image pruning.
	Images bool
	// BuildCache enables build-cache pruning.
	BuildCache bool
	// AllImages prunes all unused images, not just dangling (untagged) ones.
	AllImages bool
	// Volumes opt-in prunes unused volumes, named or anonymous. Never implied by
	// other categories; see docs/features/maintenance.md §10.10.
	Volumes bool
	// DryRun computes counts/space estimates without deleting anything.
	DryRun bool
	// ProtectOverride drops the runhold.prune.protect enforcement for this run. Only a manual
	// trigger may set this (labels.md: "Scheduled prune ... never override[s]
	// runhold.prune.protect=true"); callers gate that above this layer.
	ProtectOverride bool
}

// PruneCategoryResult reports one prune category's outcome (real run) or estimate (dry run).
type PruneCategoryResult struct {
	Count          int    `json:"count"`
	SpaceReclaimed uint64 `json:"spaceReclaimed"`
	// ProtectedSkipped counts candidates excluded solely by runhold.prune.protect=true (0 when
	// ProtectOverride is set). Only computed for containers and images — the two categories whose
	// real-run path does not already list every candidate (see pruneContainers/pruneImages).
	ProtectedSkipped int `json:"protectedSkipped,omitempty"`
}

// PruneResult reports per-category outcomes for a node prune run. A nil field
// means the category was disabled by policy.
type PruneResult struct {
	Containers *PruneCategoryResult `json:"containers,omitempty"`
	Networks   *PruneCategoryResult `json:"networks,omitempty"`
	Images     *PruneCategoryResult `json:"images,omitempty"`
	BuildCache *PruneCategoryResult `json:"buildCache,omitempty"`
	Volumes    *PruneCategoryResult `json:"volumes,omitempty"`
}

// PruneNode runs (or, in policy.DryRun mode, previews) a Docker prune across the
// categories enabled in policy. Every category excludes resources labeled
// runhold.prune.protect=true (docs/features/labels.md). Volume pruning is
// opt-in per policy.Volumes and is never triggered by any other category.
func (cli *Client) PruneNode(ctx context.Context, policy PrunePolicy) (*PruneResult, error) {
	result := &PruneResult{}

	var err error

	if policy.Containers {
		result.Containers, err = cli.pruneContainers(ctx, policy)
		if err != nil {
			return nil, fmt.Errorf("prune containers: %w", err)
		}
	}

	if policy.Networks {
		result.Networks, err = cli.pruneNetworks(ctx, policy)
		if err != nil {
			return nil, fmt.Errorf("prune networks: %w", err)
		}
	}

	if policy.Images {
		result.Images, err = cli.pruneImages(ctx, policy)
		if err != nil {
			return nil, fmt.Errorf("prune images: %w", err)
		}
	}

	if policy.BuildCache {
		result.BuildCache, err = cli.pruneBuildCache(ctx, policy)
		if err != nil {
			return nil, fmt.Errorf("prune build cache: %w", err)
		}
	}

	if policy.Volumes {
		result.Volumes, err = cli.pruneVolumes(ctx, policy)
		if err != nil {
			return nil, fmt.Errorf("prune volumes: %w", err)
		}
	}

	return result, nil
}

// pruneCutoff returns the time before which a resource must have been created
// to be prune-eligible, mirroring the Docker daemon's own "until" semantics
// (docker/docker daemon/prune.go). The zero Time means no age filter.
func pruneCutoff(until time.Duration) time.Time {
	if until <= 0 {
		return time.Time{}
	}

	return time.Now().Add(-until)
}

// tooRecent reports whether created is newer than cutoff (i.e. must be kept).
func tooRecent(created, cutoff time.Time) bool {
	return !cutoff.IsZero() && created.After(cutoff)
}

// pruneRealFilters builds the label!/until filter set accepted by the
// containers/networks/images/volumes prune endpoints (docker/docker
// daemon/prune.go, volume/service/service.go accepted-filter maps).
func pruneRealFilters(policy PrunePolicy, includeUntil bool) client.Filters {
	// client.Filters is a map: its nil zero value panics on Add.
	args := make(client.Filters)

	if !policy.ProtectOverride {
		args.Add("label!", labels.KeyPruneProtect+"=true")
	}

	if includeUntil && policy.Until > 0 {
		args.Add("until", policy.Until.String())
	}

	return args
}

func (cli *Client) pruneContainers(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	if policy.DryRun {
		return cli.planContainerPrune(ctx, policy)
	}

	pruned, err := cli.docker.ContainerPrune(
		ctx,
		client.ContainerPruneOptions{Filters: pruneRealFilters(policy, true)},
	)
	if err != nil {
		return nil, fmt.Errorf("containers prune: %w", err)
	}

	result := &PruneCategoryResult{
		Count:          len(pruned.Report.ContainersDeleted),
		SpaceReclaimed: pruned.Report.SpaceReclaimed,
	}

	if !policy.ProtectOverride {
		skipped, countErr := cli.countProtectedContainers(ctx, policy)
		if countErr != nil {
			return nil, fmt.Errorf("count protected containers: %w", countErr)
		}

		result.ProtectedSkipped = skipped
	}

	return result, nil
}

// countProtectedContainers is the real-run counterpart of planContainerPrune's inline count: the
// real path prunes via a single ContainersPrune API call (no candidate listing), so reporting how
// many otherwise-eligible containers were skipped for protection requires this extra listing pass.
func (cli *Client) countProtectedContainers(ctx context.Context, policy PrunePolicy) (int, error) {
	listed, err := cli.docker.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return 0, fmt.Errorf("list containers: %w", err)
	}

	containers := listed.Items
	cutoff := pruneCutoff(policy.Until)

	count := 0

	for i := range containers {
		cont := &containers[i]

		if cont.State == "running" {
			continue
		}

		if !labels.IsProtected(cont.Labels) {
			continue
		}

		if tooRecent(time.Unix(cont.Created, 0), cutoff) {
			continue
		}

		count++
	}

	return count, nil
}

func (cli *Client) planContainerPrune(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	listed, err := cli.docker.ContainerList(
		ctx,
		client.ContainerListOptions{All: true, Size: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	containers := listed.Items
	cutoff := pruneCutoff(policy.Until)

	result := &PruneCategoryResult{}

	for i := range containers {
		cont := &containers[i]

		if cont.State == "running" {
			continue
		}

		if tooRecent(time.Unix(cont.Created, 0), cutoff) {
			continue
		}

		if labels.IsProtected(cont.Labels) {
			if !policy.ProtectOverride {
				result.ProtectedSkipped++

				continue
			}
		}

		result.Count++

		if cont.SizeRw > 0 {
			result.SpaceReclaimed += uint64(
				cont.SizeRw,
			)
		}
	}

	return result, nil
}

// pruneNetworks lists networks, narrows to prune-eligible candidates via cheap
// list-derived fields, then confirms each candidate is actually unattached
// before removing (or, in dry-run, counting) it.
//
// Runhold deliberately does not call the raw NetworksPrune Docker API here: on
// a swarm manager node that endpoint also prunes unused *cluster*-scope overlay
// networks (docker/docker daemon/prune.go clusterNetworksPrune), which would
// silently exceed the node-local prune contract this feature promises
// (docs/features/maintenance.md §10.5) and could remove overlay networks still
// needed by a currently-scaled-to-zero stack.
//
// The attachment confirmation step is a separate NetworkInspect call because
// NetworkList's Containers field is only populated by the daemon for pre-1.28
// API requests (daemon/network.go GetNetworks: Detailed is version-gated); on
// any modern negotiated API connection it is always empty, so relying on it
// here would make dry-run overcount and the real run attempt (and fail on)
// attached networks. NetworkInspect always populates Containers regardless of
// API version (same file: getNetwork's findUniqueNetwork calls GetNetworks
// with Detailed: true unconditionally), so it is the reliable source.
func (cli *Client) pruneNetworks(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	listed, err := cli.docker.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}

	nets := listed.Items

	cutoff := pruneCutoff(policy.Until)

	result := &PruneCategoryResult{}

	for i := range nets {
		net := &nets[i]

		if !networkPassesStaticFilters(net, cutoff, policy.ProtectOverride) {
			continue
		}

		attached, err := cli.networkIsAttached(ctx, net.ID)
		if err != nil {
			return nil, fmt.Errorf("inspect network %q: %w", net.Name, err)
		}

		if attached {
			continue
		}

		if !policy.DryRun {
			_, removeErr := cli.docker.NetworkRemove(ctx, net.ID, client.NetworkRemoveOptions{})
			if removeErr != nil {
				return nil, fmt.Errorf("remove network %q: %w", net.Name, removeErr)
			}
		}

		result.Count++
	}

	return result, nil
}

// networkPassesStaticFilters reports whether net passes every prune-candidate
// check derivable from a NetworkList entry alone: not a built-in/config-only
// network, local scope only (see pruneNetworks' doc comment on why swarm-scope
// networks are excluded), not protect-labeled, and not too recently created.
// Attachment (the remaining candidacy check) requires a NetworkInspect call
// and is checked separately by networkIsAttached.
func networkPassesStaticFilters(net *network.Summary, cutoff time.Time, protectOverride bool) bool {
	if net.ConfigOnly || builtinNetworkNames[net.Name] {
		return false
	}

	if net.Scope != dockerLocalScope {
		return false
	}

	if !protectOverride && labels.IsProtected(net.Labels) {
		return false
	}

	return !tooRecent(net.Created, cutoff)
}

// networkIsAttached reports whether any container is attached to networkID,
// using NetworkInspect since NetworkList does not reliably populate this on
// modern API versions (see pruneNetworks' doc comment).
func (cli *Client) networkIsAttached(ctx context.Context, networkID string) (bool, error) {
	detail, err := cli.docker.NetworkInspect(ctx, networkID, client.NetworkInspectOptions{})
	if err != nil {
		return false, fmt.Errorf("network inspect: %w", err)
	}

	return len(detail.Network.Containers) > 0, nil
}

func (cli *Client) pruneImages(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	if policy.DryRun {
		return cli.planImagePrune(ctx, policy)
	}

	args := pruneRealFilters(policy, true)
	args.Add("dangling", strconv.FormatBool(!policy.AllImages))

	pruned, err := cli.docker.ImagePrune(ctx, client.ImagePruneOptions{Filters: args})
	if err != nil {
		return nil, fmt.Errorf("images prune: %w", err)
	}

	result := &PruneCategoryResult{
		Count:          len(pruned.Report.ImagesDeleted),
		SpaceReclaimed: pruned.Report.SpaceReclaimed,
	}

	if !policy.ProtectOverride {
		skipped, countErr := cli.countProtectedImages(ctx, policy)
		if countErr != nil {
			return nil, fmt.Errorf("count protected images: %w", countErr)
		}

		result.ProtectedSkipped = skipped
	}

	return result, nil
}

// countProtectedImages is the real-run counterpart of planImagePrune's inline count: the real path
// prunes via a single ImagesPrune API call (no candidate listing), so reporting how many
// otherwise-eligible images were skipped for protection requires this extra listing pass.
func (cli *Client) countProtectedImages(ctx context.Context, policy PrunePolicy) (int, error) {
	inUse, imgs, err := cli.imagePruneInputs(ctx)
	if err != nil {
		return 0, err
	}

	cutoff := pruneCutoff(policy.Until)

	count := 0

	for i := range imgs {
		img := &imgs[i]

		if !labels.IsProtected(img.Labels) {
			continue
		}

		dangling := len(img.RepoTags) == 0 && len(img.RepoDigests) == 0
		if !policy.AllImages && !dangling {
			continue
		}

		if inUse[img.ID] {
			continue
		}

		if tooRecent(time.Unix(img.Created, 0), cutoff) {
			continue
		}

		count++
	}

	return count, nil
}

// imagePruneInputs is what both image passes read: the IDs of images some container, running or
// not, still uses, and the image list itself.
func (cli *Client) imagePruneInputs(ctx context.Context) (map[string]bool, []image.Summary, error) {
	listed, err := cli.docker.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, nil, fmt.Errorf("list containers: %w", err)
	}

	inUse := make(map[string]bool, len(listed.Items))
	for i := range listed.Items {
		inUse[listed.Items[i].ImageID] = true
	}

	imgs, err := cli.docker.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list images: %w", err)
	}

	return inUse, imgs.Items, nil
}

func (cli *Client) planImagePrune(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	inUse, imgs, err := cli.imagePruneInputs(ctx)
	if err != nil {
		return nil, err
	}

	cutoff := pruneCutoff(policy.Until)

	result := &PruneCategoryResult{}

	for i := range imgs {
		img := &imgs[i]

		dangling := len(img.RepoTags) == 0 && len(img.RepoDigests) == 0
		if !policy.AllImages && !dangling {
			continue
		}

		if inUse[img.ID] {
			continue
		}

		if tooRecent(time.Unix(img.Created, 0), cutoff) {
			continue
		}

		if labels.IsProtected(img.Labels) {
			if !policy.ProtectOverride {
				result.ProtectedSkipped++

				continue
			}
		}

		result.Count++

		if img.Size > 0 {
			result.SpaceReclaimed += uint64(
				img.Size,
			)
		}
	}

	return result, nil
}

// buildCacheFilters builds the until filter accepted by build/prune. "label"/"label!"
// are accepted by the endpoint too but are a documented no-op in the vendored
// buildkit version (builder/builder-next/builder.go: "TODO(tiborvass): handle
// label"), so protect-label enforcement is intentionally skipped here — build
// cache records are anonymous layers, not user-labeled resources.
func buildCacheFilters(policy PrunePolicy) client.Filters {
	args := make(client.Filters)

	if policy.Until > 0 {
		args.Add("until", policy.Until.String())
	}

	return args
}

func (cli *Client) pruneBuildCache(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	if policy.DryRun {
		return cli.planBuildCachePrune(ctx, policy)
	}

	opts := client.BuildCachePruneOptions{Filters: buildCacheFilters(policy)}

	pruned, err := cli.docker.BuildCachePrune(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("build cache prune: %w", err)
	}

	return &PruneCategoryResult{
		Count:          len(pruned.Report.CachesDeleted),
		SpaceReclaimed: pruned.Report.SpaceReclaimed,
	}, nil
}

func (cli *Client) planBuildCachePrune(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	// Verbose lists the records themselves on an API 1.52+ daemon, which otherwise sends only its
	// totals.
	usage, err := cli.docker.DiskUsage(ctx, client.DiskUsageOptions{
		BuildCache: true,
		Verbose:    true,
	})
	if err != nil {
		return nil, fmt.Errorf("disk usage: %w", err)
	}

	cutoff := pruneCutoff(policy.Until)

	result := &PruneCategoryResult{}

	for idx := range usage.BuildCache.Items {
		record := &usage.BuildCache.Items[idx]

		// Shared records are counted here and skipped by reclaimableBuildCacheBytes, on purpose.
		// A prune does evict them and the daemon puts their size in SpaceReclaimed, so a dry run
		// that dropped them would disagree with the run it is predicting. The summary answers the
		// other question — how much disk comes back — and there the bytes belong to the image
		// layers that still hold them.
		if record.InUse {
			continue
		}

		// "until" keeps entries used/created more recently than the cutoff,
		// matching buildkit's KeepDuration semantics (compared against last use
		// when available, falling back to creation time otherwise).
		lastUsed := record.CreatedAt
		if record.LastUsedAt != nil {
			lastUsed = *record.LastUsedAt
		}

		if tooRecent(lastUsed, cutoff) {
			continue
		}

		result.Count++

		if record.Size > 0 {
			result.SpaceReclaimed += uint64(
				record.Size,
			)
		}
	}

	return result, nil
}

// pruneVolumes prunes all unused volumes, named or anonymous, once the operator
// has opted in (policy.Volumes gated behind an explicit acknowledgement string
// at the config layer — see docs/features/maintenance.md §10.10). The "all"
// filter widens the daemon's default (anonymous-only) scope to match that intent.
func (cli *Client) pruneVolumes(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	if policy.DryRun {
		return cli.planVolumePrune(ctx, policy)
	}

	// The "all" filter is set here rather than through VolumePruneOptions.All: the client refuses
	// the two together, and the filter is what reaches the daemon either way.
	args := pruneRealFilters(policy, false)
	args.Add("all", "true")

	pruned, err := cli.docker.VolumePrune(ctx, client.VolumePruneOptions{Filters: args})
	if err != nil {
		return nil, fmt.Errorf("volumes prune: %w", err)
	}

	return &PruneCategoryResult{
		Count:          len(pruned.Report.VolumesDeleted),
		SpaceReclaimed: pruned.Report.SpaceReclaimed,
	}, nil
}

// dockerLocalScope is Docker's "not a plugin, not cluster-wide" value: it is both
// the default (and only daemon-prune-eligible) volume driver name
// (volume/service/service.go Prune: ByDriver(volume.DefaultDriverName)) and the
// network Scope value for engine-local networks, as opposed to "swarm"/"global".
const dockerLocalScope = "local"

// planVolumePrune estimates the real prune's candidate set via the system disk
// usage endpoint, which is the only call that reports per-volume reclaimable
// size (volume.Volume.UsageData is populated only by GET /system/df). Candidate
// rules mirror the daemon's volume Prune query exactly: local driver only, no
// driver options set (mount-backed volumes reclaim no space and are skipped —
// see the "intentionally skips volumes with mount options" comment in
// volume/service/service.go), and unreferenced (RefCount == 0).
func (cli *Client) planVolumePrune(
	ctx context.Context,
	policy PrunePolicy,
) (*PruneCategoryResult, error) {
	usage, err := cli.docker.DiskUsage(ctx, client.DiskUsageOptions{
		Volumes: true,
		Verbose: true,
	})
	if err != nil {
		return nil, fmt.Errorf("disk usage: %w", err)
	}

	result := &PruneCategoryResult{}

	for _, vol := range usage.Volumes.Items {
		if vol.Driver != dockerLocalScope {
			continue
		}

		if len(vol.Options) > 0 {
			continue
		}

		if vol.UsageData == nil || vol.UsageData.RefCount != 0 {
			continue
		}

		if !policy.ProtectOverride && labels.IsProtected(vol.Labels) {
			continue
		}

		result.Count++

		if vol.UsageData.Size > 0 {
			result.SpaceReclaimed += uint64(
				vol.UsageData.Size,
			)
		}
	}

	return result, nil
}
