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

package eventbus_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/eventbus"
)

func TestBus_FanOut(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub1 := bus.Subscribe()
	sub2 := bus.Subscribe()

	evt := eventbus.Event{Type: eventbus.EventInventoryUpdated, Payload: "hello"}
	bus.Publish(evt)

	for _, sub := range []*eventbus.Subscription{sub1, sub2} {
		select {
		case got := <-sub.C():
			if got.Type != eventbus.EventInventoryUpdated {
				t.Errorf("type: got %q, want %q", got.Type, eventbus.EventInventoryUpdated)
			}
		case <-time.After(time.Second):
			t.Error("timeout waiting for event")
		}
	}

	sub1.Unsubscribe()
	sub2.Unsubscribe()
}

func TestBus_Unsubscribe_StopsDelivery(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()
	sub.Unsubscribe()

	bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})

	select {
	case <-sub.C():
		t.Error("received event after unsubscribe")
	case <-time.After(50 * time.Millisecond):
		// expected
	}
}

func TestBus_SlowSubscriberDropsEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()

	// Flood the bus with more events than the channel buffer.
	for range 200 {
		bus.Publish(eventbus.Event{Type: eventbus.EventLogsChunk})
	}

	// The subscription should still be alive (not forcibly closed).
	// Drain whatever arrived without blocking.
	drained := 0

	for {
		select {
		case <-sub.C():
			drained++
		default:
			goto done
		}
	}

done:
	if drained == 0 {
		t.Error("expected some events to be delivered even when subscriber is slow")
	}

	sub.Unsubscribe()
}

func TestBus_UnsubscribeIdempotent(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()

	sub.Unsubscribe()
	sub.Unsubscribe() // second call must not panic
}

// TestBus_PublishRacesUnsubscribe guards against remove() compacting bus.subs's backing array
// in place while a concurrent Publish (which only holds the RLock long enough to snapshot the
// slice header, not to iterate it) still references that same array — run with -race, which
// reliably flags the unsynchronized read/write pair when remove mutates in place.
func TestBus_PublishRacesUnsubscribe(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()

	const subCount = 50

	subs := make([]*eventbus.Subscription, subCount)
	for i := range subs {
		subs[i] = bus.Subscribe()
	}

	var wg sync.WaitGroup

	wg.Add(2)

	stop := make(chan struct{})

	go func() {
		defer wg.Done()

		for {
			select {
			case <-stop:
				return
			default:
				bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})
			}
		}
	}()

	go func() {
		defer wg.Done()
		defer close(stop)

		for _, sub := range subs {
			sub.Unsubscribe()
			// Drain concurrently-delivered events so the publisher goroutine above never blocks
			// on a full channel while this goroutine is mid-unsubscribe.
			select {
			case <-sub.C():
			default:
			}
		}
	}()

	wg.Wait()
}

// TestBus_PublishBlocking_WaitsForSpaceInsteadOfDropping locks in that PublishBlocking, unlike
// Publish, does not discard an event just because a subscriber's buffer happens to be full at the
// instant of the call — it waits for room and still delivers once space frees up.
func TestBus_PublishBlocking_WaitsForSpaceInsteadOfDropping(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()

	// Fill the subscriber's buffer completely. Publish is non-blocking and drops once full, so
	// this deterministically reaches "no room" without depending on the exact buffer size.
	for range 100 {
		bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})
	}

	blockingDone := make(chan struct{})

	go func() {
		defer close(blockingDone)

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		bus.PublishBlocking(ctx, eventbus.Event{Type: eventbus.EventLogsEnd}, 2*time.Second)
	}()

	// PublishBlocking must not return immediately: the buffer starts out full.
	select {
	case <-blockingDone:
		t.Fatal("PublishBlocking returned immediately even though the subscriber buffer was full")
	case <-time.After(20 * time.Millisecond):
	}

	var sawMarker atomic.Bool

	drainerDone := make(chan struct{})

	go func() {
		defer close(drainerDone)

		for {
			select {
			case evt := <-sub.C():
				if evt.Type == eventbus.EventLogsEnd {
					sawMarker.Store(true)
				}
			case <-blockingDone:
				for {
					select {
					case evt := <-sub.C():
						if evt.Type == eventbus.EventLogsEnd {
							sawMarker.Store(true)
						}
					default:
						return
					}
				}
			}
		}
	}()

	select {
	case <-drainerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out draining the subscriber's channel")
	}

	if !sawMarker.Load() {
		t.Error(
			"expected PublishBlocking's event to be delivered once buffer space freed up, not dropped",
		)
	}

	sub.Unsubscribe()
}

