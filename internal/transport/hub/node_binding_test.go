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

package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// sendHello marshals and writes a HelloPayload on conn.
func sendHello(t *testing.T, ctx context.Context, conn *websocket.Conn, hello *wire.HelloPayload) {
	t.Helper()

	rawPayload, err := json.Marshal(hello)
	if err != nil {
		t.Fatalf("marshal hello: %v", err)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeHello,
		ID:      "hello-" + hello.SelfNodeID,
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write hello: %v", writeErr)
	}
}

// sendRawHeartbeat writes a heartbeat envelope built from arbitrary raw JSON, for simulating a
// pre-v0.6 agent whose heartbeat omits the "report" key entirely (decodes as the zero AgentReport)
// rather than sending an explicit zero value that json.Marshal(wire.HeartbeatPayload{}) would
// produce identically anyway — this makes the intent (an old agent's wire shape) explicit at the
// call site.
func sendRawHeartbeat(t *testing.T, ctx context.Context, conn *websocket.Conn, rawJSON string) {
	t.Helper()

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeHeartbeat,
		ID:      "heartbeat-raw",
		Payload: json.RawMessage(rawJSON),
	})
	if writeErr != nil {
		t.Fatalf("write raw heartbeat: %v", writeErr)
	}
}

// waitForAgentNodeBinding polls GetAgentNodeBinding(agentID) until match reports true, or fails
// the test after 2s.
func waitForAgentNodeBinding(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	agentID string,
	match func(db.AgentNodeBinding) bool,
	what string,
) {
	t.Helper()

	deadline := time.After(2 * time.Second)

	for {
		binding, err := queries.GetAgentNodeBinding(ctx, agentID)
		if err == nil && match(binding) {
			return
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s (last binding=%+v, err=%v)", what, binding, err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestBindAgentNode_ClaimsUnboundNodeOnHello(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendHello(t, ctx, conn, &wire.HelloPayload{
		Hostname:        "manager-1",
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   "27.0.0",
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-claim-1",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" &&
			binding.NodeID.Valid && binding.NodeID.String == "node-claim-1"
	}, "agent to claim node-claim-1")

	// Once the node itself is reported, nodes.agent_id must come from the binding, not from
	// whichever agent happened to upsert the node's facts (see hub.upsertNode).
	sendNodeSnapshot(t, ctx, conn, "node-claim-1", "ready")

	deadline := time.After(2 * time.Second)

	for {
		node, err := queries.GetNodeByID(ctx, "node-claim-1")
		if err == nil && node.AgentID.Valid && node.AgentID.String == agentID {
			return
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for node-claim-1.agent_id to be set from the binding")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestBindAgentNode_DockerUnavailableReportsUnknown(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	// SwarmRole claims "manager" and SelfNodeID is set, but DockerAvailable is false: "unknown"
	// (Docker unreachable) must win over both — a real agent could never actually know its own
	// SwarmNodeID without Docker being reachable in the first place.
	sendHello(t, ctx, conn, &wire.HelloPayload{
		Hostname:        "manager-1",
		SwarmRole:       "manager",
		DockerAvailable: false,
		SelfNodeID:      "node-unreachable",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "unknown" && !binding.NodeID.Valid
	}, "agent to report unknown while Docker is unavailable")
}

func TestBindAgentNode_NonSwarmHostReportsNonSwarm(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendHello(t, ctx, conn, &wire.HelloPayload{
		Hostname:        "standalone-1",
		SwarmRole:       "none",
		DockerAvailable: true,
		SelfNodeID:      "",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "non_swarm" && !binding.NodeID.Valid
	}, "agent to report non_swarm")
}

func TestBindAgentNode_PreV06AgentSwarmRoleReportsUnknownNotNonSwarm(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	// A pre-v0.6 agent never populates SelfNodeID, but a real manager still reports its Swarm
	// role — this combination must not be read as "confirmed non_swarm" (deriveHelloNodeBindingState's
	// SwarmRole cross-check).
	sendHello(t, ctx, conn, &wire.HelloPayload{
		Hostname:        "manager-1",
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "unknown" && !binding.NodeID.Valid
	}, "agent to report unknown, not non_swarm, when SwarmRole/SelfNodeID disagree")
}

func TestBindAgentNode_RefusesCompetingClaimWhileIncumbentOnline(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentA, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, agentB := dialSecondTestAgent(t, ctx, srv, agentA, queries)

	sendHello(t, ctx, connA, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-contested",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentA, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-contested"
	}, "agent A to claim node-contested")

	// Agent A is still connected (implicitly online) and its claim is fresh — a competing claim
	// for the same node from agent B must be refused, not won.
	sendHello(t, ctx, connB, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-contested",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentB, func(binding db.AgentNodeBinding) bool {
		return binding.State == "unknown" && !binding.NodeID.Valid
	}, "agent B's refused claim to report unknown")

	owner, err := queries.GetNodeBindingOwner(ctx, "node-contested")
	if err != nil {
		t.Fatalf("get node binding owner: %v", err)
	}

	if owner.AgentID != agentA {
		t.Errorf(
			"node-contested owner = %q, want %q (refused claim must not win)",
			owner.AgentID,
			agentA,
		)
	}
}

