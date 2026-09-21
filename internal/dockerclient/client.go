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

// Package dockerclient wraps the Docker SDK for use by the agent.
package dockerclient

import (
	"context"
	"fmt"

	"github.com/docker/docker/client"
)

// EngineInfo holds key facts about a Docker engine collected via docker info.
type EngineInfo struct {
	// EngineID is the daemon's own identity (docker info's ID). It survives a daemon restart and
	// changes with a different engine, which is what lets a figure measured on one engine be told
	// apart from another's.
	EngineID      string
	Hostname      string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
	SwarmNodeID   string // own Swarm node ID; empty on non-Swarm engines
	// DockerRootDir is the daemon's data root — where images, container layers, volumes and the
	// build cache live. It is the path a disk reading has to be taken at, and it is the daemon's
	// own answer rather than an assumption about /var/lib/docker, which a configured data-root
	// moves. It is a path on the *host*, so an agent in a container may well not be able to see it.
	DockerRootDir string
}

// Client wraps the Docker SDK client with a simpler interface.
type Client struct {
	docker *client.Client
}

// New creates a Client from environment variables (DOCKER_HOST, DOCKER_TLS_VERIFY, etc.).
func New() (*Client, error) {
	docker, err := client.NewClientWithOpts(
		client.FromEnv,
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}

	return &Client{docker: docker}, nil
}

// NewWithHost creates a Client that connects to the given Docker host address.
// Useful for tests that need to point at a specific node.
func NewWithHost(host string) (*Client, error) {
	docker, err := client.NewClientWithOpts(
		client.WithHost(host),
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create docker client for %s: %w", host, err)
	}

	return &Client{docker: docker}, nil
}

// DaemonHost is the endpoint this client actually resolved, in Docker's own URL form
// (unix:///var/run/docker.sock, tcp://…).
//
// It exists so a child process can be pointed at the *same* daemon rather than left to its own
// defaults. The SDK is built with client.FromEnv, so the agent may be talking to a non-default
// socket; a child that inherited nothing would fall back to the default one and mutate a different
// engine than the one Runhold inspected.
func (cli *Client) DaemonHost() string {
	return cli.docker.DaemonHost()
}

// Close releases the underlying connection.
func (cli *Client) Close() error {
	err := cli.docker.Close()
	if err != nil {
		return fmt.Errorf("close docker client: %w", err)
	}

	return nil
}

// Info returns key engine facts by calling docker info.
func (cli *Client) Info(ctx context.Context) (*EngineInfo, error) {
	info, err := cli.docker.Info(ctx)
	if err != nil {
		return nil, fmt.Errorf("docker info: %w", err)
	}

	return &EngineInfo{
		EngineID:      info.ID,
		Hostname:      info.Name,
		OS:            info.OperatingSystem,
		Arch:          info.Architecture,
		EngineVersion: info.ServerVersion,
		SwarmRole: resolveSwarmRole(
			string(info.Swarm.LocalNodeState),
			info.Swarm.ControlAvailable,
		),
		SwarmNodeID:   info.Swarm.NodeID,
		DockerRootDir: info.DockerRootDir,
	}, nil
}

func resolveSwarmRole(localNodeState string, controlAvailable bool) string {
	if localNodeState != "active" {
		return "none"
	}

	if controlAvailable {
		return "manager"
	}

	return "worker"
}
