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

package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/redact"
)

const (
	// sinkQueueSize bounds the per-sink delivery backlog. Beyond it, events are dropped (and the
	// drop counted) rather than blocking the runtime operation that produced them (security.md §5.7).
	sinkQueueSize = 256
	// sinkDeliveryTimeout caps a single delivery attempt.
	sinkDeliveryTimeout = 10 * time.Second

	sinkTypeWebhook = "webhook"
	sinkTypeSyslog  = "syslog"

	// terminalActionPrefix marks audit actions whose PrevState/ErrorDetails may carry the
	// user-supplied terminal command; those fields are stripped before export (security.md §5.7:
	// "Secrets and terminal contents must never be exported.").
	terminalActionPrefix = "terminal."
)

// sinkPayload is the non-secret projection of an audit Event exported to sinks. It carries the
// operation ID so external logs can be correlated with Runhold history (security.md §5.7); it never
// includes secrets, terminal contents, or raw logs — Event holds none of those.
type sinkPayload struct {
	OperationID  string    `json:"operationId"`
	RunID        string    `json:"runId,omitempty"`
	Trigger      string    `json:"trigger"`
	Actor        string    `json:"actor"`
	TargetType   string    `json:"targetType"`
	TargetID     string    `json:"targetId"`
	TargetName   string    `json:"targetName,omitempty"`
	NodeID       string    `json:"nodeId,omitempty"`
	Action       string    `json:"action"`
	PrevState    string    `json:"prevState,omitempty"`
	Result       string    `json:"result"`
	ErrorDetails string    `json:"errorDetails,omitempty"`
	Outcome      *Outcome  `json:"outcome,omitempty"`
	StartedAt    time.Time `json:"startedAt"`
	EndedAt      time.Time `json:"endedAt,omitzero"`
}

func newSinkPayload(evt *Event) sinkPayload {
	payload := sinkPayload{
		OperationID: evt.OperationID,
		RunID:       evt.RunID,
		Trigger:     string(evt.Trigger),
		Actor:       evt.Actor,
		TargetType:  string(evt.TargetType),
		TargetID:    evt.TargetID,
		TargetName:  evt.TargetName,
		NodeID:      evt.NodeID,
		Action:      evt.Action,
		PrevState:   evt.PrevState,
		Result:      string(evt.Result),
		// Sinks receive the in-memory Event, not the stored row, so the insert-site redaction
		// never ran on this copy: redact again here (security.md §5.7).
		ErrorDetails: redact.Credentials(evt.ErrorDetails),
		// Sinks receive the in-memory Event, so nothing has validated this outcome: an invalid one
		// is dropped rather than exported, for the same reason ErrorDetails is redacted again here.
		Outcome:   validOutcomeOrNil(evt.Outcome),
		StartedAt: evt.StartedAt,
		EndedAt:   evt.EndedAt,
	}

	// terminal.* audits carry the user-supplied command in PrevState (and possibly ErrorDetails);
	// never export terminal contents off-box (security.md §5.7). The outcome is stripped by the
	// same rule rather than by what its terminal arm happens to hold today: a prefix-based, uniform
	// rule means a field added to that arm later cannot leak silently.
	if strings.HasPrefix(evt.Action, terminalActionPrefix) {
		payload.PrevState = ""
		payload.ErrorDetails = ""
		payload.Outcome = nil
	}

	return payload
}

// Sink delivers audit events to an external system (webhook, syslog, …).
type Sink interface {
	// Name returns the sink type ("webhook", "syslog").
	Name() string
	// Target returns a human-readable, non-secret delivery target for status pages.
	Target() string
	// Deliver sends one event. It must be safe for concurrent use.
	Deliver(ctx context.Context, evt *Event) error
}

// SinkStatus is a point-in-time snapshot of one sink's delivery health, surfaced on /readyz
// (security.md §5.7: "Delivery failures should be visible in health/status pages.").
type SinkStatus struct {
	Type        string
	Target      string
	Healthy     bool
	LastError   string
	LastAttempt time.Time
	Dropped     int64
}

// SinkStatusProvider exposes sink delivery health. The server type-asserts its Auditor against it.
type SinkStatusProvider interface {
	SinkStatus() []SinkStatus
}

// SinkFanout delivers an already-persisted audit event to external sinks. The server type-asserts
// its Auditor against it so that events appended outside Record still reach sinks.
type SinkFanout interface {
	Fanout(evt *Event)
}

