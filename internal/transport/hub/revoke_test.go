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
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// errCommitRefused stands in for an audit insert or a commit that failed.
var errCommitRefused = errors.New("commit refused")

// revokeFence starts a revocation that parks inside the fence and reports when it is there. The
// returned entered channel closes once the agent's write lock is held and the caller's own work
// would run; closing release lets the revocation finish, and done carries its error.
//
// This is the barrier the post-revoke race tests need: while entered is closed and release is not,
// the revocation holds exactly the lock a message handler, a registration and a status write all
// have to take, so a test can line an operation up behind it deterministically instead of racing
// two goroutines and hoping.
func revokeFence(
	agentHub *hub.Hub,
	agentID string,
	work func(context.Context) error,
) (entered, release chan struct{}, done chan error) {
	entered = make(chan struct{})
	release = make(chan struct{})
	done = make(chan error, 1)

	go func() {
		done <- agentHub.RevokeAgent(
			context.Background(),
			agentID,
			func(ctx context.Context) error {
				close(entered)
				<-release

				return work(ctx)
			},
		)
	}()

	return entered, release, done
}

// revokeRow is the caller-side work a real revocation does inside the fence, reduced to the one
// statement these tests care about: stamping revoked_at and the sentinel hash.
func revokeRow(queries *db.Queries, agentID string) func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := queries.RevokeAgent(ctx, agentID, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("revoke %s: %w", agentID, err)
		}

		return nil
	}
}

// waitFor closes over the usual "did this happen within the test's patience" wait.
func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// waitRevoked waits for a fenced revocation to finish and reports its error.
func waitRevoked(t *testing.T, done <-chan error) error {
	t.Helper()

	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the revocation to finish")

		return nil
	}
}

// TestRevokeAgent_MessageBlockedOnTheFenceIsDropped is the post-revoke race the fence exists for: a
// message that was already in flight when an admin revoked the agent reaches the write lock only
// after the revocation has committed, and must write nothing.
//
// The message is an inventory snapshot, which is what the write lock is held across handleMessage
// for in the first place: a multi-statement write whose statements must never interleave with, or
// land after, another session's. A heartbeat is sent alongside it, so the two kinds of write —
// many statements and one — are both proven not to land.
func TestRevokeAgent_MessageBlockedOnTheFenceIsDropped(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	agentHub, queries, agentID := fixture.hub, fixture.queries, fixture.agentID

	events := fixture.bus.Subscribe()
	defer events.Unsubscribe()

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	entered, release, done := revokeFence(agentHub, agentID, revokeRow(queries, agentID))

	waitFor(t, entered, "the revocation to take the agent's fence")

	// Sent while the fence is held: the read loop has them in hand and blocks on the write lock.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writeSnapshot(t, ctx, conn, &wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNode},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		Generation:  1,
		Nodes: []wire.NodeRecord{{
			NodeID:        "node-behind-the-fence",
			Hostname:      "revoked-host",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
		}},
	}, "snapshot-behind-the-fence")

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeHeartbeat,
		ID:      "heartbeat-behind-the-fence",
		TS:      time.Now().UTC(),
		Payload: []byte(`{}`),
	})
	if writeErr != nil {
		t.Fatalf("write heartbeat: %v", writeErr)
	}

	close(release)

	revokeErr := waitRevoked(t, done)
	if revokeErr != nil {
		t.Fatalf("RevokeAgent: %v", revokeErr)
	}

	// Neither message got the lock before the revocation, or they got it and found the fence; the
	// inventory write in particular must have left no row behind.
	nodes, err := queries.ListNodes(context.Background())
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}

	if len(nodes) != 0 {
		t.Errorf("inventory from a revoked session was written: %+v", nodes)
	}

	agentRec, err := queries.GetAgentByID(context.Background(), agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.LastSeenAt.Valid {
		t.Errorf("last_seen_at = %v, want it untouched by a message from a revoked session",
			agentRec.LastSeenAt.Time)
	}

	if agentRec.Status != "offline" {
		t.Errorf("agent status = %q, want offline after revocation", agentRec.Status)
	}

	if !agentRec.RevokedAt.Valid {
		t.Error("revoked_at is not set after RevokeAgent")
	}

	assertAgentRevokedPublished(t, events, agentID)

	// The socket is force-closed by the revocation, so the agent cannot keep talking either.
	assertConnClosed(t, conn)
}