func TestBindAgentNode_SameAgentReclaimingItsOwnNodeIsNotRefused(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendHello(t, ctx, conn, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-self",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-self"
	}, "agent to claim node-self")

	// Refreshed on the next heartbeat from the same agent for the same node — this must not be
	// treated as a competing claim against itself.
	sendRawHeartbeat(
		t,
		ctx,
		conn,
		`{"dockerAvailable":true,"report":{"version":1,"selfNodeId":"node-self"}}`,
	)

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-self"
	}, "agent's own re-claim of node-self to remain bound (not refused)")
}

func TestBindAgentNode_HandoffAfterIncumbentOffline30Minutes(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentA, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, agentB := dialSecondTestAgent(t, ctx, srv, agentA, queries)

	sendHello(t, ctx, connA, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-handoff",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentA, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-handoff"
	}, "agent A to claim node-handoff")

	// Simulate agent A having been continuously offline for well over the 30-minute handoff
	// threshold: status offline, offline_since far in the past (see migration 029 — offline_since,
	// not last_seen_at, is what the handoff eligibility check measures).
	err := queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: agentA,
		Status:  "offline",
	})
	if err != nil {
		t.Fatalf("update agent A status: %v", err)
	}

	err = queries.SetAgentOfflineSince(ctx, agentA, time.Now().Add(-45*time.Minute))
	if err != nil {
		t.Fatalf("set agent A offline_since: %v", err)
	}

	sendHello(t, ctx, connB, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-handoff",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentB, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-handoff"
	}, "agent B to receive the handed-off node-handoff binding")

	waitForAgentNodeBinding(t, ctx, queries, agentA, func(binding db.AgentNodeBinding) bool {
		return binding.State == "unknown" && !binding.NodeID.Valid
	}, "agent A's binding to be released by the handoff")

	owner, err := queries.GetNodeBindingOwner(ctx, "node-handoff")
	if err != nil {
		t.Fatalf("get node binding owner: %v", err)
	}

	if owner.AgentID != agentB {
		t.Errorf("node-handoff owner = %q, want %q after handoff", owner.AgentID, agentB)
	}
}

func TestBindAgentNode_PreV06HeartbeatDoesNotOverwriteBinding(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendHello(t, ctx, conn, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-preserved",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-preserved"
	}, "agent to claim node-preserved")

	// A pre-v0.6 agent's heartbeat omits "report" entirely, decoding it as the zero AgentReport
	// (Version 0). This must be read as "doesn't report this", not as an explicit non_swarm/unknown
	// claim overwriting the binding Hello already established.
	sendRawHeartbeat(t, ctx, conn, `{"dockerAvailable":true}`)

	// Wait until the hub has handled the heartbeat, then assert the binding is still exactly what
	// Hello established.
	syncSession(t, ctx, agentHub, conn)

	binding, err := queries.GetAgentNodeBinding(ctx, agentID)
	if err != nil {
		t.Fatalf("get agent node binding: %v", err)
	}

	if binding.State != "swarm_node" || !binding.NodeID.Valid ||
		binding.NodeID.String != "node-preserved" {
		t.Errorf(
			"binding after pre-v0.6 heartbeat = %+v, want unchanged swarm_node/node-preserved",
			binding,
		)
	}
}

