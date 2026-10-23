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
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	labelSwarmTaskID    = "com.docker.swarm.task.id"
	labelSwarmServiceID = "com.docker.swarm.service.id"
)

// ContainerInfo holds per-container facts collected via docker container ls.
// ImageDigest and RepoDigests are populated via image inspect and may be empty from list-only paths.
type ContainerInfo struct {
	ContainerID string
	Name        string
	ImageRef    string
	ImageID     string
	ImageDigest string   // first repo digest matching ImageRef, e.g. nginx@sha256:...
	RepoDigests []string // all repo digests from image inspect
	Status      string
	// HealthStatus is Docker's own healthcheck verdict — starting, healthy, or unhealthy — and is
	// empty for a container that declares no healthcheck. Not carried by list responses, so it is
	// filled from a per-container inspect and stays empty when that inspect fails.
	HealthStatus string
	// RestartCount is the daemon's running total of restarts for this container. Like HealthStatus
	// it comes from the per-container inspect and stays zero when that inspect fails.
	RestartCount int64
	// StateKnown is whether that inspect answered. Both fields above have a zero value that is also
	// a real reading — no healthcheck configured, never restarted — so anything that persists them
	// has to be told which of the two it is holding.
	StateKnown     bool
	Ports          []string
	Labels         map[string]string
	NodeID         string // Swarm node ID; empty — populated by the collector from docker info
	ComposeProject string
	ComposeService string
	SwarmTaskID    string
	SwarmServiceID string
	CreatedAt      string // RFC 3339 UTC
	StartedAt      string // RFC 3339 UTC — empty from list; populated via inspect
	FinishedAt     string // RFC 3339 UTC — empty from list; populated via inspect
	CollectedAt    string // RFC 3339 UTC

	// ExitCode, OOMKilled and Error are the daemon's account of how the container last stopped, or
	// why it never started. Like the two times above they come from the per-container inspect, and
	// they stay nil when it fails: 0, false and "" are all real readings, and a nil is what keeps
	// "not read" from being stored as one of them.
	ExitCode  *int64
	OOMKilled *bool
	Error     *string

	// Networks and Mounts are the live-attachment evidence the v0.6 consumer projection needs
	// ("what is using this network / this volume"). Both come from the list response itself —
	// container.Summary already carries NetworkSettings.Networks and Mounts — so neither costs an
	// extra inspect call. See ObjectRef and MountRef for what is deliberately not carried.
	Networks []ObjectRef
	Mounts   []MountRef

	// PlatformOS and PlatformArch are this container's own platform, not its node's: a node can
	// run containers of another platform under emulation, and a Compose service's instances can
	// straddle nodes. Read from the list response's image manifest descriptor when the daemon
	// populates it, and otherwise from the inspect of the image this container runs — that inspect
	// already happens for RepoDigests, so the fallback costs nothing and is still the *image's* own
	// platform rather than the node's. Both stay empty when neither source answers, and empty means
	// unknown, which the refresh path treats as "cannot refresh", never as a default guess.
	PlatformOS   string
	PlatformArch string
}

