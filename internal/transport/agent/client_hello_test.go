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

package agent

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// stubEngineInfo is a dockerhealth engine-info getter whose answer the test swaps between probe
// cycles, standing in for a Swarm join/leave that happens while Docker stays continuously
// reachable — the case that never produces an availability transition.
type stubEngineInfo struct {
	mu   sync.Mutex
	info *dockerclient.EngineInfo
	err  error
}

// errDockerUnreachable stands in for a daemon that has gone away.
var errDockerUnreachable = errors.New("dial unix /var/run/docker.sock: connection refused")

func (stub *stubEngineInfo) Info(_ context.Context) (*dockerclient.EngineInfo, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()

	return stub.info, stub.err
}

func (stub *stubEngineInfo) set(info *dockerclient.EngineInfo, err error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()

	stub.info = info
	stub.err = err
}

// TestCurrentHello_UsesCurrentProbeSnapshot covers the reconnect path: the cached Hello is only
// refreshed by the probe's OnChange callback, which fires on availability transitions, so a
// mid-session Swarm join/leave with Docker reachable throughout never updates it. Sending the cache
// verbatim on reconnect would re-assert a stale SelfNodeID, and the hub binds agent_node_bindings
// from exactly that field — rebinding the agent to the node it used to run on until the first
// heartbeat corrected it.
func TestCurrentHello_UsesCurrentProbeSnapshot(t *testing.T) {
	ctx := context.Background()

	stub := &stubEngineInfo{}
	stub.set(&dockerclient.EngineInfo{
		Hostname:      "host-a",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		SwarmNodeID:   "node-old",
	}, nil)

	probe := dockerhealth.NewWithGetter(stub)

	cli := New(
		"http://controller.invalid", "agent-1", "token",
		&wire.HelloPayload{Hostname: "host-a"},
		probe,
		nil, nil, nil, nil, nil,
	)

	// First check is an unavailable→available transition, so OnChange fires and seeds the cache.
	probe.Recheck(ctx)

	if cli.hello.SelfNodeID != "node-old" {
		t.Fatalf("cached hello SelfNodeID after first probe: got %q, want %q",
			cli.hello.SelfNodeID, "node-old")
	}

	// Swarm identity changes with Docker continuously reachable: no availability transition, so
	// OnChange does not fire and the cache deliberately stays stale.
	stub.set(&dockerclient.EngineInfo{
		Hostname:      "host-a",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		SwarmNodeID:   "node-new",
	}, nil)
	probe.Recheck(ctx)

	if cli.hello.SelfNodeID != "node-old" {
		t.Fatalf("precondition: the cache should still be stale, got %q", cli.hello.SelfNodeID)
	}

	hello := cli.currentHello()

	if hello.SelfNodeID != "node-new" {
		t.Errorf("hello SelfNodeID: got %q, want %q", hello.SelfNodeID, "node-new")
	}

	if hello.SwarmRole != "manager" {
		t.Errorf("hello SwarmRole: got %q, want %q", hello.SwarmRole, "manager")
	}

	if !hello.DockerAvailable {
		t.Error("hello DockerAvailable: got false, want true")
	}

	// Docker unreachable must clear SelfNodeID rather than leave a stale value: "unknown" is never
	// the same claim as "confirmed non-Swarm".
	stub.set(nil, errDockerUnreachable)
	probe.Recheck(ctx)

	hello = cli.currentHello()

	if hello.SelfNodeID != "" {
		t.Errorf("hello SelfNodeID with Docker unavailable: got %q, want empty", hello.SelfNodeID)
	}

	if hello.DockerAvailable {
		t.Error("hello DockerAvailable with Docker unavailable: got true, want false")
	}
}
