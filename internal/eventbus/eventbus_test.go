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
	"sync"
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
