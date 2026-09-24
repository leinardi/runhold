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
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// TestRedactedOutputReachesStdoutAndRing: the credential in a daemon error is scrubbed once, at the
// writer every handler shares, so neither the process output nor a browser reading the ring back
// ever sees it — in any format.
func TestRedactedOutputReachesStdoutAndRing(t *testing.T) {
	for _, format := range []string{"text", "json", "plain"} {
		t.Run(format, func(t *testing.T) {
			var stdout bytes.Buffer

			ring := NewRing(0)
			log := slog.New(newHandler(format, "info", false, newRedactWriter(&stdout, ring)))

			log.Error(
				"docker ping failed",
				slog.String("err", `Get "tcp://user:hunter2@host:2376/_ping": refused`),
			)

			if strings.Contains(stdout.String(), "hunter2") {
				t.Errorf("stdout carries the password: %s", stdout.String())
			}

			if !strings.Contains(stdout.String(), "tcp://***@host:2376") {
				t.Errorf("stdout lost the redacted URL: %s", stdout.String())
			}

			lines := ring.Snapshot(0)
			if len(lines) != 1 {
				t.Fatalf("ring holds %d lines, want 1", len(lines))
			}

			if strings.Contains(lines[0].Text, "hunter2") ||
				!strings.Contains(lines[0].Text, "tcp://***@host:2376") {
				t.Errorf("ring line = %q, want the URL redacted", lines[0].Text)
			}

			if strings.HasSuffix(lines[0].Text, "\n") {
				t.Error("ring line kept its trailing newline")
			}
		})
	}
}

func TestRingEvictsOldestPastItsBudget(t *testing.T) {
	ring := NewRing(100)

	for i := range 30 {
		ring.Append(fmt.Sprintf("line %02d", i)) // 7 bytes each
	}

	lines := ring.Snapshot(0)

	total := 0
	for _, line := range lines {
		total += len(line.Text)
	}

	if total > 100 {
		t.Errorf("ring retains %d bytes, want at most 100", total)
	}

	if lines[len(lines)-1].Text != "line 29" {
		t.Errorf("newest line = %q, want line 29", lines[len(lines)-1].Text)
	}

	for i := 1; i < len(lines); i++ {
		if lines[i].Seq != lines[i-1].Seq+1 {
			t.Fatal("retained lines are not a contiguous run of sequence numbers")
		}
	}

	if tail := ring.Snapshot(3); len(tail) != 3 || tail[2].Text != "line 29" {
		t.Errorf("Snapshot(3) = %+v, want the last three lines", tail)
	}
}

func TestRingCapsALongLine(t *testing.T) {
	ring := NewRing(0)
	ring.Append(strings.Repeat("é", MaxLineBytes))

	text := ring.Snapshot(0)[0].Text
	if !strings.HasSuffix(text, truncatedMarker) {
		t.Fatalf("a long line was not marked as truncated")
	}

	kept := strings.TrimSuffix(text, truncatedMarker)
	if len(kept) > MaxLineBytes {
		t.Errorf("kept %d bytes of the line, want at most %d", len(kept), MaxLineBytes)
	}

	if !strings.HasPrefix(kept, "é") || strings.ContainsRune(kept, '�') {
		t.Error("the cut split a rune")
	}
}

// TestSnapshotAndSubscribeLosesAndRepeatsNothing: lines written while a reader joins land either in
// its snapshot or on its channel — exactly once, in order.
func TestSnapshotAndSubscribeLosesAndRepeatsNothing(t *testing.T) {
	ring := NewRing(0)

	const (
		total = 2000
		// joinAt is how many lines are written before the reader joins; the writer still has credit
		// left at that point, so it keeps appending while the snapshot is taken.
		joinAt = subscriberBuffer / 2
	)

	// credits bounds how far the writer may run ahead of the reader. Unbounded, a reader descheduled
	// under load falls subscriberBuffer lines behind and is dropped by design — which is not what
	// this test is about, and would read as lines lost.
	credits := make(chan struct{}, subscriberBuffer)
	for range subscriberBuffer {
		credits <- struct{}{}
	}

	stop := make(chan struct{})
	defer close(stop)

	joined := make(chan struct{})

	var writers sync.WaitGroup

	writers.Go(func() {
		for i := range total {
			select {
			case <-credits:
			case <-stop:
				return
			}

			ring.Append(fmt.Sprintf("line %d", i))

			if i+1 == joinAt {
				close(joined)
			}
		}
	})

	<-joined

	snapshot, sub, err := ring.SnapshotAndSubscribe(0)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer sub.Cancel()

	seen := make([]uint64, 0, total)
	for _, line := range snapshot {
		seen = append(seen, line.Seq)

		credits <- struct{}{}
	}

	written := make(chan struct{})

	go func() {
		writers.Wait()
		close(written)
	}()

	for len(seen) < total {
		select {
		case line, ok := <-sub.Lines:
			if !ok {
				t.Fatalf("subscription closed after %d of %d lines (overflowed: %t)",
					len(seen), total, sub.Overflowed())
			}

			seen = append(seen, line.Seq)

			credits <- struct{}{}
		case <-written:
			// Drain what is already buffered once writing has stopped.
			for len(sub.Lines) > 0 {
				seen = append(seen, (<-sub.Lines).Seq)
			}

			if len(seen) < total {
				t.Fatalf("saw %d of %d lines", len(seen), total)
			}
		}
	}

	for i, seq := range seen {
		if seq != uint64(i+1) {
			t.Fatalf("line %d has seq %d, want %d: a line was lost or repeated", i, seq, i+1)
		}
	}
}

func TestSlowSubscriberIsDroppedNotWaitedFor(t *testing.T) {
	ring := NewRing(0)

	sub, err := ring.Subscribe()
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	for i := range subscriberBuffer + 1 {
		ring.Append(fmt.Sprintf("line %d", i))
	}

	received := 0
	for range sub.Lines {
		received++
	}

	if received != subscriberBuffer {
		t.Errorf("received %d lines before the drop, want %d", received, subscriberBuffer)
	}

	if !sub.Overflowed() {
		t.Error("the drop was not reported as an overflow")
	}

	if ring.subscriberCount() != 0 {
		t.Error("the dropped subscriber still counts against the cap")
	}
}

func TestRingLimitsSubscribersAndReleasesOnCancel(t *testing.T) {
	ring := NewRing(0)

	subs := make([]*Subscription, 0, DefaultMaxSubscribers)

	for range DefaultMaxSubscribers {
		sub, err := ring.Subscribe()
		if err != nil {
			t.Fatalf("subscribe within the cap: %v", err)
		}

		subs = append(subs, sub)
	}

	_, _, err := ring.SnapshotAndSubscribe(10)
	if !errors.Is(err, ErrTooManySubscribers) {
		t.Fatalf("subscribe past the cap = %v, want ErrTooManySubscribers", err)
	}

	subs[0].Cancel()
	subs[0].Cancel() // idempotent

	if _, ok := <-subs[0].Lines; ok {
		t.Error("a canceled subscription's channel is still open")
	}

	if subs[0].Overflowed() {
		t.Error("a canceled subscription was reported as an overflow")
	}

	sub, err := ring.Subscribe()
	if err != nil {
		t.Fatalf("subscribe after a cancel freed a slot: %v", err)
	}

	sub.Cancel()
}
