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
	"encoding/json"
	"fmt"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"

	"github.com/leinardi/runhold/internal/image"
)

// RestartContainer restarts the given container.
func (cli *Client) RestartContainer(ctx context.Context, containerID string) error {
	err := cli.docker.ContainerRestart(ctx, containerID, container.StopOptions{})
	if err != nil {
		return fmt.Errorf("restart container %q: %w", containerID, err)
	}

	return nil
}

// StopContainer stops the given container gracefully.
func (cli *Client) StopContainer(ctx context.Context, containerID string) error {
	err := cli.docker.ContainerStop(ctx, containerID, container.StopOptions{})
	if err != nil {
		return fmt.Errorf("stop container %q: %w", containerID, err)
	}

	return nil
}

// RemoveContainer removes the given container, killing it first if running.
// The protect-label preflight and the UI's destructive-action confirm dialog
// gate intent; once those pass, the user expects removal to succeed regardless
// of running state. Volumes are never removed automatically.
func (cli *Client) RemoveContainer(ctx context.Context, containerID string) error {
	err := cli.docker.ContainerRemove(ctx, containerID, container.RemoveOptions{
		RemoveVolumes: false,
		Force:         true,
	})
	if err != nil {
		return fmt.Errorf("remove container %q: %w", containerID, err)
	}

	return nil
}

// InspectContainerJSON returns the raw JSON from docker container inspect.
func (cli *Client) InspectContainerJSON(
	ctx context.Context,
	containerID string,
) (json.RawMessage, error) {
	_, raw, err := cli.docker.ContainerInspectWithRaw(ctx, containerID, false)
	if err != nil {
		return nil, fmt.Errorf("inspect container %q: %w", containerID, err)
	}

	return json.RawMessage(raw), nil
}

// ContainerHealth is what the daemon reports about one container's healthcheck.
//
// Two fields rather than one string, because "no healthcheck" and "unhealthy" are opposite answers
// and a single empty-or-value string conflates them: a container with no healthcheck declared can
// never be unhealthy, and treating its silence as a failure would fail every image that does not
// ship one.
type ContainerHealth struct {
	// Configured is whether this container has a healthcheck at all.
	Configured bool
	// Status is Docker's own value — starting, healthy, or unhealthy — and is empty when none is
	// configured.
	Status string
	// Running is the container's own state, carried here so a caller waiting for an instance to
	// come back needs one call rather than a list plus an inspect.
	Running bool
}

// InspectContainerHealth reports one container's healthcheck state.
//
// It exists because list responses do not carry health: ContainerInfo.HealthStatus is empty by
// construction (see ListContainers), so anything that must know whether an instance actually came
// back has to inspect. The full inspect payload is deliberately not returned — a health verdict is
// three bounded values, and handing back the whole document would put a container's environment and
// command line on a path that only needs to know whether it is healthy.
func (cli *Client) InspectContainerHealth(
	ctx context.Context,
	containerID string,
) (ContainerHealth, error) {
	inspected, err := cli.docker.ContainerInspect(ctx, containerID)
	if err != nil {
		return ContainerHealth{}, fmt.Errorf("inspect container %q: %w", containerID, err)
	}

	health := ContainerHealth{}

	if inspected.State == nil {
		return health, nil
	}

	health.Running = inspected.State.Running

	if inspected.State.Health != nil {
		health.Configured = true
		health.Status = inspected.State.Health.Status
	}

	return health, nil
}

// RestartService restarts all tasks in the given Swarm service by incrementing
// ForceUpdate. This is the standard Docker mechanism for restarting a service
// without changing its declared spec (image, env, mounts, etc.).
func (cli *Client) RestartService(ctx context.Context, serviceID string) error {
	svc, _, err := cli.docker.ServiceInspectWithRaw(ctx, serviceID, swarm.ServiceInspectOptions{})
	if err != nil {
		return fmt.Errorf("inspect service %q: %w", serviceID, err)
	}

	svc.Spec.TaskTemplate.ForceUpdate++

	_, err = cli.docker.ServiceUpdate(
		ctx,
		serviceID,
		svc.Version,
		svc.Spec,
		swarm.ServiceUpdateOptions{},
	)
	if err != nil {
		return fmt.Errorf("update service %q: %w", serviceID, err)
	}

	return nil
}

// RefreshServiceImageDigest pins the service's image to newDigest while keeping the
// declared registry/repository/tag unchanged. This is the sole same-reference digest
// refresh operation; it is the only ServiceUpdate call permitted by the IaC invariant.
//
// Safety gates (third layer of three):
//   - If the spec image is already digest-pinned to a *different* digest, the call is
//     refused — the user expressed immutable intent via a pinned ref.
//   - Only the digest suffix of the image ref is changed; no other spec fields are touched.
func (cli *Client) RefreshServiceImageDigest(
	ctx context.Context,
	serviceID string,
	newDigest string,
) error {
	svc, _, err := cli.docker.ServiceInspectWithRaw(ctx, serviceID, swarm.ServiceInspectOptions{})
	if err != nil {
		return fmt.Errorf("inspect service %q: %w", serviceID, err)
	}

	currentImage := svc.Spec.TaskTemplate.ContainerSpec.Image

	ref, parseErr := image.Parse(currentImage)
	if parseErr != nil {
		return fmt.Errorf("parse spec image %q: %w", currentImage, parseErr)
	}

	// Refuse only for digest-only pins (no tag): the user expressed immutable intent
	// and there is no mutable tag to re-resolve. Swarm-resolved tag@sha256:old refs
	// (HasTag && HasDigest) are the normal update-available case and must be allowed
	// through; the engine and handler layers have already confirmed eligibility.
	if ref.HasDigest && !ref.HasTag {
		return fmt.Errorf( //nolint:err113 // dynamic digest values; not a sentinel
			"spec image is a digest-only pin %q; refusing same-reference digest refresh",
			ref.Digest,
		)
	}

	svc.Spec.TaskTemplate.ContainerSpec.Image = image.BaseRef(ref) + "@" + newDigest

	_, updateErr := cli.docker.ServiceUpdate(
		ctx,
		serviceID,
		svc.Version,
		svc.Spec,
		swarm.ServiceUpdateOptions{},
	)
	if updateErr != nil {
		return fmt.Errorf("update service %q: %w", serviceID, updateErr)
	}

	return nil
}

// RemoveService removes the given Swarm service.
func (cli *Client) RemoveService(ctx context.Context, serviceID string) error {
	err := cli.docker.ServiceRemove(ctx, serviceID)
	if err != nil {
		return fmt.Errorf("remove service %q: %w", serviceID, err)
	}

	return nil
}

// InspectServiceJSON returns the raw JSON from docker service inspect.
func (cli *Client) InspectServiceJSON(
	ctx context.Context,
	serviceID string,
) (json.RawMessage, error) {
	_, raw, err := cli.docker.ServiceInspectWithRaw(ctx, serviceID, swarm.ServiceInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect service %q: %w", serviceID, err)
	}

	return json.RawMessage(raw), nil
}

// InspectNodeJSON returns the raw JSON from docker node inspect.
func (cli *Client) InspectNodeJSON(ctx context.Context, nodeID string) (json.RawMessage, error) {
	_, raw, err := cli.docker.NodeInspectWithRaw(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("inspect node %q: %w", nodeID, err)
	}

	return json.RawMessage(raw), nil
}
