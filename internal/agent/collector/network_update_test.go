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
	"errors"
	"testing"

	"github.com/moby/moby/api/types/events"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

var errNodeList = errors.New("node list failed")

// capturedSnapshots collects every inventory snapshot and delta a collector sends.
type capturedSnapshots struct {
	snapshots []*wire.InventorySnapshotPayload
	deltas    int
}

func (captured *capturedSnapshots) sendFn(msgType wire.MessageType, payload any) error {
	if msgType == wire.TypeInventoryDelta {
		captured.deltas++
	}

	if snap, ok := payload.(*wire.InventorySnapshotPayload); ok &&
		msgType == wire.TypeInventorySnapshot {
		captured.snapshots = append(captured.snapshots, snap)
	}

	return nil
}

// TestNetworkRemovalIsReportedAsAList: a network destroy or remove event sends the node's full
// network list, never a delta. For a swarm-scoped network a delta would say "gone" when all this
// node knows is that its last task using it left; a list says what the node still has, and the
// controller prunes a node-local network from it just as the delta removed one.
func TestNetworkRemovalIsReportedAsAList(t *testing.T) {
	t.Parallel()

	for _, action := range []events.Action{events.ActionDestroy, events.ActionRemove} {
		coll, _ := identityCollector(t)
		docker, _ := coll.docker.(*fakeDocker)
		docker.networks = []dockerclient.NetworkInfo{{NetworkID: "net-still-here", Scope: "local"}}

		var captured capturedSnapshots

		coll.handleEvent(t.Context(), &events.Message{
			Type:   events.NetworkEventType,
			Action: action,
			Actor:  events.Actor{ID: "net-overlay"},
		}, captured.sendFn)

		if captured.deltas != 0 {
			t.Errorf("%s: sent %d deltas, want none", action, captured.deltas)
		}

		if len(captured.snapshots) != 1 {
			t.Fatalf(
				"%s: sent %d snapshots, want one network list",
				action,
				len(captured.snapshots),
			)
		}

		snap := captured.snapshots[0]
		if len(snap.Kinds) != 1 || snap.Kinds[0] != wire.KindNetwork {
			t.Errorf("%s: kinds = %v, want only network", action, snap.Kinds)
		}

		if len(snap.Networks) != 1 || snap.Networks[0].NetworkID != "net-still-here" {
			t.Errorf("%s: networks = %+v, want the node's current list", action, snap.Networks)
		}
	}
}

// TestNetworkListLeadership: a manager's network list claims leadership only when the node was the
// leader both before and after the list call, since the claim vouches for the whole list; a failed
// node list is no proof of anything. A worker never claims it, and does not ask.
func TestNetworkListLeadership(t *testing.T) {
	t.Parallel()

	leader := []dockerclient.NodeInfo{{NodeID: nodeA, ManagerStatus: "leader"}}
	follower := []dockerclient.NodeInfo{{NodeID: nodeA, ManagerStatus: "reachable"}}

	answers := func(first, second []dockerclient.NodeInfo, failOn int) func(int) ([]dockerclient.NodeInfo, error) {
		return func(call int) ([]dockerclient.NodeInfo, error) {
			if call == failOn {
				return nil, errNodeList
			}

			if call == 1 {
				return first, nil
			}

			return second, nil
		}
	}

	cases := []struct {
		name       string
		role       string
		nodeList   func(int) ([]dockerclient.NodeInfo, error)
		wantLeader bool
		wantCalls  int
	}{
		{"leader throughout", "manager", answers(leader, leader, 0), true, 2},
		{"lost leadership during the list", "manager", answers(leader, follower, 0), false, 2},
		{"won leadership during the list", "manager", answers(follower, leader, 0), false, 1},
		{"node list failed before", "manager", answers(leader, leader, 1), false, 1},
		{"node list failed after", "manager", answers(leader, leader, 2), false, 2},
		{"worker", "worker", answers(leader, leader, 0), false, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			coll, engine := identityCollector(t)
			engine.set(nodeA, tc.role)
			coll.probe.Recheck(t.Context())

			docker, _ := coll.docker.(*fakeDocker)
			docker.nodeList = tc.nodeList

			var captured capturedSnapshots

			err := coll.sendNetworkUpdate(t.Context(), captured.sendFn)
			if err != nil {
				t.Fatalf("send network update: %v", err)
			}

			if len(captured.snapshots) != 1 {
				t.Fatalf("sent %d snapshots, want one", len(captured.snapshots))
			}

			if got := captured.snapshots[0].IsLeader; got != tc.wantLeader {
				t.Errorf("IsLeader = %v, want %v", got, tc.wantLeader)
			}

			if docker.nodeListCalls != tc.wantCalls {
				t.Errorf("node list called %d times, want %d", docker.nodeListCalls, tc.wantCalls)
			}
		})
	}
}