// TestBindAgentNode_TransientDockerUnavailableHeartbeatPreservesBinding covers the fix for a
// Docker-unavailable heartbeat immediately releasing an agent's own swarm_node binding: a
// transient self-reported "unknown" must not downgrade a binding this agent already holds, only a
// stronger signal (this agent's own definitive non_swarm report, or a competing agent's eligible
// offline-handoff claim) may release it.
func TestBindAgentNode_TransientDockerUnavailableHeartbeatPreservesBinding(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendHello(t, ctx, conn, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-transient",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-transient"
	}, "agent to claim node-transient")

	// Docker briefly becomes unreachable while the agent stays connected (status degrades, not
	// offline) — a v0.6+ heartbeat reporting this must not release the binding.
	sendRawHeartbeat(t, ctx, conn, `{"dockerAvailable":false,"report":{"version":1}}`)

	syncSession(t, ctx, agentHub, conn)

	binding, err := queries.GetAgentNodeBinding(ctx, agentID)
	if err != nil {
		t.Fatalf("get agent node binding: %v", err)
	}

	if binding.State != "swarm_node" || !binding.NodeID.Valid ||
		binding.NodeID.String != "node-transient" {
		t.Errorf(
			"binding after transient Docker-unavailable heartbeat = %+v, want unchanged swarm_node/node-transient",
			binding,
		)
	}
}

// TestBindAgentNode_DefinitiveNonSwarmReleasesExistingBinding is
// TestBindAgentNode_TransientDockerUnavailableHeartbeatPreservesBinding's contrast case: a
// definitive non_swarm report (Docker available, genuinely left the Swarm) is a real state change
// and must release the binding, unlike a merely transient "unknown".
func TestBindAgentNode_DefinitiveNonSwarmReleasesExistingBinding(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendHello(t, ctx, conn, &wire.HelloPayload{
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      "node-left-swarm",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "swarm_node" && binding.NodeID.String == "node-left-swarm"
	}, "agent to claim node-left-swarm")

	sendNodeSnapshot(t, ctx, conn, "node-left-swarm", "ready")
	waitForNodeField(t, ctx, queries, "node-left-swarm", func(node *db.Node) bool {
		return node.AgentID.Valid && node.AgentID.String == agentID
	}, "node-left-swarm.agent_id to be synced from the binding")

	sendHello(t, ctx, conn, &wire.HelloPayload{
		SwarmRole:       "none",
		DockerAvailable: true,
		SelfNodeID:      "",
	})

	waitForAgentNodeBinding(t, ctx, queries, agentID, func(binding db.AgentNodeBinding) bool {
		return binding.State == "non_swarm" && !binding.NodeID.Valid
	}, "agent's definitive non_swarm report to release the binding")

	node, err := queries.GetNodeByID(ctx, "node-left-swarm")
	if err != nil {
		t.Fatalf("get node-left-swarm: %v", err)
	}

	if node.AgentID.Valid {
		t.Error("node-left-swarm.agent_id should be released after the definitive non_swarm report")
	}
}

