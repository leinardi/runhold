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

package collector

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/docker/docker/api/types/events"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	nodeA = "node-a"
	nodeB = "node-b"
)

var errEngineDown = errors.New("engine down")

// switchableEngine is a probe getter whose answer a test changes between collections.
type switchableEngine struct {
	mu   sync.Mutex
	info *dockerclient.EngineInfo
	err  error
}

func (se *switchableEngine) Info(context.Context) (*dockerclient.EngineInfo, error) {
	se.mu.Lock()
	defer se.mu.Unlock()

	if se.err != nil {
		return nil, se.err
	}

	info := *se.info

	return &info, nil
}

func (se *switchableEngine) set(nodeID, role string) {
	se.mu.Lock()
	defer se.mu.Unlock()

	se.info = &dockerclient.EngineInfo{SwarmNodeID: nodeID, SwarmRole: role}
	se.err = nil
}

func (se *switchableEngine) fail() {
	se.mu.Lock()
	defer se.mu.Unlock()

	se.err = errEngineDown
}

// identityCollector is a collector over a fake engine holding one unscheduled (non-Swarm)
// container, with a probe that reads switchableEngine.
func identityCollector(t *testing.T) (*Collector, *switchableEngine) {
	t.Helper()

	engine := &switchableEngine{}
	engine.set(nodeA, "manager")

	probe := dockerhealth.NewWithGetter(engine)
	probe.Recheck(t.Context())

	docker := newFakeDocker()
	docker.containers = []dockerclient.ContainerInfo{{ContainerID: "standalone"}}
	docker.nodes = []dockerclient.NodeInfo{{NodeID: nodeA}}

	return &Collector{docker: docker, probe: probe, refreshCh: make(chan struct{}, 1)}, engine
}

func hasKind(snap *wire.InventorySnapshotPayload, kind wire.InventoryKind) bool {
	return slices.Contains(snap.Kinds, kind)
}

// TestBuildFollowsARoleChange: a promotion or demotion is reflected by the next collection -- the
// kinds a build claims authority over follow the role the probe reports now.
func TestBuildFollowsARoleChange(t *testing.T) {
	t.Parallel()

	coll, engine := identityCollector(t)

	manager, err := coll.buildFullSnapshot(t.Context())
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	if !hasKind(manager, wire.KindService) || !hasKind(manager, wire.KindNode) {
		t.Errorf("kinds = %v, want a manager's cluster-wide kinds", manager.Kinds)
	}

	engine.set(nodeA, "worker")
	coll.probe.Recheck(t.Context())

	worker, err := coll.buildFullSnapshot(t.Context())
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	if hasKind(worker, wire.KindService) || hasKind(worker, wire.KindNode) || worker.Nodes != nil {
		t.Errorf("kinds = %v nodes = %v, want a demoted node to claim no cluster-wide kind",
			worker.Kinds, worker.Nodes)
	}
}

// TestContainersFollowANodeIDChange: a node that left one swarm and joined another stamps its
// non-Swarm containers with the new node ID from the next collection on.
func TestContainersFollowANodeIDChange(t *testing.T) {
	t.Parallel()

	coll, engine := identityCollector(t)

	var stamped []string

	sendFn := func(_ wire.MessageType, payload any) error {
		snap, _ := payload.(*wire.InventorySnapshotPayload)
		stamped = append(stamped, snap.Containers[0].NodeID)

		return nil
	}

	err := coll.sendContainerUpdate(t.Context(), sendFn)
	if err != nil {
		t.Fatalf("update: %v", err)
	}

	engine.set(nodeB, "worker")
	coll.probe.Recheck(t.Context())

	err = coll.sendContainerUpdate(t.Context(), sendFn)
	if err != nil {
		t.Fatalf("update: %v", err)
	}

	if !slices.Equal(stamped, []string{nodeA, nodeB}) {
		t.Errorf("stamped node IDs = %v, want %v", stamped, []string{nodeA, nodeB})
	}
}

