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

// Package eventbus provides an in-process pub-sub broker for inventory, audit, and log events.
package eventbus

import (
	"context"
	"sync"
	"time"
)

const (
	// subChanSize is the per-subscriber buffered channel capacity.
	// A slow subscriber that falls behind is dropped with a ErrSubscriberLagging close.
	subChanSize = 64
)

// EventType classifies a published event so subscribers can filter.
type EventType string

const (
	EventInventoryUpdated       EventType = "inventory.updated"
	EventContainerStatusChanged EventType = "container.status_changed"
	EventServiceStatusChanged   EventType = "service.status_changed"
	// EventServiceUpdateStatusChanged is published when a service's swarm.UpdateStatus.State
	// (update/rollback forensics, §7.3.1) changes across an inventory snapshot — distinct from
	// EventServiceStatusChanged, which reports desired/running replica drift, not Docker's own
	// rollout state. Consumed by the notifier to detect service.update_failed/service.rolled_back
	// (notifications.md).
	EventServiceUpdateStatusChanged EventType = "service.update_status_changed"
	EventAgentStatusChanged         EventType = "agent.status_changed"
	// EventAgentRevoked is published when an admin withdraws an agent's credential, carrying
	// map[string]string{"agentId": ...}. It replaces the offline EventAgentStatusChanged the
	// session teardown would otherwise publish: the agent is gone because someone decided so, and
	// consumers that treat a departing agent as an outage (the notifier's flap window) use this to
	// tell the two apart.
	EventAgentRevoked EventType = "agent.revoked"
	// EventNodeStatusChanged is published when a node's Swarm status (ready/down/disconnected
	// /unknown, from Docker's own NodeState) changes across an inventory snapshot — distinct from
	// EventAgentStatusChanged, which reports the agent WS connection / local Docker daemon health,
	// not Swarm's view of node reachability (notifications.md "node.unhealthy").
	EventNodeStatusChanged EventType = "node.status_changed"
	// EventAuditEvent announces an audit event that has already been persisted. Its payload is an
	// audit.StreamEvent — the non-secret projection — never the audit.Event itself: the browser
	// stream marshals the payload verbatim, and an Event carries PrevState (security.md §5.7).
	EventAuditEvent           EventType = "audit.event"
	EventLogsChunk            EventType = "logs.chunk"
	EventLogsEnd              EventType = "logs.end"
	EventImageCheckCompleted  EventType = "image.check_completed"
	EventDigestRefreshApplied EventType = "digest_refresh.applied"
	EventDigestRefreshFailed  EventType = "digest_refresh.failed"
	EventDigestRefreshSkipped EventType = "digest_refresh.skipped"
	EventRegistryAuthFailed   EventType = "registry.auth_failed"
	// EventImageCheckStale is published once by imagecheck.PublishStaleImageChecks at the end of
	// each scan run, carrying every image_checks row (as []imagecheck.StaleImage) with no
	// successful check within the configured staleness threshold (images.md §9.10.4) — batched
	// into one event rather than one per row so a large stale set cannot overflow a subscriber's
	// small, lossy channel buffer. Consumed by the notifier to emit one image_check.stale
	// notification per row.
	EventImageCheckStale EventType = "image_check.stale"

	// EventReleaseDetected is published at the end of a release pass, carrying every image
	// reference (as []imagecheck.ReleaseEvent) whose newest release is past the delivery
	// watermark for its kind — batched for the same reason EventImageCheckStale is. It says a
	// newer version exists and nothing more: adopting one is an IaC change, and Runhold never
	// makes it. The emitter deliberately does not advance the watermark; the notifier does, and
	// only once a notification has actually been delivered.
	EventReleaseDetected EventType = "release.detected"

	// EventNotificationUI is a notification whose route asked for no external delivery: the
	// browser shows it as a toast and nothing leaves the controller. Published by the notifier
	// rather than by whatever produced the underlying fact, because it exists only where routing
	// said `ui-only` — a notification nobody routed produces no toast either.
	EventNotificationUI EventType = "notification.ui"

	// EventJobRunStarted, EventJobRunCompleted, and EventJobRunSkipped are published by the
	// maintenance Runner (roadmap §16.4a) so the browser stream and command palette can react to
	// scheduled/manual job runs in real time.
	EventJobRunStarted   EventType = "job.run_started"
	EventJobRunCompleted EventType = "job.run_completed"
	EventJobRunSkipped   EventType = "job.run_skipped"

	// EventDockerEvent republishes a raw Docker daemon event forwarded by an agent
	// (roadmap §16.5). Distinct from EventInventoryUpdated, which only reports that current
	// state changed: this carries the individual transition the service timeline is built from.
	EventDockerEvent EventType = "docker.event"

	// EventNotificationDispatched is published once a notification-dispatch attempt has been
	// persisted to notification_dispatches (roadmap §16.5, the timeline's `notify` lane), so an
	// open service timeline can refetch and pick up the new row.
	EventNotificationDispatched EventType = "notification.dispatched"

	// EventTerminalSessionChanged is published when a terminal session starts, is attached,
	// is detached, or ends, so the Settings session list refreshes without polling. Its payload
	// carries the session, container, owner and state only — never terminal output, which
	// leaves the controller solely through an authenticated owner's terminal WebSocket.
	EventTerminalSessionChanged EventType = "terminal.session_changed"
)

// Event is a single published message on the bus.
type Event struct {
	Type    EventType `json:"type"`
	Payload any       `json:"payload,omitempty"`
}