// ListContainers returns all containers (running and stopped) on this engine.
// RepoDigests and ImageDigest are populated via a per-unique-image inspect call;
// if image inspect fails for any image ID those fields remain empty for affected containers.
// HealthStatus and RestartCount are populated via a per-container inspect call, with the same
// degradation: a container whose inspect fails is still reported, with those two fields at zero.
func (cli *Client) ListContainers(ctx context.Context) ([]ContainerInfo, error) {
	listed, err := cli.docker.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("container list: %w", err)
	}

	containers := listed.Items

	// Deduplicate image IDs for bulk inspect.
	imageIDs := make(map[string]struct{}, len(containers))
	for idx := range containers {
		if id := containers[idx].ImageID; id != "" {
			imageIDs[id] = struct{}{}
		}
	}

	// factsFor maps image ID → what one inspect of that image tells us: its repo digests, and the
	// platform it was built for.
	factsFor := make(map[string]imageFacts, len(imageIDs))
	for imageID := range imageIDs {
		insp, inspErr := cli.docker.ImageInspect(ctx, imageID)
		if inspErr != nil {
			logger.L().Warn("image inspect failed; digest and platform fields will be empty",
				slog.String("imageID", imageID),
				slog.String("err", inspErr.Error()))

			continue
		}

		factsFor[imageID] = imageFacts{
			repoDigests: insp.RepoDigests,
			os:          insp.Os,
			arch:        insp.Architecture,
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]ContainerInfo, 0, len(containers))

	for idx := range containers {
		info := containerInfoFromSummary(&containers[idx], now)
		// State first: the inspect may correct the reference, and the digest is picked by matching
		// the reference's repository.
		cli.applyContainerState(ctx, &info)
		applyImageFacts(&info, factsFor[containers[idx].ImageID])
		result = append(result, info)
	}

	return result, nil
}

// applyContainerState fills what the list response does not carry: the healthcheck verdict, the
// restart counter, and the run state's own record — when it started and stopped, how it exited, and
// the error that kept it from starting. All are per-container facts, so unlike the image inspect
// there is nothing to deduplicate — one container is one call.
//
// The cost buys the only source there is. Health is what tells the console a container is running
// but broken, and the restart counter is what separates a container that restarted once at boot
// from one that is crash-looping now; the exit code is what separates a container that finished its
// work from one that failed, OOMKilled says why, and the start error is the only explanation a
// container that never ran leaves behind. A list response reports none of them, so leaving them
// unfilled would make every one of those conditions invisible rather than cheap.
//
// A failed inspect leaves every one of these fields unset and StateKnown false, and the container is
// still reported: inventory that is missing one container's health is a smaller loss than inventory
// missing the container. StateKnown is what keeps that gap from being read as a measurement — zero
// restarts and no healthcheck are both legitimate readings, and a consumer told nothing would
// persist the silence as one. A container removed between the list and this call fails the same way,
// which is why this is a warning and not an error.
func (cli *Client) applyContainerState(ctx context.Context, info *ContainerInfo) {
	result, err := cli.docker.ContainerInspect(
		ctx,
		info.ContainerID,
		client.ContainerInspectOptions{},
	)
	if err != nil {
		logger.L().Warn("container inspect failed; its health, restarts and run state stay unknown",
			slog.String("containerID", info.ContainerID),
			slog.String("err", err.Error()))

		return
	}

	inspected := &result.Container

	// The summary reports the image ID in place of the reference once the tag the container was
	// created from points at another image — a re-pull or a rebuild moved it. The reference the
	// container was declared with is still in its config, and that is the one the inventory keeps:
	// the image ID names no repository, so it can be neither checked nor refreshed.
	if inspected.Config != nil && inspected.Config.Image != "" &&
		refIsImageID(info.ImageRef, info.ImageID) {
		info.ImageRef = inspected.Config.Image
	}

	// An inspect that answered without a state has not said anything about health or restarts.
	if inspected.State == nil {
		return
	}

	info.StateKnown = true
	info.RestartCount = int64(inspected.RestartCount)

	if inspected.State.Health != nil {
		info.HealthStatus = string(inspected.State.Health.Status)
	}

	info.StartedAt = inspectTime(inspected.State.StartedAt)
	info.FinishedAt = inspectTime(inspected.State.FinishedAt)
	info.ExitCode = new(int64(inspected.State.ExitCode))
	info.OOMKilled = new(inspected.State.OOMKilled)
	info.Error = new(inspected.State.Error)
}

// refIsImageID reports whether a summary's image reference is the image's ID rather than a name.
func refIsImageID(ref, imageID string) bool {
	return (imageID != "" && ref == imageID) || image.IsImageID(ref)
}

