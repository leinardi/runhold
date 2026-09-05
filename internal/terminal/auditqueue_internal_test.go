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
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
)

var errQueueAuditFailure = errors.New("audit write failed")

// queueAuditor is a controllable Auditor: it can fail the first failures calls, delay every write,
// and reports everything it accepted.
type queueAuditor struct {
	mu       sync.Mutex
	accepted []audit.Event
	attempts int
	failures int
	delay    time.Duration
	released chan struct{}
}

func newQueueAuditor() *queueAuditor {
	return &queueAuditor{}
}

func (aud *queueAuditor) Record(ctx context.Context, evt *audit.Event) error {
	aud.mu.Lock()
	aud.attempts++
	remainingFailures := aud.failures

	if remainingFailures > 0 {
		aud.failures--
	}

	delay := aud.delay
	released := aud.released
	aud.mu.Unlock()

	if released != nil {
		select {
		case <-released:
		case <-ctx.Done():
			return fmt.Errorf("queueAuditor release wait: %w", ctx.Err())
		}
	}

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return fmt.Errorf("queueAuditor delay wait: %w", ctx.Err())
		}
	}

	if remainingFailures > 0 {
		return errQueueAuditFailure
	}

	err := ctx.Err()
	if err != nil {
		return fmt.Errorf("queueAuditor record: %w", err)
	}

	aud.mu.Lock()
	defer aud.mu.Unlock()

	aud.accepted = append(aud.accepted, *evt)

	return nil
}

func (aud *queueAuditor) recorded() []audit.Event {
	aud.mu.Lock()
	defer aud.mu.Unlock()

	return append([]audit.Event(nil), aud.accepted...)
}

func (aud *queueAuditor) attemptCount() int {
	aud.mu.Lock()
	defer aud.mu.Unlock()

	return aud.attempts
}

func testEvent(id string) *audit.Event {
	return &audit.Event{
		Action:     "terminal.detach",
		Actor:      "admin",
		TargetType: audit.TargetContainer,
		TargetID:   id,
	}
}

// TestAuditQueue_RetriesTransientFailure pins that a record surviving a failed write is not lost:
// the worker retries with backoff and the record lands on a later attempt.
func TestAuditQueue_RetriesTransientFailure(t *testing.T) {
	t.Parallel()

	aud := newQueueAuditor()
	aud.failures = 2

	queue := newAuditQueue(context.Background(), aud)
	queue.Submit(testEvent("cont-retry"))

	if !queue.Drain(10 * time.Second) {
		t.Fatal("Drain did not finish within its budget")
	}

	got := aud.recorded()
	if len(got) != 1 {
		t.Fatalf("recorded %d events, want 1", len(got))
	}

	if aud.attemptCount() != 3 {
		t.Errorf("attempts = %d, want 3 (two failures then success)", aud.attemptCount())
	}
}

// TestAuditQueue_GivesUpAfterMaxAttempts pins the other end of the retry: a persistently failing
// auditor does not retry forever, and the record is dropped from the queue only after every
// attempt was spent (it is logged at that point, which is the only remaining trace).
func TestAuditQueue_GivesUpAfterMaxAttempts(t *testing.T) {
	t.Parallel()

	aud := newQueueAuditor()
	aud.failures = auditMaxAttempts + 5

	queue := newAuditQueue(context.Background(), aud)
	queue.Submit(testEvent("cont-doomed"))

	if !queue.Drain(10 * time.Second) {
		t.Fatal("Drain did not finish within its budget")
	}

	if len(aud.recorded()) != 0 {
		t.Errorf("recorded %d events, want 0", len(aud.recorded()))
	}

	if aud.attemptCount() != auditMaxAttempts {
		t.Errorf("attempts = %d, want %d", aud.attemptCount(), auditMaxAttempts)
	}
}

