//go:build integration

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

package integration_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/composerefresh"
	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	agentTransport "github.com/leinardi/runhold/internal/transport/agent"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// launchAgent runs an agent goroutine against the given controller URL and Docker host.
// The agent runs until t.Cleanup cancels its context.
// launchAgent starts an in-process agent against dockerHost and returns a stop function.
//
// The returned func is what lets a test observe what happens when an agent goes away — the v0.6
// coverage model turns on exactly that transition. Cleanup still cancels, so a test that ignores
// the return value behaves as before, and calling it twice is harmless.
func launchAgent(
	t *testing.T,
	controllerURL, agentID, rawToken, dockerHost string,
) context.CancelFunc {
	t.Helper()

	// Protocol version 0 on purpose: this fixture publishes no Compose declarations, and
	// wire.ProtocolVersion (>= ProtocolVersionComposeDeclarations) is a promise that it does — one
	// the consumers coverage algorithm reads as a broken promise rather than as an old agent,
	// turning every network and volume verdict on this agent into "unknown". A fixture advertises
	// only what it backs; see launchAgentAtProtocol for the tests that need a higher version.
	return launchAgentAtProtocol(t, controllerURL, agentID, rawToken, dockerHost, 0)
}

// launchAgentAtProtocol is launchAgent with an explicit advertised protocol version, for the tests
// whose subject is a version-gated behavior.
func launchAgentAtProtocol(
	t *testing.T,
	controllerURL, agentID, rawToken, dockerHost string,
	protocolVersion int,
) context.CancelFunc {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	dockerCli, err := dockerclient.NewWithHost(dockerHost)
	require.NoError(t, err, "agent docker client")
	t.Cleanup(func() { _ = dockerCli.Close() })

	info, err := dockerCli.Info(ctx)
	require.NoError(t, err, "agent docker info")

	hello := &wire.HelloPayload{
		Hostname:        info.Hostname,
		OS:              info.OS,
		Arch:            info.Arch,
		EngineVersion:   info.EngineVersion,
		SwarmRole:       info.SwarmRole,
		DockerAvailable: true,
		ProtocolVersion: protocolVersion,
	}

	probe := dockerhealth.New(dockerCli)
	go probe.Run(ctx)

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh)
	logMgr := logstream.New(dockerCli)
	termMgr := termsession.New(dockerCli)

	agentClient := agentTransport.New(
		controllerURL,
		agentID,
		rawToken,
		hello,
		probe,
		coll,
		exec,
		logMgr,
		termMgr,
		nil,
	)
	go agentClient.Run(ctx)

	return cancel
}

// launchAgentPerNode enrolls and launches one agent for every node of the shared cluster, then
// waits until the controller reports every node bound to an agent.
//
// A test needs this when it acts on nodes rather than on one Docker host: nodes.agent_id is derived
// from the agent_node_bindings mapping, where an agent claims only the Swarm node it is itself
// running on (hub.upsertNode, node_binding.go). A single manager agent therefore leaves the worker
// nodes it reports with no agent at all, and any node-scoped dispatch to them fails.
func launchAgentPerNode(t *testing.T, fix *ctrlFixture) {
	t.Helper()

	for _, node := range cluster.Nodes {
		agentID, rawToken := fix.enroll(t, node.Name)
		launchAgent(t, fix.baseURL, agentID, rawToken, node.DockerHost)
	}

	bound := poll(t, inventoryWait, func() bool {
		var result []struct {
			AgentID *string `json:"agentId"`
		}

		fix.get(t, "/api/nodes", &result)

		if len(result) < len(cluster.Nodes) {
			return false
		}

		for idx := range result {
			if result[idx].AgentID == nil {
				return false
			}
		}

		return true
	})
	require.True(
		t,
		bound,
		"every one of the %d cluster nodes must be bound to an agent within %s",
		len(cluster.Nodes),
		inventoryWait,
	)
}