// TestBuildReadsTheIdentityOnce: even a probe whose answer changes on every read yields a build
// whose kinds, node collection and container stamps all come from the same reading.
func TestBuildReadsTheIdentityOnce(t *testing.T) {
	t.Parallel()

	coll, _ := identityCollector(t)

	var reads atomic.Int64

	coll.probeSnapshot = func() dockerhealth.Snapshot {
		if reads.Add(1)%2 == 1 {
			return dockerhealth.Snapshot{
				Available: true,
				Info:      &dockerclient.EngineInfo{SwarmNodeID: nodeA, SwarmRole: "manager"},
			}
		}

		return dockerhealth.Snapshot{
			Available: true,
			Info:      &dockerclient.EngineInfo{SwarmNodeID: nodeB, SwarmRole: "worker"},
		}
	}

	for range 4 {
		before := reads.Load()

		snap, err := coll.buildFullSnapshot(t.Context())
		if err != nil {
			t.Fatalf("build: %v", err)
		}

		if got := reads.Load() - before; got != 1 {
			t.Errorf("identity read %d times in one build, want once", got)
		}

		manager := hasKind(snap, wire.KindService)
		stampedA := snap.Containers[0].NodeID == nodeA

		if manager != hasKind(snap, wire.KindNode) || manager != (len(snap.Nodes) == 1) ||
			manager != stampedA {
			t.Errorf("a build mixed identities: kinds %v, nodes %v, container stamped %q",
				snap.Kinds, snap.Nodes, snap.Containers[0].NodeID)
		}
	}
}

// TestNothingIsSentWhileTheProbeIsUnavailable: with no engine identity there is no build and no
// update, and the caller sees the unreachable-daemon answer rather than an empty node ID.
func TestNothingIsSentWhileTheProbeIsUnavailable(t *testing.T) {
	t.Parallel()

	coll, engine := identityCollector(t)

	engine.fail()
	coll.probe.Recheck(t.Context())

	sent := 0
	sendFn := func(wire.MessageType, any) error {
		sent++

		return nil
	}

	err := coll.collectAndSend(t.Context(), sendFn)
	if !errors.Is(err, errDockerUnavailable) {
		t.Errorf("collectAndSend = %v, want the unreachable-daemon answer", err)
	}

	for name, update := range map[string]func(context.Context, SendFn) error{
		"containers": coll.sendContainerUpdate,
		"services":   coll.sendServiceUpdate,
		"tasks":      coll.sendTaskUpdate,
	} {
		err = update(t.Context(), sendFn)
		if !errors.Is(err, errDockerUnavailable) {
			t.Errorf("%s update = %v, want the unreachable-daemon answer", name, err)
		}
	}

	if sent != 0 {
		t.Errorf("sent %d messages while the probe was unavailable, want none", sent)
	}
}

// TestIdentityUnderConcurrentCollections is for -race: event handling and resyncs run on the same
// collector while the probe's answer changes, and nothing reads the identity unsynchronized.
func TestIdentityUnderConcurrentCollections(t *testing.T) {
	t.Parallel()

	coll, engine := identityCollector(t)

	sendFn := func(wire.MessageType, any) error { return nil }
	event := events.Message{Type: events.ContainerEventType, Action: events.ActionStart}

	var group sync.WaitGroup

	for worker := range 4 {
		group.Go(func() {
			for iteration := range 20 {
				switch (worker + iteration) % 3 {
				case 0:
					coll.handleEvent(t.Context(), &event, sendFn)
				case 1:
					_ = coll.sendSnapshot(t.Context(), sendFn)
				default:
					if iteration%2 == 0 {
						engine.set(nodeB, "worker")
					} else {
						engine.set(nodeA, "manager")
					}

					coll.probe.Recheck(t.Context())
				}
			}
		})
	}

	group.Wait()
}
