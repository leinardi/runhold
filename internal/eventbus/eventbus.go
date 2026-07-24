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
	"sync"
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
	// EventNodeStatusChanged is published when a node's Swarm status (ready/down/disconnected
	// /unknown, from Docker's own NodeState) changes across an inventory snapshot — distinct from
	// EventAgentStatusChanged, which reports the agent WS connection / local Docker daemon health,
	// not Swarm's view of node reachability (notifications.md "node.unhealthy").
	EventNodeStatusChanged    EventType = "node.status_changed"
	EventAuditEvent           EventType = "audit.event"
	EventLogsChunk            EventType = "logs.chunk"
	EventLogsEnd              EventType = "logs.end"
	EventImageCheckCompleted  EventType = "image.check_completed"
	EventDigestRefreshApplied EventType = "digest_refresh.applied"
	EventDigestRefreshFailed  EventType = "digest_refresh.failed"
	EventDigestRefreshSkipped EventType = "digest_refresh.skipped"
	EventRegistryAuthFailed   EventType = "registry.auth_failed"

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
