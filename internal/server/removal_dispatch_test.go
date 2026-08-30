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

package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestRemovalDispatch_DuplicateVolumeNamesStayDistinct is the case a bare volume name would get
// wrong in the most expensive way available.
//
// Two nodes each hold a volume called "data" with entirely different contents. Removing one must
// leave the other alone, must be leased and audited under an identity that names its node, and must
// be dispatched to the node that actually holds it. A single mistake anywhere in that chain
// destroys the wrong machine's data, and nothing in the response would say so.
func TestRemovalDispatch_DuplicateVolumeNamesStayDistinct(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, dispatchBootstrapToken)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	first := connectRemovalAgent(t, ctx, testSrv, "dispatch-node-a", "node-a")
	second := connectRemovalAgent(t, ctx, testSrv, "dispatch-node-b", "node-b")

	const sharedName = "data"

	sendVolumeSnapshot(t, ctx, first.conn, sharedName)
	sendVolumeSnapshot(t, ctx, second.conn, sharedName)

	// Both rows exist, distinguished only by their agent.
	require.Eventually(t, func() bool {
		_, errA := queries.GetVolumeByNameAndAgent(ctx, sharedName, first.agentID)
		_, errB := queries.GetVolumeByNameAndAgent(ctx, sharedName, second.agentID)

		return errA == nil && errB == nil
	}, waitTimeout, waitPoll, "both nodes' volumes must be collected")

	status, _ := removeResource(t, ctx, testSrv.URL,
		"/api/volumes/"+sharedName+"?agentId="+first.agentID)
	require.Equal(t, http.StatusAccepted, status)

	// The other node's volume is untouched: same name, different data, different row.
	_, err := queries.GetVolumeByNameAndAgent(ctx, sharedName, second.agentID)
	require.NoError(t, err, "removing one node's volume must not remove the other's")

	// And the audit trail can say whose data was destroyed, which a bare name never could.
	require.Eventually(t, func() bool {
		events, err := queries.ListAuditEventsFiltered(ctx, &db.AuditFilterParams{
			TargetType: string(audit.TargetVolume),
			Limit:      50,
		})
		if err != nil {
			return false
		}

		for idx := range events {
			if events[idx].TargetID == first.agentID+":"+sharedName {
				return true
			}
		}

		return false
	}, waitTimeout, waitPoll, "the volume removal must be audited under a node-qualified target")

	// The action was sent to the node that holds the volume, not to whichever agent reported last.
	select {
	case action := <-first.actions:
		assert.Equal(t, wire.ActionVolumeRemove, action.Action)
		assert.Equal(t, sharedName, action.TargetID,
			"the agent is asked for the bare name; the qualification is Runhold's own bookkeeping")
	case <-time.After(waitTimeout):
		t.Fatal("the owning agent never received the removal")
	}

	select {
	case action := <-second.actions:
		t.Fatalf("the other node received %q for a volume it does not own", action.Action)
	case <-time.After(500 * time.Millisecond):
	}
}

// TestRemovalDispatch_SwarmNetworkGoesToAManagerNotTheLastReporter covers the routing defect the
// dispatchroute package exists for, end to end.
//
// Every node in a Swarm sees the same overlay network, and the inventory row's agent_id is simply
// whoever reported it most recently — routinely a worker. Routing off that column would send a
// cluster-wide removal to a node that cannot perform it, and the failure would look like a Docker
// problem rather than the routing bug it is.
func TestRemovalDispatch_SwarmNetworkGoesToAManagerNotTheLastReporter(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, dispatchBootstrapToken)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	manager := connectRemovalAgent(t, ctx, testSrv, "manager-node", managerNodeID)
	worker := connectRemovalAgent(t, ctx, testSrv, "worker-node", workerNodeID)

	// The manager claims leadership twice: cluster authority is only confirmed after consecutive
	// claims from one session, which is what makes it a manager Runhold has actually verified.
	sendOverlaySnapshot(t, ctx, manager.conn, true)
	sendOverlaySnapshot(t, ctx, manager.conn, true)

	// Wait for the manager's snapshots to land before the worker reports: the two connections are
	// processed concurrently, so without this the "last reporter" would be a race.
	require.Eventually(t, func() bool {
		_, err := queries.GetNetworkByID(ctx, dispatchOverlayNetwork)

		return err == nil
	}, waitTimeout, waitPoll, "the manager's overlay network must be collected first")

	// The worker reports the same overlay network last, so it owns the row's agent_id.
	sendOverlaySnapshot(t, ctx, worker.conn, false)

	require.Eventually(t, func() bool {
		row, err := queries.GetNetworkByID(ctx, dispatchOverlayNetwork)

		return err == nil && row.AgentID.String == worker.agentID
	}, waitTimeout, waitPoll, "precondition: the worker must be the row's last reporter")

	status, body := removeResource(t, ctx, testSrv.URL,
		"/api/networks/"+dispatchOverlayNetwork)
	require.Equal(t, http.StatusAccepted, status, "removal refused: %s", body.Message)

	select {
	case action := <-manager.actions:
		assert.Equal(t, wire.ActionNetworkRemove, action.Action)
	case <-time.After(waitTimeout):
		t.Fatal("the confirmed manager never received the removal")
	}

	select {
	case action := <-worker.actions:
		t.Fatalf(
			"the worker received %q for a swarm-scoped network it cannot remove",
			action.Action,
		)
	case <-time.After(500 * time.Millisecond):
	}
}