// TestBus_PublishBlocking_GivesUpAtContextDeadline locks in that PublishBlocking does not block a
// caller forever: once ctx is done, it returns even if the subscriber never drains.
func TestBus_PublishBlocking_GivesUpAtContextDeadline(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()
	t.Cleanup(sub.Unsubscribe)

	// Fill the buffer and never drain it, so the subscriber can never accept another send.
	for range 100 {
		bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})
	}

	const deadline = 20 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()

	start := time.Now()

	delivered := bus.PublishBlocking(ctx, eventbus.Event{Type: eventbus.EventLogsEnd}, time.Minute)

	elapsed := time.Since(start)

	if elapsed > time.Second {
		t.Errorf(
			"PublishBlocking took %s to return against an undrained subscriber, want it to give up promptly at the %s context deadline",
			elapsed,
			deadline,
		)
	}

	if delivered {
		t.Error("delivered = true, want false: the subscriber never drained")
	}
}

// TestBus_PublishBlocking_GivesUpAtPerSubscriberTimeout mirrors the context-deadline test but
// exercises perSubscriberTimeout specifically, with ctx generous enough that only
// perSubscriberTimeout can be what causes PublishBlocking to give up promptly.
func TestBus_PublishBlocking_GivesUpAtPerSubscriberTimeout(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	sub := bus.Subscribe()
	t.Cleanup(sub.Unsubscribe)

	for range 100 {
		bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	const perSubscriberTimeout = 20 * time.Millisecond

	start := time.Now()

	delivered := bus.PublishBlocking(
		ctx,
		eventbus.Event{Type: eventbus.EventLogsEnd},
		perSubscriberTimeout,
	)

	elapsed := time.Since(start)

	if elapsed > time.Second {
		t.Errorf(
			"PublishBlocking took %s to return against an undrained subscriber, want it to give up promptly at the %s per-subscriber timeout",
			elapsed,
			perSubscriberTimeout,
		)
	}

	if delivered {
		t.Error("delivered = true, want false: the subscriber never drained")
	}
}

// TestBus_PublishBlocking_OneStuckSubscriberDoesNotStarveAnother locks in the fix for shared-budget
// starvation: an earlier subscriber that never drains must not consume time that the next
// subscriber in line needs — each gets its own perSubscriberTimeout, so a second, healthy
// subscriber still receives the event well within that same per-subscriber budget, not only after
// (or never, if a shared budget had already been exhausted by) the first subscriber's timeout.
func TestBus_PublishBlocking_OneStuckSubscriberDoesNotStarveAnother(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()

	stuckSub := bus.Subscribe()
	t.Cleanup(stuckSub.Unsubscribe)

	healthySub := bus.Subscribe()
	t.Cleanup(healthySub.Unsubscribe)

	// Fill the buffer for both subscribers, but only healthySub will be drained below.
	for range 100 {
		bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})
	}

	// Drain healthySub concurrently so its send can succeed almost immediately once attempted;
	// stuckSub is deliberately never drained.
	drainDone := make(chan struct{})

	go func() {
		defer close(drainDone)

		for {
			select {
			case evt, ok := <-healthySub.C():
				if !ok {
					return
				}

				if evt.Type == eventbus.EventLogsEnd {
					return
				}
			case <-time.After(3 * time.Second):
				return
			}
		}
	}()

	const perSubscriberTimeout = 500 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()

	bus.PublishBlocking(ctx, eventbus.Event{Type: eventbus.EventLogsEnd}, perSubscriberTimeout)

	elapsed := time.Since(start)

	select {
	case <-drainDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the healthy subscriber to receive the event")
	}

	// Two subscribers, each with its own perSubscriberTimeout budget: the stuck one consumes
	// its full budget, the healthy one succeeds almost immediately. Total time should land near
	// one budget's worth, not comfortably below two — proving the healthy subscriber was not
	// starved of its own independent window by the stuck one.
	if elapsed < perSubscriberTimeout {
		t.Errorf(
			"elapsed = %s, want at least perSubscriberTimeout (%s): the stuck subscriber should have consumed its own full budget",
			elapsed,
			perSubscriberTimeout,
		)
	}

	if elapsed > 2*perSubscriberTimeout {
		t.Errorf(
			"elapsed = %s, want under 2x perSubscriberTimeout (%s): the healthy subscriber should not need anywhere near a second full budget",
			elapsed,
			2*perSubscriberTimeout,
		)
	}
}