// Subscription is a handle returned to a subscriber.
type Subscription struct {
	ch     chan Event
	bus    *Bus
	closed bool
	mu     sync.Mutex
}

// C returns the receive channel for this subscription.
func (sub *Subscription) C() <-chan Event {
	return sub.ch
}

// Unsubscribe removes this subscription from the bus.
func (sub *Subscription) Unsubscribe() {
	sub.mu.Lock()
	defer sub.mu.Unlock()

	if sub.closed {
		return
	}

	sub.closed = true
	sub.bus.remove(sub)
}

// Bus is a thread-safe in-process pub-sub broker.
type Bus struct {
	mu   sync.RWMutex
	subs []*Subscription
}

// New creates a Bus.
func New() *Bus {
	return &Bus{}
}

// Subscribe returns a new subscription that will receive events of the given types.
// Pass zero types to receive all events.
func (bus *Bus) Subscribe() *Subscription {
	sub := &Subscription{
		ch:  make(chan Event, subChanSize),
		bus: bus,
	}

	bus.mu.Lock()
	bus.subs = append(bus.subs, sub)
	bus.mu.Unlock()

	return sub
}

// SubscriberCount reports how many subscriptions are currently registered.
//
// It exists because "a subscriber is attached" is otherwise unobservable from outside the bus, and
// a publisher that runs before the intended subscriber has subscribed sends into the void. Tests
// that hand the bus to a handler which subscribes on its own goroutine wait on this instead of
// guessing a duration.
func (bus *Bus) SubscriberCount() int {
	bus.mu.RLock()
	defer bus.mu.RUnlock()

	return len(bus.subs)
}

// Publish sends an event to all subscribers. Slow subscribers whose channel
// is full are silently dropped (non-blocking send) and their subscription is
// left open — they miss events but are not forcibly closed here.
func (bus *Bus) Publish(evt Event) {
	bus.mu.RLock()
	subs := bus.subs
	bus.mu.RUnlock()

	for _, sub := range subs {
		select {
		case sub.ch <- evt:
		default:
			// subscriber is lagging; drop this event for them
		}
	}
}

// PublishBlocking behaves like Publish, except delivery to each subscriber blocks (up to
// perSubscriberTimeout) instead of dropping immediately when that subscriber's channel is full.
// Use it for an event a caller cannot afford to have silently discarded on ordinary transient
// backpressure — e.g. a burst of several same-shaped events published back to back by one caller,
// which Publish's instantaneous drop-on-full check cannot distinguish from a genuinely lagging
// subscriber.
//
// Every subscriber gets its own independent perSubscriberTimeout budget, not a budget shared
// across all of them: a single slow or wedged subscriber can therefore delay delivery to itself,
// but can never consume time that would otherwise have gone to the next subscriber in line and so
// cannot starve it. ctx is an outer, whole-call ceiling on top of that — once ctx is done, every
// remaining (and the current) subscriber attempt gives up immediately regardless of
// perSubscriberTimeout, which is how a caller bounds the total worst case across many subscribers.
//
// The returned bool reports whether every current subscriber received the event; false means at
// least one subscriber's timeout (or ctx) expired first and that subscriber was skipped rather
// than delivered to — the caller can log or otherwise surface that an event may not have reached
// every consumer, since PublishBlocking does not retry or otherwise make delivery unconditionally
// reliable on its own.
func (bus *Bus) PublishBlocking(
	ctx context.Context,
	evt Event,
	perSubscriberTimeout time.Duration,
) bool {
	return bus.PublishBlockingExcept(ctx, evt, perSubscriberTimeout, nil)
}

// PublishBlockingExcept is PublishBlocking with one subscription left out of both the delivery and
// the verdict.
//
// It exists for the publisher that is also a subscriber. Such a caller's own inbox is drained by
// the very loop that is publishing, so it cannot possibly accept the event right now: blocking on
// it burns the whole per-subscriber budget and then reports a delivery failure for an event every
// other subscriber received. Excluding it makes the answer mean what the caller needs it to mean —
// did this reach the consumers it was for — rather than "did I manage to send myself mail while
// standing at the mailbox".
func (bus *Bus) PublishBlockingExcept(
	ctx context.Context,
	evt Event,
	perSubscriberTimeout time.Duration,
	except *Subscription,
) bool {
	bus.mu.RLock()
	subs := bus.subs
	bus.mu.RUnlock()

	allDelivered := true

	for _, sub := range subs {
		if except != nil && sub == except {
			continue
		}

		sendCtx, cancel := context.WithTimeout(ctx, perSubscriberTimeout)

		select {
		case sub.ch <- evt:
		case <-sendCtx.Done():
			allDelivered = false
		}

		cancel()
	}

	return allDelivered
}

// remove drops target from bus.subs. It always allocates a fresh backing array rather than
// filtering in place (the common bus.subs[:0] idiom): Publish takes its own snapshot of the
// slice header under RLock and then ranges over it *without* holding the lock, so if remove
// reused bus.subs's backing array, that in-place compaction could overwrite entries a concurrent
// Publish is still reading — a real data race (caught by -race), not just a benign one. Building
// a new array here means the old one, and therefore any in-flight Publish's snapshot of it,
// stays immutable for as long as that snapshot is referenced.
func (bus *Bus) remove(target *Subscription) {
	bus.mu.Lock()
	defer bus.mu.Unlock()

	filtered := make([]*Subscription, 0, len(bus.subs))

	for _, sub := range bus.subs {
		if sub != target {
			filtered = append(filtered, sub)
		}
	}

	bus.subs = filtered
}
