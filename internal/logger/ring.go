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

package logger

import (
	"errors"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultRingBytes is how much of its own log output an agent keeps in memory for a browser to
	// read back: enough for the last few thousand lines, small enough to hold on any host.
	DefaultRingBytes = 1 << 20

	// MaxLineBytes caps one retained line. A single record can carry an arbitrarily long daemon
	// error; past this it is cut and marked, so one line cannot evict the rest of the ring.
	MaxLineBytes = 8 << 10

	// DefaultMaxSubscribers bounds how many live readers one ring feeds at once. Each is a browser
	// following the agent's logs, and each costs a buffered channel and a goroutine on the agent.
	DefaultMaxSubscribers = 4

	// subscriberBuffer is how many lines a subscriber may fall behind before it is dropped. A
	// reader that slow is ended rather than allowed to block the logger, which every goroutine in
	// the process writes through.
	subscriberBuffer = 256

	truncatedMarker = "…[truncated]"
)

// ErrTooManySubscribers is returned when a ring already feeds its maximum number of subscribers.
var ErrTooManySubscribers = errors.New("log ring: too many subscribers")

// Line is one retained log line. Seq increases by one per line written, so a reader can tell a
// gap from an eviction.
type Line struct {
	Seq  uint64
	TS   time.Time
	Text string
}

// Ring keeps the most recent log lines up to a byte budget and fans new lines out to subscribers.
// It is safe for concurrent use.
type Ring struct {
	// MaxSubscribers bounds the live subscribers; Subscribe beyond it fails with
	// ErrTooManySubscribers.
	MaxSubscribers int

	mu sync.Mutex
	// lines[head:] are the retained lines, oldest first. Evicting advances head, and the slice is
	// compacted once the evicted prefix is the larger half, so an append is amortized O(1).
	lines    []Line
	head     int
	bytes    int
	maxBytes int
	nextSeq  uint64
	subs     map[*Subscription]struct{}
	now      func() time.Time
}

// NewRing returns a ring that retains up to maxBytes of line text (DefaultRingBytes when maxBytes
// is not positive).
func NewRing(maxBytes int) *Ring {
	if maxBytes <= 0 {
		maxBytes = DefaultRingBytes
	}

	return &Ring{
		MaxSubscribers: DefaultMaxSubscribers,
		maxBytes:       maxBytes,
		nextSeq:        1,
		subs:           make(map[*Subscription]struct{}),
		now:            time.Now,
	}
}

// Subscription is one live reader of a ring. Lines arrives in order; it is closed when the
// subscription is canceled or dropped for falling behind, and Overflowed says which.
type Subscription struct {
	Lines <-chan Line

	ring       *Ring
	ch         chan Line
	overflowed bool
	closed     bool
}

// Append retains text as one line and delivers it to every subscriber. A subscriber whose buffer
// is full is dropped and its channel closed, rather than blocking the writer.
func (ring *Ring) Append(text string) {
	text = truncateLine(text)

	ring.mu.Lock()
	defer ring.mu.Unlock()

	line := Line{Seq: ring.nextSeq, TS: ring.now().UTC(), Text: text}
	ring.nextSeq++

	ring.lines = append(ring.lines, line)
	ring.bytes += len(text)

	// The newest line always stays, however large: MaxLineBytes keeps it below the budget.
	for ring.bytes > ring.maxBytes && ring.head < len(ring.lines)-1 {
		ring.bytes -= len(ring.lines[ring.head].Text)
		ring.lines[ring.head] = Line{}
		ring.head++
	}

	if ring.head > 0 && ring.head*2 >= len(ring.lines) {
		ring.lines = append([]Line(nil), ring.lines[ring.head:]...)
		ring.head = 0
	}

	for sub := range ring.subs {
		select {
		case sub.ch <- line:
		default:
			sub.overflowed = true
			ring.dropLocked(sub)
		}
	}
}

// Snapshot returns the last tail retained lines, or all of them when tail is not positive.
func (ring *Ring) Snapshot(tail int) []Line {
	ring.mu.Lock()
	defer ring.mu.Unlock()

	return ring.snapshotLocked(tail)
}

// Subscribe registers a live reader that receives every line appended from now on.
func (ring *Ring) Subscribe() (*Subscription, error) {
	ring.mu.Lock()
	defer ring.mu.Unlock()

	return ring.subscribeLocked()
}

// SnapshotAndSubscribe returns the last tail retained lines and a subscription that starts exactly
// after them. Both are taken under one lock, so no line written concurrently is lost between the
// snapshot and the subscription, or delivered by both.
func (ring *Ring) SnapshotAndSubscribe(tail int) ([]Line, *Subscription, error) {
	ring.mu.Lock()
	defer ring.mu.Unlock()

	sub, err := ring.subscribeLocked()
	if err != nil {
		return nil, nil, err
	}

	return ring.snapshotLocked(tail), sub, nil
}

// Cancel ends the subscription and closes its channel. It is safe to call more than once and after
// the subscription was dropped.
func (sub *Subscription) Cancel() {
	sub.ring.mu.Lock()
	defer sub.ring.mu.Unlock()

	sub.ring.dropLocked(sub)
}

// Overflowed reports whether the subscription was dropped for falling behind. Read it after Lines
// is closed.
func (sub *Subscription) Overflowed() bool {
	sub.ring.mu.Lock()
	defer sub.ring.mu.Unlock()

	return sub.overflowed
}

// subscriberCount is the number of live subscribers.
func (ring *Ring) subscriberCount() int {
	ring.mu.Lock()
	defer ring.mu.Unlock()

	return len(ring.subs)
}

func (ring *Ring) subscribeLocked() (*Subscription, error) {
	if len(ring.subs) >= ring.MaxSubscribers {
		return nil, ErrTooManySubscribers
	}

	ch := make(chan Line, subscriberBuffer)
	sub := &Subscription{Lines: ch, ring: ring, ch: ch}
	ring.subs[sub] = struct{}{}

	return sub, nil
}

func (ring *Ring) dropLocked(sub *Subscription) {
	if sub.closed {
		return
	}

	sub.closed = true
	delete(ring.subs, sub)
	close(sub.ch)
}

func (ring *Ring) snapshotLocked(tail int) []Line {
	retained := ring.lines[ring.head:]

	start := 0
	if tail > 0 && tail < len(retained) {
		start = len(retained) - tail
	}

	return append([]Line(nil), retained[start:]...)
}

// truncateLine cuts text to MaxLineBytes on a rune boundary and marks the cut.
func truncateLine(text string) string {
	if len(text) <= MaxLineBytes {
		return text
	}

	cut := MaxLineBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}

	return text[:cut] + truncatedMarker
}