// exclusionTimeout is the per-subscriber budget the two PublishBlockingExcept tests below share:
// long enough that "gave up at the timeout" and "never blocked at all" are unambiguously far
// apart on a loaded machine.
const exclusionTimeout = 500 * time.Millisecond

// saturatedPublisherBus builds the shape PublishBlockingExcept exists for: a subscription that is
// full and will never be drained during the publish (standing in for the publisher's own inbox,
// which is drained by the very loop doing the publishing) alongside a peer that is drained
// continuously. It returns that saturated subscription and a channel carrying every
// EventNotificationUI the peer receives.
func saturatedPublisherBus(
	t *testing.T,
) (*eventbus.Bus, *eventbus.Subscription, <-chan eventbus.Event) {
	t.Helper()

	bus := eventbus.New()

	self := bus.Subscribe()
	t.Cleanup(self.Unsubscribe)

	peer := bus.Subscribe()
	t.Cleanup(peer.Unsubscribe)

	// Saturate both inboxes. Only the peer is drained from here on.
	for range 100 {
		bus.Publish(eventbus.Event{Type: eventbus.EventAuditEvent})
	}

	done := make(chan struct{})

	t.Cleanup(func() { close(done) })

	received := make(chan eventbus.Event, 8)

	go func() {
		for {
			select {
			case evt := <-peer.C():
				if evt.Type == eventbus.EventNotificationUI {
					select {
					case received <- evt:
					default:
					}
				}
			case <-done:
				return
			}
		}
	}()

	return bus, self, received
}

// TestBus_PublishBlockingExcept_SkipsTheExcludedSubscriber is the exclusion itself: the saturated
// subscription passed as except is neither blocked on nor counted against the verdict, so the
// publish returns true promptly and the drained peer still gets the event.
func TestBus_PublishBlockingExcept_SkipsTheExcludedSubscriber(t *testing.T) {
	t.Parallel()

	bus, self, received := saturatedPublisherBus(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()

	delivered := bus.PublishBlockingExcept(
		ctx,
		eventbus.Event{Type: eventbus.EventNotificationUI},
		exclusionTimeout,
		self,
	)

	elapsed := time.Since(start)

	if !delivered {
		t.Error(
			"delivered = false, want true: the only subscriber that could not accept the event was the excluded one",
		)
	}

	if elapsed >= exclusionTimeout {
		t.Errorf(
			"elapsed = %s, want well under perSubscriberTimeout (%s): the excluded subscriber must not be blocked on at all",
			elapsed,
			exclusionTimeout,
		)
	}

	select {
	case <-received:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the drained peer to receive the event")
	}
}

// TestBus_PublishBlockingExcept_WithoutTheExclusionReportsFailure is the counter-example that gives
// the test above its teeth: the identical publish with except=nil blocks on the saturated
// subscription for its whole budget and then reports a failure — for an event every other
// subscriber accepted. Without the exclusion, a publisher subscribed to its own bus could never
// see a successful delivery.
func TestBus_PublishBlockingExcept_WithoutTheExclusionReportsFailure(t *testing.T) {
	t.Parallel()

	bus, _, received := saturatedPublisherBus(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()

	delivered := bus.PublishBlockingExcept(
		ctx,
		eventbus.Event{Type: eventbus.EventNotificationUI},
		exclusionTimeout,
		nil,
	)

	elapsed := time.Since(start)

	if delivered {
		t.Error(
			"delivered = true, want false: the saturated subscriber was included and never drained",
		)
	}

	if elapsed < exclusionTimeout {
		t.Errorf(
			"elapsed = %s, want at least perSubscriberTimeout (%s): the included subscriber should have consumed its full budget",
			elapsed,
			exclusionTimeout,
		)
	}

	select {
	case <-received:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the drained peer to receive the event")
	}
}
