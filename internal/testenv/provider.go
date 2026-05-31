//go:build integration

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

// Package testenv provides integration test infrastructure for spinning up
// real multi-node Docker Swarm clusters. Two providers are available:
//
//   - dind (default): privileged Docker-in-Docker containers on the host daemon.
//     Fast, works on GitHub ubuntu-latest runners, no nested virtualisation.
//   - multipass: real Ubuntu VMs via the multipass CLI. High-fidelity, requires
//     Multipass to be installed on the host (macOS or Linux).
//
// Select the provider with DRIFTLOCK_TEST_PROVIDER. Cluster topology is
// controlled via DRIFTLOCK_TEST_MANAGERS and DRIFTLOCK_TEST_WORKERS.
package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
)

// NodeRole distinguishes manager and worker nodes in a Swarm cluster.
type NodeRole int

const (
	// RoleManager identifies a Swarm manager node.
	RoleManager NodeRole = iota
	// RoleWorker identifies a Swarm worker node.
	RoleWorker
)

const (
	defaultOverlayNetwork = "driftlock"
	defaultManagerCount   = 1
	defaultWorkerCount    = 2
	envProvider           = "DRIFTLOCK_TEST_PROVIDER"
	envManagers           = "DRIFTLOCK_TEST_MANAGERS"
	envWorkers            = "DRIFTLOCK_TEST_WORKERS"
	envKeepOnFailure      = "DRIFTLOCK_TEST_KEEP_ON_FAILURE"
	providerDinD          = "dind"
	providerMultipass     = "multipass"
)

// Spec defines the desired topology and runtime parameters for a test cluster.
type Spec struct {
	Managers        int
	Workers         int
	EnvID           string // auto-generated via GenerateEnvID if empty
	ControllerImage string
	AgentImage      string
	OverlayNetwork  string // defaults to defaultOverlayNetwork
	KeepOnFailure   bool
	Logger          *slog.Logger // defaults to NewLogger() if nil
}

// Node represents a single cluster member.
type Node struct {
	Name       string
	Role       NodeRole
	Addr       string // host-routable address for the harness (e.g. "127.0.0.1:port" or plain IP)
	DockerHost string // value suitable for the DOCKER_HOST environment variable
}

// JoinTokens holds the Swarm join tokens captured during bootstrap.
type JoinTokens struct {
	Manager string
	Worker  string
}

// Cluster is the live topology returned by Provider.Up.
// Callers must invoke Provider.Down when done (typically deferred in TestMain).
type Cluster struct {
	Spec               Spec
	Nodes              []Node
	Manager            Node
	JoinTokens         JoinTokens
	ControllerEndpoint string // host:port; empty until the test deploys a controller
}

// Provider is the extension point for different cluster back-ends.
//
// Error contract: if Up returns an error and KeepOnFailure is false,
// all partially allocated resources have already been cleaned up.
// Errors include the EnvID so leaked resources remain findable.
type Provider interface {
	Name() string
	Up(ctx context.Context, spec Spec) (*Cluster, error)
	Down(ctx context.Context, cluster *Cluster) error
}

// New returns the Provider selected by DRIFTLOCK_TEST_PROVIDER (default: dind).
func New() (Provider, error) {
	name := os.Getenv(envProvider)
	if name == "" {
		name = providerDinD
	}
	switch name {
	case providerDinD:
		return NewDinDProvider()
	case providerMultipass:
		return NewMultipassProvider()
	default:
		return nil, fmt.Errorf("unknown test provider %q; supported: dind, multipass", name)
	}
}

// SpecFromEnv returns a Spec populated from environment variables, with sane
// defaults. Callers may further override individual fields before passing to
// Provider.Up.
func SpecFromEnv() (Spec, error) {
	spec := Spec{
		Managers:       defaultManagerCount,
		Workers:        defaultWorkerCount,
		OverlayNetwork: defaultOverlayNetwork,
	}

	managers, err := envInt(envManagers, defaultManagerCount)
	if err != nil {
		return Spec{}, fmt.Errorf("parse %s: %w", envManagers, err)
	}
	spec.Managers = managers

	workers, err := envInt(envWorkers, defaultWorkerCount)
	if err != nil {
		return Spec{}, fmt.Errorf("parse %s: %w", envWorkers, err)
	}
	spec.Workers = workers

	spec.KeepOnFailure = os.Getenv(envKeepOnFailure) == "true"

	if spec.EnvID == "" {
		generated, genErr := GenerateEnvID()
		if genErr != nil {
			return Spec{}, genErr
		}
		spec.EnvID = generated
	}

	if spec.Logger == nil {
		spec.Logger = NewLogger()
	}

	return spec, nil
}

func envInt(key string, defaultVal int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return defaultVal, nil
	}
	val, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %q: %w", raw, err)
	}
	return val, nil
}