// TestHandleInventorySnapshot_RejectsNonIncreasingGeneration covers generation fencing: a
// same-session snapshot whose Generation does not increase past the last one accepted from that
// session is dropped in full (never applied, never recorded as coverage) rather than trusted as
// fresher data.
func TestHandleInventorySnapshot_RejectsNonIncreasingGeneration(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendGenerationedServiceSnapshot(t, ctx, conn, "svc-gen", "2020-01-01T00:00:02Z", 2)
	waitForServiceField(t, ctx, queries, "svc-gen", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:02Z"
	}, "generation 2 snapshot to land")

	// Generation 1 (a same-session rollback, e.g. a stale, delayed retransmission) must be ignored
	// entirely, not applied over the newer generation-2 data.
	sendGenerationedServiceSnapshot(t, ctx, conn, "svc-gen", "2020-01-01T00:00:01Z", 1)

	syncSession(t, ctx, agentHub, conn)

	svc, err := queries.GetServiceByID(ctx, "svc-gen")
	if err != nil {
		t.Fatalf("get svc-gen: %v", err)
	}

	if svc.CollectedAt != "2020-01-01T00:00:02Z" {
		t.Errorf(
			"svc-gen.collected_at = %q after a non-increasing generation, want unchanged %q",
			svc.CollectedAt, "2020-01-01T00:00:02Z",
		)
	}

	// Generation 3 (a genuine, later report) must still be accepted after the rejected rollback.
	sendGenerationedServiceSnapshot(t, ctx, conn, "svc-gen", "2020-01-01T00:00:03Z", 3)
	waitForServiceField(t, ctx, queries, "svc-gen", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:03Z"
	}, "generation 3 snapshot to land after the rejected rollback")
}

// TestHandleInventorySnapshot_RejectsZeroGenerationAfterPositiveEstablished covers the fix for
// generation fencing being bypassable once a session has accepted a positive generation: a later
// message reporting generation 0 (the "doesn't populate this" exemption) must not be trusted as
// unfenced anymore, since a genuine v0.6+ agent from this exact session already proved it does
// populate the field.
func TestHandleInventorySnapshot_RejectsZeroGenerationAfterPositiveEstablished(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendGenerationedServiceSnapshot(t, ctx, conn, "svc-gen-zero", "2020-01-02T00:00:02Z", 2)
	waitForServiceField(t, ctx, queries, "svc-gen-zero", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-02T00:00:02Z"
	}, "generation 2 snapshot to land")

	// Generation 0 after a positive generation was already established this session must be
	// rejected, not treated as an exempt "legacy agent" report.
	sendGenerationedServiceSnapshot(t, ctx, conn, "svc-gen-zero", "2020-01-02T00:00:00Z", 0)

	syncSession(t, ctx, agentHub, conn)

	svc, err := queries.GetServiceByID(ctx, "svc-gen-zero")
	if err != nil {
		t.Fatalf("get svc-gen-zero: %v", err)
	}

	if svc.CollectedAt != "2020-01-02T00:00:02Z" {
		t.Errorf(
			"svc-gen-zero.collected_at = %q after generation 0 post-positive, want unchanged %q",
			svc.CollectedAt, "2020-01-02T00:00:02Z",
		)
	}
}

// TestHandleInventorySnapshot_RejectsNegativeGeneration covers the fix rejecting a negative
// generation unconditionally, even as the very first message on a fresh session (0 is the only
// legitimate "doesn't populate this" sentinel).
func TestHandleInventorySnapshot_RejectsNegativeGeneration(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendGenerationedServiceSnapshot(t, ctx, conn, "svc-gen-neg", "2020-01-03T00:00:00Z", -1)

	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-gen-neg")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a negative-generation snapshot must never be applied, err = %v", err)
	}
}

// sendGenerationedServiceSnapshot sends a leader-trusted, single-service snapshot carrying an
// explicit Generation, for generation-fencing tests.
func sendGenerationedServiceSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	serviceID, collectedAt string,
	generation int64,
) {
	t.Helper()

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: collectedAt,
		Generation:  generation,
		IsLeader:    true,
		Services: []wire.ServiceRecord{{
			ServiceID:   serviceID,
			Name:        "svc-gen-name",
			Mode:        "replicated",
			ImageRef:    "nginx:1.27",
			CollectedAt: collectedAt,
		}},
	}

	rawPayload, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal generationed snapshot: %v", err)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "gen-snapshot-" + collectedAt,
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write generationed snapshot: %v", writeErr)
	}
}