// launchComposeAgent runs an agent wired exactly as cmd/agent wires one, including the Compose
// capability reporter and the dispatched-refresh handler.
//
// Duplicating that wiring is the point: the other integration cases run a deliberately reduced
// agent, and one without a Compose reporter would advertise nothing and refuse every refresh — a
// green test about a feature that was never reachable.
func launchComposeAgent(
	t *testing.T,
	controllerURL, agentID, rawToken, dockerHost string,
	projects map[string]config.ComposeProjectConfig,
	dockerConfigDir string,
) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	dockerCli, err := dockerclient.NewWithHost(dockerHost)
	require.NoError(t, err, "agent docker client")
	t.Cleanup(func() { _ = dockerCli.Close() })

	info, err := dockerCli.Info(ctx)
	require.NoError(t, err, "agent docker info")

	hello := &wire.HelloPayload{
		Hostname:        info.Hostname,
		OS:              info.OS,
		Arch:            info.Arch,
		EngineVersion:   info.EngineVersion,
		SwarmRole:       info.SwarmRole,
		DockerAvailable: true,
		// What this agent build says it speaks. Without it the controller reads the default 0 as a
		// pre-v0.6 agent and refuses every Compose refresh with "upgrade the agent" — which is the
		// correct answer to a claim this agent never made, and the wrong one about this build.
		ProtocolVersion: wire.ProtocolVersion,
	}

	probe := dockerhealth.New(dockerCli)
	go probe.Run(ctx)

	// The agent runs natively here, so it has no container to inspect and passes no mount lookup —
	// which is what DetectEnvironment expects of a native agent, and what makes path identity
	// trivially true rather than unproven.
	reporter := composereport.New(&composereport.Options{
		Projects:        projects,
		Run:             composeprobe.ExecRunner,
		Root:            "/",
		DockerConfigDir: dockerConfigDir,
		DockerHost:      dockerCli.DaemonHost(),
	})

	refresher := composerefresh.New(&composerefresh.Options{
		Projects:        projects,
		Run:             composeprobe.ExecRunner,
		Root:            "/",
		DockerConfigDir: dockerConfigDir,
		DockerHost:      dockerCli.DaemonHost(),
		Node: &composecli.Node{
			Observe: func(observeCtx context.Context) (*composecli.Facts, error) {
				return observeNode(observeCtx, dockerCli)
			},
			Health: func(healthCtx context.Context, containerID string) (composecli.Health, error) {
				health, healthErr := dockerCli.InspectContainerHealth(healthCtx, containerID)
				if healthErr != nil {
					return composecli.Health{}, fmt.Errorf(
						"inspect container health: %w",
						healthErr,
					)
				}

				return composecli.Health{
					Configured: health.Configured,
					Status:     health.Status,
					Running:    health.Running,
				}, nil
			},
		},
	})

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh).WithComposeRefresh(refresher.Handle)

	client := agentTransport.New(
		controllerURL,
		agentID,
		rawToken,
		hello,
		probe,
		coll,
		exec,
		logstream.New(dockerCli),
		termsession.New(dockerCli),
		nil,
	).WithComposeCapability(reporter.Build).
		WithComposeDeclarations(reporter.Declarations)

	go client.Run(ctx)
}

// observeNode is one look at the node, read the way cmd/agent reads it.
func observeNode(
	ctx context.Context,
	dockerCli *dockerclient.Client,
) (*composecli.Facts, error) {
	containers, err := dockerCli.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	networks, err := dockerCli.ListNetworks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}

	volumes, err := dockerCli.ListVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}

	return &composecli.Facts{Containers: containers, Networks: networks, Volumes: volumes}, nil
}

// --- Daemon socket proxy -----------------------------------------------------------------------

// unixProxy serves a Unix socket that forwards to the node's TCP daemon endpoint, and returns its
// path.
//
// The DinD provider publishes each node's daemon over TCP, and a Compose refresh refuses any
// endpoint it cannot pin a child process to. The socket is a genuine `unix://` endpoint in front of
// the same daemon — the agent resolves it, the child inherits it, and both reach the node the
// controller inspected.
func unixProxy(t *testing.T, dockerHost string) string {
	t.Helper()

	upstream := strings.TrimPrefix(dockerHost, "tcp://")
	require.NotEqual(
		t,
		dockerHost,
		upstream,
		"the cluster's daemon endpoint is not TCP: %s",
		dockerHost,
	)

	// Not t.TempDir(): a Unix socket path is capped near 108 bytes on Linux, and a temp directory
	// named after a long test path can exceed it.
	//
	//nolint:usetesting // t.TempDir() is unusable here for the socket-path reason stated above.
	dir, err := os.MkdirTemp("", "runhold-sock")
	require.NoError(t, err, "create the socket directory")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	path := filepath.Join(dir, "docker.sock")

	// context.Background(), not t.Context(): the proxy has to keep splicing during t.Cleanup,
	// which runs after t.Context() is already canceled.
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	require.NoError(t, err, "listen on %s", path)

	var (
		wg      sync.WaitGroup
		mutex   sync.Mutex
		closed  bool
		closers []func()
	)

	// Cleanup closes **both** ends of every spliced connection. Closing only the accepted end is not
	// enough: the copy that reads from the daemon would stay blocked on a read that never returns,
	// because an idle stream sends nothing for the closed write to fail on — which is how a
	// teardown becomes a seventeen-minute hang instead of a clean one.
	t.Cleanup(func() {
		_ = listener.Close()

		mutex.Lock()
		closed = true

		for _, closeBoth := range closers {
			closeBoth()
		}

		closers = nil
		mutex.Unlock()
		wg.Wait()
	})

	go func() {
		for {
			down, acceptErr := listener.Accept()
			if acceptErr != nil {
				// The listener was closed by cleanup; every other error would repeat forever.
				return
			}

			// context.Background() for the same reason as the listener above.
			up, dialErr := (&net.Dialer{}).DialContext(context.Background(), "tcp", upstream)
			if dialErr != nil {
				_ = down.Close()

				continue
			}

			closeBoth := func() {
				_ = down.Close()
				_ = up.Close()
			}

			mutex.Lock()

			if closed {
				mutex.Unlock()
				closeBoth()

				return
			}

			closers = append(closers, closeBoth)
			mutex.Unlock()

			wg.Go(func() {
				defer closeBoth()

				splice(down, up)
			})
		}
	}()

	return path
}

// splice copies bytes both ways until either side ends.
func splice(down, up net.Conn) {
	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = io.Copy(up, down)
	}()

	_, _ = io.Copy(down, up)

	<-done
}