// TestRevokeAgent_ActionResultIsNotAccepted pins the other half of the fence: a result for an
// action dispatched before the revocation must not complete its waiter afterwards. Accepting it
// would let a host whose credential has just been withdrawn report the outcome of a mutation.
func TestRevokeAgent_ActionResultIsNotAccepted(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, queries, agentID := fixture.hub, fixture.queries, fixture.agentID

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	const envelopeID = "action-in-flight"

	entry := agentHub.RegisterPendingForTest(agentID, envelopeID)
	if entry == nil {
		t.Fatal("agent has no session to own the pending entry")
	}

	defer agentHub.ReleasePending(entry)

	entered, release, done := revokeFence(agentHub, agentID, revokeRow(queries, agentID))

	waitFor(t, entered, "the revocation to take the agent's fence")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      envelopeID,
		TS:      time.Now().UTC(),
		Payload: []byte(`{"status":"success"}`),
	})
	if writeErr != nil {
		t.Fatalf("write action result: %v", writeErr)
	}

	close(release)

	err := waitRevoked(t, done)
	if err != nil {
		t.Fatalf("RevokeAgent: %v", err)
	}

	// The revoked session's teardown is what ends the wait: the result it sent was dropped, so the
	// entry finishes disconnected, never with that result.
	select {
	case <-entry.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the revoked session's teardown never finished its pending entry")
	}

	outcome, result := entry.Outcome()
	if outcome != hub.OutcomeDisconnected {
		t.Fatalf("outcome = %d (result %+v), want OutcomeDisconnected", outcome, result)
	}
}

// TestRevokeAgent_SessionRegisteringBehindTheFenceIsRefused covers the authenticate-then-register
// race. A connection authenticated while the credential was still live, and reaches registration
// only after the revocation committed: re-reading the credential under the same lock is what stops
// it becoming the agent's live session.
func TestRevokeAgent_SessionRegisteringBehindTheFenceIsRefused(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, queries, agentID := fixture.hub, fixture.queries, fixture.agentID

	entered, release, done := revokeFence(agentHub, agentID, revokeRow(queries, agentID))

	waitFor(t, entered, "the revocation to take the agent's fence")

	// Dialed while the row is still live, so authentication passes. Registration may reach the
	// fence before the release below or after it; both orderings end in the same refusal, because
	// a registration that arrives late re-reads a row that is by then revoked. Not dialAgent: this
	// session must never register, which is the whole assertion.
	conn := fixture.dialAgentUnregistered(t, agentID)
	defer conn.CloseNow()

	close(release)

	revokeErr := waitRevoked(t, done)
	if revokeErr != nil {
		t.Fatalf("RevokeAgent: %v", revokeErr)
	}

	assertConnClosed(t, conn)

	sendErr := agentHub.Send(agentID, &wire.Envelope{Type: wire.TypeActionRequest, ID: "after"})
	if !errors.Is(sendErr, hub.ErrAgentNotConnected) {
		t.Errorf(
			"Send after a refused registration = %v, want %v",
			sendErr,
			hub.ErrAgentNotConnected,
		)
	}

	agentRec, err := queries.GetAgentByID(context.Background(), agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.Status == "online" {
		t.Error("a session refused at registration marked the agent online")
	}
}

// TestRevokeAgent_FailedCommitLeavesTheSessionAlone is the failure half of the contract: when the
// caller's transaction fails — an audit insert that could not be written, a commit that did not
// take — nothing changed. The token is still the agent's, and the session is still live.
func TestRevokeAgent_FailedCommitLeavesTheSessionAlone(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, queries, agentID := fixture.hub, fixture.queries, fixture.agentID

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	err := agentHub.RevokeAgent(
		context.Background(),
		agentID,
		func(context.Context) error { return errCommitRefused },
	)
	if !errors.Is(err, errCommitRefused) {
		t.Fatalf("RevokeAgent = %v, want the caller's own error", err)
	}

	agentRec, getErr := queries.GetAgentByID(context.Background(), agentID)
	if getErr != nil {
		t.Fatalf("get agent: %v", getErr)
	}

	if agentRec.RevokedAt.Valid {
		t.Error("a failed commit left the agent revoked")
	}

	if agentRec.Status != "online" {
		t.Errorf("agent status = %q, want the session left untouched at online", agentRec.Status)
	}

	// Still connected, and still being heard: the heartbeat lands because no fence was raised.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeHeartbeat,
		ID:      "heartbeat-after-failed-revoke",
		TS:      time.Now().UTC(),
		Payload: []byte(`{}`),
	})
	if writeErr != nil {
		t.Fatalf("write heartbeat: %v", writeErr)
	}

	waitForLastSeen(t, fixture, agentID)
}