// TestNodeMembership_LeaderConfirmedRemovalAndRejoin covers docs/features/data-model.md
// "Inventory completeness"'s node membership state: a node absent from the confirmed leader's
// node list is marked removed (removed_at set), never deleted, and rejoining clears it back to
// NULL.
func TestNodeMembership_LeaderConfirmedRemovalAndRejoin(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-01-01T00:00:00Z", "node-stays", "node-leaves")
	waitForNodeField(t, ctx, queries, "node-leaves", func(node *db.Node) bool {
		return node.CollectedAt == "2020-01-01T00:00:00Z"
	}, "first snapshot to land")

	// Second consecutive report from the same session reaches clusterAuthorityConfirmThreshold —
	// membership pruning is now trusted.
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-01-01T00:00:01Z", "node-stays", "node-leaves")
	waitForNodeField(t, ctx, queries, "node-leaves", func(node *db.Node) bool {
		return node.CollectedAt == "2020-01-01T00:00:01Z"
	}, "confirming snapshot to land")

	// Third snapshot omits node-leaves: it must be marked removed (removed_at set), not deleted.
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-01-01T00:00:02Z", "node-stays")
	waitForNodeField(t, ctx, queries, "node-leaves", func(node *db.Node) bool {
		return node.RemovedAt.Valid
	}, "node-leaves to be marked removed")

	stillThere, err := queries.GetNodeByID(ctx, "node-leaves")
	if err != nil {
		t.Fatalf("node-leaves row must still exist (state, not deletion): %v", err)
	}

	if !stillThere.RemovedAt.Valid {
		t.Fatal("node-leaves.removed_at should be set")
	}

	staysNode, err := queries.GetNodeByID(ctx, "node-stays")
	if err != nil {
		t.Fatalf("get node-stays: %v", err)
	}

	if staysNode.RemovedAt.Valid {
		t.Error("node-stays.removed_at should still be NULL")
	}

	// Fourth snapshot: node-leaves rejoins. removed_at must clear back to NULL.
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-01-01T00:00:03Z", "node-stays", "node-leaves")
	waitForNodeField(t, ctx, queries, "node-leaves", func(node *db.Node) bool {
		return !node.RemovedAt.Valid
	}, "node-leaves to rejoin and clear removed_at")
}

// TestNodeMembership_WorkerOnlySnapshotNeverPrunes covers "workers must not claim node-list
// authority": a worker's snapshot always declares KindNode but never KindService/Config/Secret, so
// the leader-authority decision never runs and canPrune stays false — an absent node must not be
// marked removed on account of a worker's report.
func TestNodeMembership_WorkerOnlySnapshotNeverPrunes(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	// Seed node-worker-visible via a leader-confirmed snapshot first (two reports).
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-01-01T00:00:00Z", "node-worker-visible")
	waitForNodeField(t, ctx, queries, "node-worker-visible", func(node *db.Node) bool {
		return node.CollectedAt == "2020-01-01T00:00:00Z"
	}, "first snapshot to land")
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-01-01T00:00:01Z", "node-worker-visible")
	waitForNodeField(t, ctx, queries, "node-worker-visible", func(node *db.Node) bool {
		return node.CollectedAt == "2020-01-01T00:00:01Z"
	}, "confirming snapshot to land")

	// A worker-only snapshot (KindNode only, no Services array, IsLeader unset) reports an empty
	// node list — it must never be trusted to prune, even though this session is now a confirmed
	// cluster-wide leader for services.
	workerSnapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNode},
		CollectedAt: "2020-01-01T00:00:02Z",
		Nodes:       []wire.NodeRecord{},
	}

	rawPayload, err := json.Marshal(workerSnapshot)
	if err != nil {
		t.Fatalf("marshal worker snapshot: %v", err)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "worker-snapshot",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write worker snapshot: %v", writeErr)
	}

	syncSession(t, ctx, agentHub, conn)

	node, err := queries.GetNodeByID(ctx, "node-worker-visible")
	if err != nil {
		t.Fatalf("get node-worker-visible: %v", err)
	}

	if node.RemovedAt.Valid {
		t.Error("a worker-only (no cluster-wide kind) snapshot must never mark a node removed")
	}
}