// removalAgent is one connected fake agent, with the actions the controller sent it.
type removalAgent struct {
	agentID string
	conn    *websocket.Conn
	actions chan wire.ActionRequestPayload
}

func connectRemovalAgent(
	t *testing.T,
	ctx context.Context,
	testSrv *httptest.Server,
	hostname, nodeID string,
) *removalAgent {
	t.Helper()

	//nolint:contextcheck // enrollTestAgent is the shared helper's own signature, unchanged here
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, dispatchBootstrapToken)
	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        hostname,
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   testEngineVersion,
		SwarmRole:       "manager",
		DockerAvailable: true,
		// Reported so the controller binds this agent to its node. Without a binding the coverage
		// algorithm cannot establish that this is a Swarm at all, and every answer is unknown.
		SelfNodeID: nodeID,
	})

	agent := &removalAgent{
		agentID: agentID,
		conn:    conn,
		actions: make(chan wire.ActionRequestPayload, 4),
	}

	startRecordingAgentResponder(ctx, conn, agent.actions)

	return agent
}

func sendVolumeSnapshot(t *testing.T, ctx context.Context, conn *websocket.Conn, name string) {
	t.Helper()

	collectedAt := time.Now().UTC().Format(time.RFC3339)

	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, wire.InventorySnapshotPayload{
		Kinds:        []wire.InventoryKind{wire.KindVolume, wire.KindContainer},
		Completeness: map[wire.InventoryKind]bool{wire.KindVolume: true, wire.KindContainer: true},
		CollectedAt:  collectedAt,
		Volumes: []wire.VolumeRecord{{
			VolumeName:  name,
			Driver:      "local",
			Scope:       "local",
			CollectedAt: collectedAt,
		}},
		Containers: []wire.ContainerRecord{},
	})
}

func sendOverlaySnapshot(t *testing.T, ctx context.Context, conn *websocket.Conn, leader bool) {
	t.Helper()

	collectedAt := time.Now().UTC().Format(time.RFC3339)

	kinds := []wire.InventoryKind{wire.KindNetwork, wire.KindContainer}
	complete := map[wire.InventoryKind]bool{wire.KindNetwork: true, wire.KindContainer: true}

	var (
		nodes    []wire.NodeRecord
		services []wire.ServiceRecord
	)

	if leader {
		services = []wire.ServiceRecord{}

		// Only a leader may report cluster membership, and membership is what tells the coverage
		// algorithm this deployment is a Swarm — without it every answer is honestly unknown.
		//
		// The empty service list is not padding: cluster-wide authority is decided only on a
		// snapshot that declares a manager-only kind, so a leader that reports none never becomes
		// the confirmed manager a swarm-scoped removal has to be dispatched to.
		kinds = append(kinds, wire.KindNode, wire.KindService)
		complete[wire.KindNode] = true
		complete[wire.KindService] = true
		nodes = []wire.NodeRecord{
			{
				NodeID: managerNodeID, Hostname: "manager-node", Role: "manager",
				Availability: "active", Status: "ready", EngineVersion: testEngineVersion,
				OS: "linux", Arch: "amd64",
			},
			{
				NodeID: workerNodeID, Hostname: "worker-node", Role: "worker",
				Availability: "active", Status: "ready", EngineVersion: testEngineVersion,
				OS: "linux", Arch: "amd64",
			},
		}
	}

	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, wire.InventorySnapshotPayload{
		Kinds:        kinds,
		Completeness: complete,
		Nodes:        nodes,
		CollectedAt:  collectedAt,
		IsLeader:     leader,
		Services:     services,
		Networks: []wire.NetworkRecord{{
			NetworkID:   dispatchOverlayNetwork,
			Name:        "overlay-net",
			Driver:      "overlay",
			Scope:       "swarm",
			CollectedAt: collectedAt,
		}},
		Containers: []wire.ContainerRecord{},
	})
}

const (
	dispatchBootstrapToken = "dispatch-bootstrap-token"
	dispatchOverlayNetwork = "net-overlay-fixture"
	managerNodeID          = "node-manager"
	workerNodeID           = "node-worker"
)
