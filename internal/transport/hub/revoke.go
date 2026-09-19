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
	"context"
	"log/slog"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
)

// RevokeAgent withdraws agentID's credential behind the agent's own write lock, running commit —
// the caller's transaction, which persists the revocation and its audit row — inside the fence.
//
// The lock is what makes the revocation atomic with respect to everything the agent is doing: a
// message being handled finishes first, a message waiting on the lock observes the revoked flag
// afterwards and is dropped, and a connection that authenticated moments ago cannot register
// itself in between (becomeOnline re-reads the credential under this same lock).
//
// Ordering is deliberate. commit runs first and its error is returned untouched, so a failed
// insert or commit leaves everything as it was: the token still verifies, the session is untouched
// and the request fails. Only once the revocation is durable is the live session marked, torn down
// and closed.
//

func (hub *Hub) RevokeAgent(
	ctx context.Context,
	agentID string,
	commit func(context.Context) error,
) error {
	lock := hub.agentWriteLock(agentID)
	lock.Lock()
	defer lock.Unlock()

	err := commit(ctx)
	if err != nil {
		return err
	}

	hub.tearDownRevokedSession(ctx, agentID)

	return nil
}

// tearDownRevokedSession ends the agent's live session, if it has one, as part of a revocation.
// Called by RevokeAgent with the agent's write lock held.
//
// It does the same bookkeeping as an ordinary disconnect — evict, mark offline, drop the
// session-scoped Compose capability and cluster-wide authority, update the connection metric —
// with one difference: the agent-status event is agent.revoked rather than agent.status_changed
// "offline". The disconnection is a consequence of an operator's decision, not an outage, so
// publishing offline here would raise the same alarm as a host that fell over. Evicting the
// session first is also what makes the socket's own teardown (becomeOfflineIfCurrent, which runs
// once the read loop notices the close) find itself no longer current and stay quiet.
func (hub *Hub) tearDownRevokedSession(ctx context.Context, agentID string) {
	log := logger.L().With(slog.String("agent_id", agentID))

	sess := hub.currentSession(agentID)
	if sess == nil {
		hub.publishAgentRevoked(agentID)

		return
	}

	// Two guards, in this order. The eviction below is the one that fires in practice: it happens
	// in this same locked region, so a message blocked on the lock re-acquires it already
	// superseded and is turned away by the currency check. The flag is the second, set first so it
	// can never be missed — it is what keeps a revoked session refused if a later refactor changes
	// when, or whether, eviction happens, and it is checked at the top of handleMessage where the
	// writes are rather than in one caller. See TestHandleMessage_RevokedSessionWritesNothing,
	// which drives it directly because the end-to-end path cannot.
	sess.revoked.Store(true)

	hub.revokeClusterWideAuthorityIfHeldBy(sess)
	hub.unregisterIfCurrent(sess)

	statusErr := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: agentID,
		Status:  "offline",
	})
	if statusErr != nil {
		log.Warn("set revoked agent offline", slog.String("err", statusErr.Error()))
	}

	clearErr := hub.queries.ClearAgentComposeCapability(ctx, agentID)
	if clearErr != nil {
		log.Warn("clear compose capability", slog.String("err", clearErr.Error()))
	}

	metrics.SetAgentConnected(agentID, false)
	hub.publishAgentRevoked(agentID)

	// Force-closed rather than closed politely: the close handshake waits on a peer this
	// controller has just stopped trusting.
	_ = sess.conn.CloseNow()

	log.Info("agent session closed by revocation")
}

// publishAgentRevoked announces that an agent's credential has been withdrawn. Subscribers that
// treat a disappearing agent as an outage (the notifier's flap window, the dashboard problem feed)
// use it to tell an intentional removal from a failure.
func (hub *Hub) publishAgentRevoked(agentID string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentRevoked,
		Payload: map[string]string{"agentId": agentID},
	})
}
