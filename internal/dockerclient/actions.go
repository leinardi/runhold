/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package dockerclient

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"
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