// TestAuditQueue_QueueFullSpawnsOneShotAndLosesNothing saturates the queue with a blocked worker
// and asserts the never-drop rule: every record past the buffer gets its own writer, and all of
// them are written once the auditor is released.
func TestAuditQueue_QueueFullSpawnsOneShotAndLosesNothing(t *testing.T) {
	t.Parallel()

	aud := newQueueAuditor()
	aud.released = make(chan struct{})

	queue := newAuditQueue(context.Background(), aud)

	const overflowBy = 25

	total := auditQueueSize + overflowBy
	for i := range total {
		queue.Submit(testEvent("cont-" + strconv.Itoa(i)))
	}

	// The worker is blocked on the first record, so everything past the buffer must have gone to
	// its own writer rather than being dropped or blocking Submit. One fewer than the overflow
	// count is expected: the worker pulled one record off the channel before blocking, which
	// freed exactly one slot.
	if queue.OneShotWriters() < overflowBy-1 {
		t.Errorf("one-shot writers = %d, want at least %d", queue.OneShotWriters(), overflowBy-1)
	}

	close(aud.released)

	if !queue.Drain(30 * time.Second) {
		t.Fatal("Drain did not finish within its budget")
	}

	if len(aud.recorded()) != total {
		t.Errorf("recorded %d events, want %d", len(aud.recorded()), total)
	}

	if queue.OneShotWriters() != 0 {
		t.Errorf("one-shot writers = %d after drain, want 0", queue.OneShotWriters())
	}
}

// TestAuditQueue_SubmitNeverBlocksOnASlowAuditor is the actor's guarantee: submitting is a
// non-blocking call even when every write takes a second.
func TestAuditQueue_SubmitNeverBlocksOnASlowAuditor(t *testing.T) {
	t.Parallel()

	aud := newQueueAuditor()
	aud.delay = 100 * time.Millisecond

	queue := newAuditQueue(context.Background(), aud)

	const submissions = 50

	start := time.Now()

	for i := range submissions {
		queue.Submit(testEvent("cont-" + strconv.Itoa(i)))
	}

	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Errorf("%d submits took %v, want them not to wait on the auditor",
			submissions, elapsed)
	}

	if !queue.Drain(30 * time.Second) {
		t.Fatal("Drain did not finish within its budget")
	}

	if len(aud.recorded()) != submissions {
		t.Errorf("recorded %d events, want %d", len(aud.recorded()), submissions)
	}
}

// TestAuditQueue_DrainReportsBudgetExhaustion pins that a drain that cannot finish says so rather
// than hanging or claiming success.
func TestAuditQueue_DrainReportsBudgetExhaustion(t *testing.T) {
	t.Parallel()

	aud := newQueueAuditor()
	aud.released = make(chan struct{})

	queue := newAuditQueue(context.Background(), aud)
	queue.Submit(testEvent("cont-stuck"))

	if queue.Drain(200 * time.Millisecond) {
		t.Error("Drain reported success while a write was still blocked")
	}

	close(aud.released)
}

// TestAuditQueue_CancelledContextStopsRetrying covers a record submitted once the audit context is
// already gone: it cannot be written, so it is logged rather than retried three times against a
// dead context.
func TestAuditQueue_CancelledContextStopsRetrying(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	aud := newQueueAuditor()
	queue := newAuditQueue(ctx, aud)
	queue.Submit(testEvent("cont-after-cancel"))

	if !queue.Drain(10 * time.Second) {
		t.Fatal("Drain did not finish within its budget")
	}

	if len(aud.recorded()) != 0 {
		t.Errorf("recorded %d events, want 0 on a canceled context", len(aud.recorded()))
	}

	if aud.attemptCount() != 1 {
		t.Errorf("attempts = %d, want 1 — a canceled context is not retried", aud.attemptCount())
	}
}

// TestAuditQueue_SubmitAfterDrainStillWrites pins the last-resort path: a record that arrives
// after the drain is still written, just untracked.
func TestAuditQueue_SubmitAfterDrainStillWrites(t *testing.T) {
	t.Parallel()

	aud := newQueueAuditor()
	queue := newAuditQueue(context.Background(), aud)

	if !queue.Drain(10 * time.Second) {
		t.Fatal("Drain did not finish within its budget")
	}

	queue.Submit(testEvent("cont-late"))

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(aud.recorded()) == 1 {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Error("a record submitted after Drain was never written")
}

// TestAuditQueue_DrainIsIdempotent pins that a second Drain neither panics on the already-closed
// channel nor reports failure.
func TestAuditQueue_DrainIsIdempotent(t *testing.T) {
	t.Parallel()

	queue := newAuditQueue(context.Background(), newQueueAuditor())

	if !queue.Drain(10 * time.Second) {
		t.Fatal("first Drain did not finish within its budget")
	}

	if !queue.Drain(10 * time.Second) {
		t.Error("second Drain reported failure")
	}
}
