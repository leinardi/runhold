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

package hub

import (
	"testing"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// pendingHub is a hub holding exactly the given sessions, the last one current for its agent.
func pendingHub(sessions ...*session) *Hub {
	agentHub := &Hub{
		sessions: make(map[string]*session),
		pending:  make(map[string]*PendingEntry),
	}

	for _, sess := range sessions {
		agentHub.sessions[sess.agentID] = sess
	}

	return agentHub
}

// testAgentID is the one agent these tests' sessions belong to.
const testAgentID = "agent-1"

func namedSession(sessionID string) *session {
	sess := liveSession(testAgentID, wire.ProtocolVersion)
	sess.sessionID = sessionID

	return sess
}

func sendAction(t *testing.T, agentHub *Hub, envelopeID string) *PendingEntry {
	t.Helper()

	entry, err := agentHub.RegisterAndSend(testAgentID, &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   envelopeID,
	})
	if err != nil {
		t.Fatalf("RegisterAndSend: %v", err)
	}

	return entry
}

func requirePending(t *testing.T, entry *PendingEntry, why string) {
	t.Helper()

	select {
	case <-entry.Done():
		outcome, _ := entry.Outcome()
		t.Fatalf("entry finished with outcome %d; %s", outcome, why)
	default:
	}
}

// A result from a session the action was not sent on is not its owner's answer: the entry stays
// pending, and the owner's teardown then finishes it disconnected.
func TestCompletePending_ResultFromAnotherSessionIsDropped(t *testing.T) {
	t.Parallel()

	owner := namedSession("session-owner")
	agentHub := pendingHub(owner)
	entry := sendAction(t, agentHub, "op-1")

	replacement := namedSession("session-replacement")
	agentHub.completePending(replacement, "op-1", wire.ActionResultPayload{
		Status: wire.ActionStatusSuccess,
	})

	requirePending(t, entry, "a non-owner's result must leave it pending")

	agentHub.finishSessionEntries(owner)

	outcome, _ := entry.Outcome()
	if outcome != OutcomeDisconnected {
		t.Fatalf("outcome after the owner's teardown = %d, want OutcomeDisconnected", outcome)
	}
}

// A result that arrives after the entry finished disconnected is dropped; the outcome stands.
func TestCompletePending_LateResultAfterDisconnectIsDropped(t *testing.T) {
	t.Parallel()

	owner := namedSession("session-owner")
	agentHub := pendingHub(owner)
	entry := sendAction(t, agentHub, "op-1")

	agentHub.finishSessionEntries(owner)
	agentHub.completePending(owner, "op-1", wire.ActionResultPayload{
		Status: wire.ActionStatusSuccess,
	})

	outcome, result := entry.Outcome()
	if outcome != OutcomeDisconnected || result.Status != "" {
		t.Fatalf("outcome = %d with %+v, want OutcomeDisconnected and no result", outcome, result)
	}
}

// An accepted result wins over every later finish: the teardown, a timeout and a cancellation all
// lose, and the waiter reads the result.
func TestPendingEntry_AcceptedResultWinsOverEveryLaterFinish(t *testing.T) {
	t.Parallel()

	owner := namedSession("session-owner")
	agentHub := pendingHub(owner)
	entry := sendAction(t, agentHub, "op-1")

	agentHub.completePending(owner, "op-1", wire.ActionResultPayload{
		Status: wire.ActionStatusSuccess,
	})
	agentHub.finishSessionEntries(owner)

	for _, outcome := range []PendingOutcome{OutcomeTimeout, OutcomeCanceled} {
		if entry.Finish(outcome) {
			t.Fatalf("Finish(%d) won over an accepted result", outcome)
		}
	}

	outcome, result := entry.Outcome()
	if outcome != OutcomeResult || result.Status != wire.ActionStatusSuccess {
		t.Fatalf("outcome = %d with %+v, want the accepted result", outcome, result)
	}
}

// A superseded session's teardown finishes only its own entries, never those of the session that
// replaced it.
func TestFinishSessionEntries_SupersededTeardownLeavesTheReplacementsEntries(t *testing.T) {
	t.Parallel()

	old := namedSession("session-old")
	agentHub := pendingHub(old)
	oldEntry := sendAction(t, agentHub, "op-old")

	replacement := namedSession("session-new")
	agentHub.sessions[testAgentID] = replacement
	newEntry := sendAction(t, agentHub, "op-new")

	agentHub.finishSessionEntries(old)

	if outcome, _ := oldEntry.Outcome(); outcome != OutcomeDisconnected {
		t.Fatalf("old entry outcome = %d, want OutcomeDisconnected", outcome)
	}

	requirePending(t, newEntry, "the superseded session's teardown must not finish it")

	agentHub.finishSessionEntries(replacement)

	if outcome, _ := newEntry.Outcome(); outcome != OutcomeDisconnected {
		t.Fatalf("new entry outcome = %d, want OutcomeDisconnected", outcome)
	}
}

// A send to a session whose read loop has already exited is a plain failure, and leaves nothing
// registered: nothing reached the agent.
func TestRegisterAndSend_ClosedSessionRegistersNothing(t *testing.T) {
	t.Parallel()

	sess := namedSession("session-closed")
	close(sess.done)

	agentHub := pendingHub(sess)

	_, err := agentHub.RegisterAndSend(testAgentID, &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   "op-1",
	})
	if err == nil {
		t.Fatal("RegisterAndSend on a closed session succeeded")
	}

	if len(agentHub.pending) != 0 {
		t.Fatalf("a failed send left %d pending entries", len(agentHub.pending))
	}
}