// inspectTime normalises one of the inspect's state timestamps to RFC 3339 UTC, or "" when there is
// none. The daemon reports a time that never happened as the zero time (0001-01-01T00:00:00Z) rather
// than leaving the field out: a container that never started, or has never stopped, says so that
// way, and storing it would show an uptime of two thousand years. An unparsable value is no reading
// either.
func inspectTime(raw string) string {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || parsed.IsZero() {
		return ""
	}

	return parsed.UTC().Format(time.RFC3339)
}

// imageFacts is what one image inspect answers about the image a container runs.
//
// Both answers come from the same call because both are about the same image and neither is worth a
// second round trip per unique image per collection cycle.
type imageFacts struct {
	repoDigests []string
	os          string
	arch        string
}

// applyImageFacts folds what the image inspect said into one container's record.
//
// The platform is a fallback, not an override: the list response's descriptor describes the
// manifest this container was created from, which is the more specific answer wherever a daemon
// reports one. A half-answer is discarded whole — an OS without an architecture names no platform,
// and pairing one source's OS with the other's architecture would invent a third answer.
func applyImageFacts(info *ContainerInfo, facts imageFacts) {
	if len(facts.repoDigests) > 0 {
		info.RepoDigests = facts.repoDigests
		info.ImageDigest = pickMatchingDigest(info.ImageRef, facts.repoDigests)
	}

	if info.PlatformOS != "" && info.PlatformArch != "" {
		return
	}

	if facts.os == "" || facts.arch == "" {
		info.PlatformOS, info.PlatformArch = "", ""

		return
	}

	info.PlatformOS, info.PlatformArch = facts.os, facts.arch
}

// pickMatchingDigest returns the first RepoDigest entry whose registry/repository
// matches the container's image ref, falling back to the first entry if none match.
func pickMatchingDigest(imageRef string, repoDigests []string) string {
	if len(repoDigests) == 0 {
		return ""
	}

	ref, parseErr := image.Parse(imageRef)
	if parseErr != nil {
		return repoDigests[0]
	}

	prefix := ref.Registry + "/" + ref.Repository + "@"

	for _, d := range repoDigests {
		if strings.HasPrefix(d, prefix) {
			return d
		}
	}

	return repoDigests[0]
}

func containerInfoFromSummary(summary *container.Summary, collectedAt string) ContainerInfo {
	name := ""
	if len(summary.Names) > 0 {
		name = strings.TrimPrefix(summary.Names[0], "/")
	}

	platformOS, platformArch := containerPlatform(summary)

	return ContainerInfo{
		ContainerID:    summary.ID,
		Name:           name,
		ImageRef:       summary.Image,
		ImageID:        summary.ImageID,
		Status:         string(summary.State),
		Ports:          formatContainerPorts(summary.Ports),
		Labels:         summary.Labels,
		ComposeProject: summary.Labels[composelabels.Project],
		ComposeService: summary.Labels[composelabels.Service],
		SwarmTaskID:    summary.Labels[labelSwarmTaskID],
		SwarmServiceID: summary.Labels[labelSwarmServiceID],
		CreatedAt:      time.Unix(summary.Created, 0).UTC().Format(time.RFC3339),
		CollectedAt:    collectedAt,
		Networks:       containerNetworkRefs(summary.NetworkSettings),
		Mounts:         containerMountRefs(summary.Mounts),
		PlatformOS:     platformOS,
		PlatformArch:   platformArch,
	}
}