// sinkWorker owns one sink and drains its bounded queue on a dedicated goroutine, so a slow or
// failing sink never blocks Record nor stalls the other sinks.
type sinkWorker struct {
	sink   Sink
	queue  chan *Event
	wg     sync.WaitGroup
	mu     sync.Mutex
	status SinkStatus
	// onExit runs when the worker goroutine returns. A test seam, nil in production.
	onExit func()
	// interrupted records a delivery Close cut short.
	interrupted atomic.Bool
}

// run drains the queue until stop is signaled, then abandons the remaining backlog — those events
// are already persisted in the DB, and sink delivery is best-effort. The leading stop check bounds
// post-shutdown work: after stop is observed at the top of the loop the worker returns without
// pulling more. If stop closes between the two selects the worker may still deliver one queued
// event (bare select picks randomly when both are ready), so a worker performs at most one delivery
// after stop — plus any already in-flight one. Close therefore waits O(one delivery), not O(queue).
//
// abort is what interrupts the in-flight delivery itself: Close cancels it when its own context
// ends, so a delivery still running at the end of the shutdown budget is cut short rather than
// allowed its full sinkDeliveryTimeout past it.
func (w *sinkWorker) run(stop <-chan struct{}, abort context.Context) {
	defer w.wg.Done()

	if w.onExit != nil {
		defer w.onExit()
	}

	for {
		// Fast path: if stop is already observed, return without pulling further backlog.
		select {
		case <-stop:
			return
		default:
		}

		select {
		case <-stop:
			return
		case evt := <-w.queue:
			w.deliver(abort, evt)
		}
	}
}

// enqueue copies the event and non-blockingly hands it to the worker; a full queue drops the event
// and marks the sink unhealthy rather than blocking the caller.
func (w *sinkWorker) enqueue(evt *Event) {
	evtCopy := *evt

	select {
	case w.queue <- &evtCopy:
	default:
		w.mu.Lock()
		w.status.Dropped++
		w.status.Healthy = false
		w.status.LastError = "delivery queue full — event dropped"
		w.status.LastAttempt = time.Now()
		w.mu.Unlock()

		logger.L().Warn("audit sink queue full — event dropped",
			slog.String("sink", w.sink.Name()),
			slog.String("target", w.sink.Target()))
	}
}

func (w *sinkWorker) deliver(abort context.Context, evt *Event) {
	ctx, cancel := context.WithTimeout(abort, sinkDeliveryTimeout)
	defer cancel()

	err := w.sink.Deliver(ctx, evt)
	if err != nil && abort.Err() != nil {
		w.interrupted.Store(true)
	}

	w.mu.Lock()
	w.status.LastAttempt = time.Now()

	if err != nil {
		w.status.Healthy = false
		w.status.LastError = err.Error()
	} else {
		w.status.Healthy = true
		w.status.LastError = ""
	}
	w.mu.Unlock()

	if err != nil {
		logger.L().Warn("audit sink delivery failed",
			slog.String("sink", w.sink.Name()),
			slog.String("target", w.sink.Target()),
			slog.String("err", err.Error()))
	}
}

func (w *sinkWorker) snapshot() SinkStatus {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.status
}

// SinkAuditor wraps an Auditor and fans each recorded event out to external sinks asynchronously.
// Delivery failures never propagate to Record's caller, so they cannot block the runtime operation
// that produced the event (security.md §5.7).
type SinkAuditor struct {
	inner   Auditor
	workers []*sinkWorker
	stop    chan struct{}
	// abort parents every delivery's context; cancelAbort interrupts the in-flight ones.
	abort       context.Context //nolint:containedctx // the workers' shared abort signal, not a request context
	cancelAbort context.CancelFunc
	mu          sync.RWMutex
	closed      bool
}

// NewSinkAuditor wraps inner so that every successfully recorded event is also fanned out to sinks.
func NewSinkAuditor(inner Auditor, sinks []Sink) *SinkAuditor {
	return newSinkAuditor(inner, sinks, nil)
}

