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

	// repoDigestsFor maps image ID → RepoDigests from image inspect.
	repoDigestsFor := make(map[string][]string, len(imageIDs))
	for imageID := range imageIDs {
		insp, inspErr := cli.docker.ImageInspect(ctx, imageID)
		if inspErr != nil {
			logger.L().Warn("image inspect failed; digest fields will be empty",
				slog.String("imageID", imageID),
				slog.String("err", inspErr.Error()))

			continue
		}

		if len(insp.RepoDigests) > 0 {
			repoDigestsFor[imageID] = insp.RepoDigests
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]ContainerInfo, 0, len(containers))

	for idx := range containers {
		info := containerInfoFromSummary(&containers[idx], now)
		digests := repoDigestsFor[containers[idx].ImageID]
		info.RepoDigests = digests
		info.ImageDigest = pickMatchingDigest(info.ImageRef, digests)
		result = append(result, info)
	}

	return result, nil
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
	}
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