// TestTaskIngestion_KeepsNodeIDForDepartedButPersistedNode covers the fix re-pointing task
// ingestion at the full persisted nodes table instead of merely the same snapshot's own Nodes
// list: a task referencing a node this controller has already persisted must keep its node_id even
// when that particular snapshot's Nodes array does not repeat it.
func TestTaskIngestion_KeepsNodeIDForDepartedButPersistedNode(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	// Persist node-task-owner via its own snapshot first.
	sendNodeSnapshot(t, ctx, conn, "node-task-owner", "ready")

	deadline := time.After(2 * time.Second)

	for {
		_, err := queries.GetNodeByID(ctx, "node-task-owner")
		if err == nil {
			break
		}

		select {
		case <-deadline:
			t.Fatal("timed out waiting for node-task-owner to be persisted")
		case <-time.After(20 * time.Millisecond):
		}
	}

	// A task-carrying snapshot referencing node-task-owner, but whose own Nodes array is empty —
	// exactly the situation the fix addresses.
	taskSnapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindTask, wire.KindService, wire.KindNode},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		IsLeader:    true,
		Services: []wire.ServiceRecord{{
			ServiceID: "svc-task-owner",
			Name:      "svc-task-owner-name",
			Mode:      "replicated",
			ImageRef:  "nginx:1.27",
		}},
		Tasks: []wire.TaskRecord{{
			TaskID:       "task-departed-node",
			ServiceID:    "svc-task-owner",
			NodeID:       "node-task-owner",
			CurrentState: "running",
			DesiredState: "running",
			ImageRef:     "nginx:1.27",
			CollectedAt:  time.Now().UTC().Format(time.RFC3339),
		}},
		Nodes: []wire.NodeRecord{},
	}

	rawPayload, err := json.Marshal(taskSnapshot)
	if err != nil {
		t.Fatalf("marshal task snapshot: %v", err)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "task-snapshot",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write task snapshot: %v", writeErr)
	}

	taskDeadline := time.After(2 * time.Second)

	for {
		task, getErr := queries.GetTaskByID(ctx, "task-departed-node")
		if getErr == nil {
			if !task.NodeID.Valid || task.NodeID.String != "node-task-owner" {
				t.Fatalf(
					"task.NodeID = %+v, want valid %q (must not be scrubbed for a persisted node)",
					task.NodeID, "node-task-owner",
				)
			}

			return
		}

		if !errors.Is(getErr, sql.ErrNoRows) {
			t.Fatalf("get task: %v", getErr)
		}

		select {
		case <-taskDeadline:
			t.Fatal("timed out waiting for task-departed-node to land")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// sendNodesAndServiceSnapshot sends a leader-confirmable snapshot (Kinds=[Node,Service],
// IsLeader=true, one dummy service so the cluster-wide-authority machinery engages) carrying one
// NodeRecord per nodeID given.
func sendNodesAndServiceSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt string,
	nodeIDs ...string,
) {
	t.Helper()

	nodes := make([]wire.NodeRecord, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		nodes = append(nodes, wire.NodeRecord{
			NodeID:        nodeID,
			Hostname:      nodeID + "-host",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   collectedAt,
		})
	}

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNode, wire.KindService},
		CollectedAt: collectedAt,
		IsLeader:    true,
		Nodes:       nodes,
		Services: []wire.ServiceRecord{{
			ServiceID:   "svc-membership-anchor",
			Name:        "svc-membership-anchor-name",
			Mode:        "replicated",
			ImageRef:    "nginx:1.27",
			CollectedAt: collectedAt,
		}},
	}

	rawPayload, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal nodes+service snapshot: %v", err)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "nodes-service-" + collectedAt,
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write nodes+service snapshot: %v", writeErr)
	}
}

// waitForNodeField polls GetNodeByID(nodeID) until match reports true, or fails the test after 2s.
func waitForNodeField(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	nodeID string,
	match func(*db.Node) bool,
	what string,
) {
	t.Helper()

	deadline := time.After(2 * time.Second)

	for {
		node, err := queries.GetNodeByID(ctx, nodeID)
		if err == nil && match(node) {
			return
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
