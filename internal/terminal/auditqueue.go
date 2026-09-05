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
	"sync"
	"sync/atomic"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	// auditQueueSize is how many automatic audit records may wait for the worker before the
	// queue is considered saturated. Sized for a burst of ends across every allowed session
	// rather than for steady state, which is a trickle.
	auditQueueSize = 1024

	// auditAttemptTimeout bounds a single Record call, so one stuck write cannot hold the
	// worker and everything behind it.
	auditAttemptTimeout = 5 * time.Second

	// auditMaxAttempts is how many times a record is tried before it is logged as lost. A
	// transient database lock clears well within this; a persistent failure is a real outage
	// and retrying forever would only bury it.
	auditMaxAttempts = 3

	// auditRetryBackoff is the wait before the second attempt; it doubles for the third.
	auditRetryBackoff = 250 * time.Millisecond
)

// auditQueue writes the audit records a session produces on its own, without the session's actor
// ever waiting on a database.
//
// Two rules shape it. Nothing is dropped: these records are the durable trace of sessions that
// have no other persistence, so losing one loses the only evidence a session ended. And the actor
// never blocks: it owns every state transition for its session, so a slow auditor must not be able
// to stall a detach, an end, or the frames flowing to a browser.
//
// Those rules conflict when the queue is full, and the tie-break is a one-shot writer goroutine
// per record. It costs a goroutine, bounded in practice by sessions × events, and it is visible in
// OneShotWriters. The alternative — dropping — is not available.
//
// User-driven records (terminal.start, terminal.attach, terminal.end_requested) do not come
// through here at all: those are written synchronously and fail closed on the caller's goroutine,
// so the operation fails when its audit record cannot be written.
type auditQueue struct {
	auditor audit.Auditor
	//nolint:containedctx // the queue writes long after each submitting call has returned; this
	// is the manager's audit lifecycle context, held for the queue's own life
	ctx     context.Context
	records chan *audit.Event

	// worker is the single queue-draining goroutine; oneShots are the overflow writers. They are
	// tracked separately so Drain can stop accepting new overflow writers without racing a Wait
	// against an Add.
	worker    sync.WaitGroup
	oneShots  sync.WaitGroup
	mu        sync.Mutex
	draining  bool
	oneShotsN atomic.Int64
}

// newAuditQueue starts the worker. ctx bounds every write the queue makes and must outlive the
// sessions submitting to it; Drain is what ends the queue, not ctx.
func newAuditQueue(ctx context.Context, auditor audit.Auditor) *auditQueue {
	queue := &auditQueue{
		auditor: auditor,
		ctx:     ctx,
		records: make(chan *audit.Event, auditQueueSize),
	}

	queue.worker.Add(1)

	go queue.run(ctx)

	return queue
}

// Submit hands evt to the queue. It never blocks and never drops: a full queue spawns a one-shot
// writer for that record instead.
//
// The whole decision is made under the mutex, because Drain closes the channel under the same
// mutex — an enqueue that raced the close would panic rather than merely miss the drain. The send
// itself is non-blocking, so the lock is never held on a slow path.
func (queue *auditQueue) Submit(evt *audit.Event) {
	queue.mu.Lock()

	if queue.draining {
		queue.mu.Unlock()

		// Nothing is waiting for this one: Drain has already decided what it would wait for.
		// It is still written, and the log line says it was not accounted for.
		logger.L().Error(
			"terminal audit record submitted after the queue drained; writing it untracked",
			"action", evt.Action,
			"actor", evt.Actor,
			"target_id", evt.TargetID,
		)

		queue.startWriter(queue.ctx, evt, false)

		return
	}

	select {
	case queue.records <- evt:
		queue.mu.Unlock()

		return
	default:
	}

	queue.oneShots.Add(1)
	queue.mu.Unlock()

	queue.startWriter(queue.ctx, evt, true)
}

// OneShotWriters reports how many overflow writers are in flight. It is the debug signal for queue
// saturation — no new metric series is exported for terminal sessions.
func (queue *auditQueue) OneShotWriters() int64 {
	return queue.oneShotsN.Load()
}

// Drain stops accepting overflow writers, waits for the worker to finish everything already
// queued and for the in-flight overflow writers to return, and gives up when budget expires. It
// reports whether everything was written before the deadline.
//
// The caller must have stopped every submitter first. A record submitted after Drain returns is
// still written, but nothing waits for it, and it is logged as such.
func (queue *auditQueue) Drain(budget time.Duration) bool {
	queue.mu.Lock()
	alreadyDraining := queue.draining
	queue.draining = true

	if !alreadyDraining {
		close(queue.records)
	}

	queue.mu.Unlock()

	if alreadyDraining {
		return true
	}

	finished := make(chan struct{})

	go func() {
		queue.worker.Wait()
		queue.oneShots.Wait()
		close(finished)
	}()

	select {
	case <-finished:
		return true
	case <-time.After(budget):
		logger.L().Error(
			"terminal audit queue did not drain within its budget",
			"budget", budget,
			"one_shot_writers", queue.OneShotWriters(),
		)

		return false
	}
}

// run drains the queue until it is closed by Drain. Closing the channel rather than signaling
// separately is what makes the drain complete: the range ends only after every already-queued
// record has been written.
func (queue *auditQueue) run(ctx context.Context) {
	defer queue.worker.Done()

	for evt := range queue.records {
		queue.writeWithRetry(ctx, evt)
	}
}

// startWriter writes evt on its own goroutine. tracked says whether Drain is waiting for it, which
// is true for the queue-full path and false for a record submitted after the drain began; the
// caller has already done the oneShots.Add for a tracked writer, under the mutex.
func (queue *auditQueue) startWriter(ctx context.Context, evt *audit.Event, tracked bool) {
	queue.oneShotsN.Add(1)

	go func() {
		defer queue.oneShotsN.Add(-1)

		if tracked {
			defer queue.oneShots.Done()
		}

		queue.writeWithRetry(ctx, evt)
	}()
}

// writeWithRetry tries evt until it lands or the attempts run out, then logs it. The log line
// carries the record's own fields: for terminal actions PrevState is session metadata — session
// and agent IDs, reasons, counters — and never PTY contents, so a lost record can still be
// reconstructed from the logs without leaking session output.
func (queue *auditQueue) writeWithRetry(ctx context.Context, evt *audit.Event) {
	backoff := auditRetryBackoff

	var lastErr error

	for attempt := 1; attempt <= auditMaxAttempts; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, auditAttemptTimeout)
		err := queue.auditor.Record(attemptCtx, evt)

		cancel()

		if err == nil {
			return
		}

		lastErr = err

		// A canceled audit context will fail every remaining attempt the same way; spending
		// the backoff on it only delays the log line that says the record was lost.
		if ctx.Err() != nil {
			break
		}

		if attempt < auditMaxAttempts {
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
			}

			backoff *= 2
		}
	}

	logger.L().Error(
		"terminal audit record lost",
		"action", evt.Action,
		"actor", evt.Actor,
		"trigger", evt.Trigger,
		"target_type", evt.TargetType,
		"target_id", evt.TargetID,
		"node_id", evt.NodeID,
		"result", evt.Result,
		"details", evt.PrevState,
		"err", lastErr,
	)
}
