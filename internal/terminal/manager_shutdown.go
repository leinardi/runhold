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

package terminal

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/logger"
)

// Close ends every session and drains their audit records, in that order, within a bounded budget.
//
// The sequence is the point. opsCtx is canceled first so nothing new is accepted and no sender is
// left waiting on an agent socket. Accepted-but-undispatched starts are given a moment to settle,
// since each will fail its own closing recheck. Every session is then ended concurrently, so ten
// sessions waiting on their agents take one agent timeout rather than ten. Only once the actors
// are done is the audit queue drained, and only then is auditCtx canceled — a terminal.end record
// that outlives its session is the whole reason the queue exists. lifecycleCtx is canceled last,
// as forced cleanup for anything the orderly path could not finish.
func (mgr *Manager) Close(ctx context.Context) error {
	orderly, auditBudget := closeBudgets(ctx)

	mgr.mu.Lock()

	if mgr.closing {
		mgr.mu.Unlock()

		return nil
	}

	mgr.closing = true

	mgr.mu.Unlock()

	mgr.opsCancel()

	deadline := time.Now().Add(orderly)

	mgr.awaitPendingStarts(deadline)

	//nolint:contextcheck // deliberately the manager's lifecycle context, not the caller's: the
	// orderly phase must outlive a caller context that may already be spent, and its own budget
	// is enforced by awaitActors
	mgr.endAllSessions(mgr.lifecycleCtx)
	mgr.awaitActors(deadline)

	drained := mgr.auditQueue.Drain(auditBudget)

	mgr.auditCancel()
	mgr.lifecycleCancel()

	if !drained {
		return errAuditDrainIncomplete
	}

	return nil
}

// errAuditDrainIncomplete reports that shutdown finished before every audit record was written.
// The records that did not land are logged individually by the queue; this is the summary the
// caller can act on.
var errAuditDrainIncomplete = errors.New("terminal audit records did not drain before shutdown")

// closeBudgets splits the manager's share of the shutdown grace period, never exceeding what the
// caller's context actually allows.
func closeBudgets(ctx context.Context) (orderly, auditBudget time.Duration) {
	budget := closeBudget

	deadline, ok := ctx.Deadline()
	if ok {
		remaining := time.Until(deadline)
		if remaining < budget {
			budget = remaining
		}
	}

	if budget <= 0 {
		return 0, 0
	}

	// Multiplying two durations overflows int64 long before ten seconds squared, so the split
	// is done with plain integer shares.
	orderly = budget * closeOrderlyShare / closeTotalShare
	auditBudget = budget - orderly

	return orderly, auditBudget
}

func (mgr *Manager) awaitPendingStarts(deadline time.Time) {
	for time.Now().Before(deadline) {
		mgr.mu.Lock()
		pending := mgr.pendingStarts
		mgr.mu.Unlock()

		if pending == 0 {
			return
		}

		time.Sleep(pendingStartPoll)
	}
}

func (mgr *Manager) endAllSessions(ctx context.Context) {
	mgr.mu.Lock()
	snapshot := make([]*session, 0, len(mgr.sessions))

	for _, sess := range mgr.sessions {
		snapshot = append(snapshot, sess)
	}

	mgr.mu.Unlock()

	var pending sync.WaitGroup

	for _, sess := range snapshot {
		pending.Add(1)

		go func(target *session) {
			defer pending.Done()

			// ctx is the manager's lifecycle context, which stays alive for the whole orderly
			// phase; the budget is enforced by awaitActors rather than by cancellation.
			_, _ = mgr.submit(
				ctx,
				target,
				&command{kind: cmdEnd, reason: reasonControllerShutdown},
			)
		}(sess)
	}

	pending.Wait()
}

func (mgr *Manager) awaitActors(deadline time.Time) {
	done := make(chan struct{})

	go func() {
		mgr.actors.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Until(deadline)):
		logger.L().Warn("terminal sessions did not end within the shutdown budget")
	}
}
