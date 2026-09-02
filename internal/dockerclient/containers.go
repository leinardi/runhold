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

	"github.com/docker/docker/api/types/container"

	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	labelComposeProject = "com.docker.compose.project"
	labelComposeService = "com.docker.compose.service"
	labelSwarmTaskID    = "com.docker.swarm.task.id"
	labelSwarmServiceID = "com.docker.swarm.service.id"
)

// ContainerInfo holds per-container facts collected via docker container ls.
// RestartCount and HealthStatus are not available in list responses and default to zero/empty.
// Use a subsequent inspect call if those fields are required.
// ImageDigest and RepoDigests are populated via image inspect and may be empty from list-only paths.
type ContainerInfo struct {
	ContainerID    string
	Name           string
	ImageRef       string
	ImageID        string
	ImageDigest    string   // first repo digest matching ImageRef, e.g. nginx@sha256:...
	RepoDigests    []string // all repo digests from image inspect
	Status         string
	HealthStatus   string
	RestartCount   int64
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
func (cli *Client) ListContainers(ctx context.Context) ([]ContainerInfo, error) {
	containers, err := cli.docker.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("container list: %w", err)
	}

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
		applyImageFacts(&info, factsFor[containers[idx].ImageID])
		result = append(result, info)
	}

	return result, nil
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
		Status:         summary.State,
		HealthStatus:   "",
		RestartCount:   0,
		Ports:          formatContainerPorts(summary.Ports),
		Labels:         summary.Labels,
		ComposeProject: summary.Labels[labelComposeProject],
		ComposeService: summary.Labels[labelComposeService],
		SwarmTaskID:    summary.Labels[labelSwarmTaskID],
		SwarmServiceID: summary.Labels[labelSwarmServiceID],
		CreatedAt:      time.Unix(summary.Created, 0).UTC().Format(time.RFC3339),
		StartedAt:      "",
		FinishedAt:     "",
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
	info, err := cli.docker.ContainerInspect(ctx, containerID)
	if err != nil {
		return nil, fmt.Errorf("inspect container %q: %w", containerID, err)
	}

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

func formatContainerPorts(ports []container.Port) []string {
	if len(ports) == 0 {
		return nil
	}

	result := make([]string, 0, len(ports))

	for idx := range ports {
		port := &ports[idx]

		var portStr string

		if port.PublicPort != 0 && port.IP != "" {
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