func newSinkAuditor(inner Auditor, sinks []Sink, onWorkerExit func()) *SinkAuditor {
	stop := make(chan struct{})
	abort, cancelAbort := context.WithCancel(context.Background())
	workers := make([]*sinkWorker, 0, len(sinks))

	for _, sink := range sinks {
		worker := &sinkWorker{
			sink:  sink,
			queue: make(chan *Event, sinkQueueSize),
			status: SinkStatus{
				Type:    sink.Name(),
				Target:  sink.Target(),
				Healthy: true,
			},
			onExit: onWorkerExit,
		}
		worker.wg.Add(1)

		go worker.run(stop, abort)

		workers = append(workers, worker)
	}

	return &SinkAuditor{
		inner:       inner,
		workers:     workers,
		stop:        stop,
		abort:       abort,
		cancelAbort: cancelAbort,
	}
}

// Record persists the event via the inner auditor, then (on success) fans it out to the sinks.
func (sa *SinkAuditor) Record(ctx context.Context, evt *Event) error {
	err := sa.inner.Record(ctx, evt)
	if err != nil {
		return err //nolint:wrapcheck // pass-through; the inner auditor already provides error context
	}

	sa.Fanout(evt)

	return nil
}

// Fanout delivers an already-persisted event to the sinks without recording it again.
//
// The dispatcher appends its events inside the settle transaction rather than through Record, so
// Record's own fan-out never runs for them; without this they would reach no sink at all. Callers
// must only pass events that are already persisted — Fanout writes nothing itself.
func (sa *SinkAuditor) Fanout(evt *Event) {
	sa.mu.RLock()
	defer sa.mu.RUnlock()

	if sa.closed {
		return
	}

	for _, worker := range sa.workers {
		worker.enqueue(evt)
	}
}

// SinkStatus returns a snapshot of every sink's delivery health.
func (sa *SinkAuditor) SinkStatus() []SinkStatus {
	out := make([]SinkStatus, 0, len(sa.workers))
	for _, worker := range sa.workers {
		out = append(out, worker.snapshot())
	}

	return out
}

// errSinkDeliveryInterrupted reports a Close whose context ended while a delivery was still in
// flight, so that delivery was cut short.
var errSinkDeliveryInterrupted = errors.New("audit sink delivery interrupted at close")

// Close stops accepting new events and signals the workers to stop. Workers take no more queued
// events: the backlog is abandoned, and stays in the audit DB, since sink delivery is a
// best-effort export. A delivery already in flight may finish, until ctx ends: then it is
// interrupted, counted as failed and logged. Close returns only after every worker goroutine has
// exited, with an error when it had to interrupt one.
func (sa *SinkAuditor) Close(ctx context.Context) error {
	sa.mu.Lock()
	if sa.closed {
		sa.mu.Unlock()

		return nil
	}

	sa.closed = true
	close(sa.stop)
	sa.mu.Unlock()

	stopAfter := context.AfterFunc(ctx, sa.cancelAbort)

	interrupted := 0

	for _, worker := range sa.workers {
		worker.wg.Wait()

		if worker.interrupted.Load() {
			interrupted++
		}
	}

	stopAfter()
	sa.cancelAbort()

	if interrupted > 0 {
		return fmt.Errorf("%w (%d sinks): %w", errSinkDeliveryInterrupted, interrupted, ctx.Err())
	}

	return nil
}

// SinksFromConfig builds the configured sinks. It returns nil when no sinks are configured.
func SinksFromConfig(cfg config.AuditConfig) ([]Sink, error) {
	if len(cfg.Sinks) == 0 {
		return nil, nil
	}

	sinks := make([]Sink, 0, len(cfg.Sinks))
	for i := range cfg.Sinks {
		sinkCfg := cfg.Sinks[i]

		switch sinkCfg.Type {
		case sinkTypeWebhook:
			sink, err := newWebhookSink(&sinkCfg)
			if err != nil {
				return nil, err
			}

			sinks = append(sinks, sink)
		case sinkTypeSyslog:
			sink, err := newSyslogSink(&sinkCfg)
			if err != nil {
				return nil, err
			}

			sinks = append(sinks, sink)
		default:
			return nil, fmt.Errorf( //nolint:err113 // dynamic value from user config
				"audit sink: unknown type %q",
				sinkCfg.Type,
			)
		}
	}

	return sinks, nil
}

// readSinkToken loads a bearer token from a file, mirroring the notify channel pattern: secrets are
// supplied via Docker secrets (token_file), never inline. An empty path yields no credential.
func readSinkToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read audit sink token file %q: %w", path, err)
	}

	return strings.TrimRight(string(data), " \t\r\n"), nil
}