// containerNetworkRefs maps the list response's network summary to identity-only refs. The map key
// is the network name and the value carries the resolved ID, so both halves are known here — no
// ambiguity of the kind ObjectRef documents for service network targets.
//
// Sorted by name so a snapshot's JSON is stable across collection cycles: Go map iteration order is
// randomized, and an unstable array would rewrite containers.networks_json on every single cycle
// for a container that has not changed at all.
//
// Never nil, including for a container attached to nothing. nil is reserved for "this agent does
// not report the field" and makes the receiver keep whatever was stored before, so returning it for
// a genuinely empty attachment set would leave a container's last detachment invisible forever —
// and the network it left looking permanently in use.
func containerNetworkRefs(settings *container.NetworkSettingsSummary) []ObjectRef {
	if settings == nil {
		return []ObjectRef{}
	}

	refs := make([]ObjectRef, 0, len(settings.Networks))

	for name, endpoint := range settings.Networks {
		ref := ObjectRef{Name: name}
		if endpoint != nil {
			ref.ID = endpoint.NetworkID
		}

		refs = append(refs, ref)
	}

	slices.SortFunc(refs, func(a, b ObjectRef) int {
		return strings.Compare(a.Name, b.Name)
	})

	return refs
}

// BindMount is one container mount with its host source, which MountRef deliberately omits.
//
// The source is what the Compose path-identity proof turns on: only a bind whose source and
// destination are the same path makes a path name one file to both the agent and the daemon. It is
// read for the agent's *own* container, never projected into inventory — a container's host paths
// are not something the console shows.
type BindMount struct {
	Type        string
	Source      string
	Destination string
}

// ContainerMounts returns one container's mounts, host source included.
func (cli *Client) ContainerMounts(ctx context.Context, containerID string) ([]BindMount, error) {
	result, err := cli.docker.ContainerInspect(ctx, containerID, client.ContainerInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect container %q: %w", containerID, err)
	}

	info := &result.Container

	mounts := make([]BindMount, 0, len(info.Mounts))

	for idx := range info.Mounts {
		mounts = append(mounts, BindMount{
			Type:        string(info.Mounts[idx].Type),
			Source:      info.Mounts[idx].Source,
			Destination: info.Mounts[idx].Destination,
		})
	}

	return mounts, nil
}

// containerMountRefs maps the list response's mount points to identity-only refs, dropping the
// host-side Source path — see MountRef. Order is Docker's own and already stable per container.
// Never nil, for the same reason as containerNetworkRefs.
func containerMountRefs(mounts []container.MountPoint) []MountRef {
	refs := make([]MountRef, 0, len(mounts))

	for idx := range mounts {
		refs = append(refs, MountRef{
			Type:        string(mounts[idx].Type),
			Name:        mounts[idx].Name,
			Destination: mounts[idx].Destination,
			Driver:      mounts[idx].Driver,
		})
	}

	return refs
}

// containerPlatform reads the container's own platform from the list response's image manifest
// descriptor.
//
// The descriptor is only populated by daemons using the containerd image store; a classic
// graphdriver daemon leaves it unset, which is the common case rather than an exotic one. Both
// values are empty there, and ListContainers falls back to the platform of the image itself — never
// to the node's, which is the answer this must not invent.
func containerPlatform(summary *container.Summary) (osName, arch string) {
	if summary.ImageManifestDescriptor == nil ||
		summary.ImageManifestDescriptor.Platform == nil {
		return "", ""
	}

	return summary.ImageManifestDescriptor.Platform.OS,
		summary.ImageManifestDescriptor.Platform.Architecture
}

func formatContainerPorts(ports []container.PortSummary) []string {
	if len(ports) == 0 {
		return nil
	}

	result := make([]string, 0, len(ports))

	for idx := range ports {
		port := &ports[idx]

		var portStr string

		// An unpublished port has no host address: the zero netip.Addr, whose String is
		// "invalid IP" rather than empty.
		if port.PublicPort != 0 && port.IP.IsValid() {
			portStr = fmt.Sprintf(
				"%s:%d->%d/%s",
				port.IP,
				port.PublicPort,
				port.PrivatePort,
				port.Type,
			)
		} else {
			portStr = fmt.Sprintf("%d/%s", port.PrivatePort, port.Type)
		}

		result = append(result, portStr)
	}

	return result
}
