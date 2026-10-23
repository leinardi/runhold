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
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"

	"github.com/leinardi/runhold/internal/platformname"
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

	// raw is the HTTP client for the one request this package sends itself (see rawServiceList),
	// built on the SDK client's own dialer.
	raw *http.Client

	// negotiateMu and negotiated latch the one API version negotiation rawServiceList needs: the
	// SDK negotiates lazily on its own first request, and a raw request that went first would
	// otherwise be sent at a version nobody agreed. The latch stays open after a failed ping, so the
	// next call tries again.
	negotiateMu sync.Mutex
	negotiated  bool
}

// errAPIVersionUnsupported is an API version outside the range the Docker SDK speaks.
var errAPIVersionUnsupported = errors.New("docker API version not supported")

// New creates a Client from environment variables (DOCKER_HOST, DOCKER_TLS_VERIFY, etc.).
//
// The SDK negotiates the API version with the daemon on its first request. DOCKER_API_VERSION
// fixes it instead, and the SDK accepts any value there without checking it is one it supports, so
// the range is checked here, before anything is sent: a version below client.MinAPIVersion would
// be spoken to a daemon the SDK no longer knows how to talk to, and one above client.MaxAPIVersion
// would ask for request and response shapes this SDK has never seen.
func New() (*Client, error) {
	docker, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}

	return newChecked(docker)
}

// NewWithHost creates a Client that connects to the given Docker host address.
// Useful for tests that need to point at a specific node.
func NewWithHost(host string) (*Client, error) {
	docker, err := client.New(client.WithHost(host))
	if err != nil {
		return nil, fmt.Errorf("create docker client for %s: %w", host, err)
	}

	return newChecked(docker)
}

// newChecked refuses an SDK client whose API version is outside the supported range. Before any
// request, ClientVersion is either a version fixed by DOCKER_API_VERSION or client.MaxAPIVersion,
// the starting point negotiation lowers from.
func newChecked(docker *client.Client) (*Client, error) {
	version := docker.ClientVersion()

	if versions.LessThan(version, client.MinAPIVersion) ||
		versions.GreaterThan(version, client.MaxAPIVersion) {
		_ = docker.Close()

		return nil, fmt.Errorf(
			"%w: API version %s is outside %s to %s (Docker Engine 19.03 or newer); "+
				"unset DOCKER_API_VERSION to negotiate one with the daemon",
			errAPIVersionUnsupported, version, client.MinAPIVersion, client.MaxAPIVersion,
		)
	}

	return &Client{docker: docker, raw: newRawHTTPClient(docker)}, nil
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
	cli.raw.CloseIdleConnections()

	err := cli.docker.Close()
	if err != nil {
		return fmt.Errorf("close docker client: %w", err)
	}

	return nil
}

// Info returns key engine facts by calling docker info.
func (cli *Client) Info(ctx context.Context) (*EngineInfo, error) {
	result, err := cli.docker.Info(ctx, client.InfoOptions{})
	if err != nil {
		return nil, fmt.Errorf("docker info: %w", err)
	}

	info := &result.Info

	return &EngineInfo{
		EngineID:      info.ID,
		Hostname:      info.Name,
		OS:            info.OperatingSystem,
		Arch:          platformname.Arch(info.OSType, info.Architecture),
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