// TestRevokeAgent_DisconnectedAgentStillPublishesRevoked covers revoking an agent that has no
// session at all — the common case, since an operator usually revokes a host that is already gone.
func TestRevokeAgent_DisconnectedAgentStillPublishesRevoked(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	agentHub, queries, agentID := fixture.hub, fixture.queries, fixture.agentID

	events := fixture.bus.Subscribe()
	defer events.Unsubscribe()

	err := agentHub.RevokeAgent(context.Background(), agentID, revokeRow(queries, agentID))
	if err != nil {
		t.Fatalf("RevokeAgent: %v", err)
	}

	assertAgentRevokedPublished(t, events, agentID)
}

// assertAgentRevokedPublished waits for the agent.revoked event for agentID and fails if an
// ordinary offline status change arrives instead — the whole point of the separate event is that
// an intentional revocation does not read as an outage.
func assertAgentRevokedPublished(t *testing.T, events *eventbus.Subscription, agentID string) {
	t.Helper()

	deadline := time.After(5 * time.Second)

	for {
		select {
		case evt, ok := <-events.C():
			if !ok {
				t.Fatal("event subscription closed before agent.revoked arrived")
			}

			payload, isMap := evt.Payload.(map[string]string)
			if !isMap || payload["agentId"] != agentID {
				continue
			}

			switch evt.Type { //nolint:exhaustive // only the two agent events decide this assertion
			case eventbus.EventAgentRevoked:
				return
			case eventbus.EventAgentStatusChanged:
				if payload["status"] == "offline" {
					t.Fatal(
						"revocation published an offline status change instead of agent.revoked",
					)
				}
			default:
			}
		case <-deadline:
			t.Fatal("timed out waiting for agent.revoked")
		}
	}
}

// assertConnClosed fails unless the server has closed conn.
func assertConnClosed(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var env wire.Envelope

	err := wsjson.Read(ctx, conn, &env)
	if err == nil {
		t.Fatal("read on a revoked session succeeded; want the server to have closed it")
	}

	if ctx.Err() != nil {
		t.Fatalf("read on a revoked session timed out instead of failing closed: %v", err)
	}
}

// waitForLastSeen waits until the agent's heartbeat has been recorded.
func waitForLastSeen(t *testing.T, fixture *hubServer, agentID string) {
	t.Helper()

	testsync.WaitFor(t, 5*time.Second, "the heartbeat to be recorded", func() bool {
		agentRec, err := fixture.queries.GetAgentByID(context.Background(), agentID)
		if err != nil {
			t.Fatalf("get agent: %v", err)
		}

		return agentRec.LastSeenAt.Valid
	})
}
