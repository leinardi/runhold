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
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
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
func (cli *Client) ListContainers(ctx context.Context) ([]ContainerInfo, error) {
	containers, err := cli.docker.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("container list: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]ContainerInfo, 0, len(containers))

	for idx := range containers {
		result = append(result, containerInfoFromSummary(&containers[idx], now))
	}

	return result, nil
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
