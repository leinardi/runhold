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
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestOutputLog_EmptyRead(t *testing.T) {
	t.Parallel()

	log := newOutputLog()

	data, next, err := log.ReadFrom(0)
	if err != nil {
		t.Fatalf("ReadFrom(0) on an empty log: %v", err)
	}

	if len(data) != 0 {
		t.Errorf("data = %q, want empty", data)
	}

	if next != 0 {
		t.Errorf("next = %d, want 0", next)
	}

	if log.Truncated() {
		t.Error("an empty log reports truncation")
	}
}

func TestOutputLog_AppendAndReadByOffset(t *testing.T) {
	t.Parallel()

	log := newOutputLog()
	log.Append([]byte("hello "))
	log.Append([]byte("world"))

	data, next, err := log.ReadFrom(0)
	if err != nil {
		t.Fatalf("ReadFrom(0): %v", err)
	}

	if string(data) != "hello world" {
		t.Errorf("data = %q, want %q", data, "hello world")
	}

	if next != 11 {
		t.Errorf("next = %d, want 11", next)
	}

	// Reading from the returned cursor yields nothing until more output arrives.
	rest, alsoNext, err := log.ReadFrom(next)
	if err != nil {
		t.Fatalf("ReadFrom(next): %v", err)
	}

	if len(rest) != 0 || alsoNext != next {
		t.Errorf("ReadFrom(next) = (%q, %d), want (empty, %d)", rest, alsoNext, next)
	}

	// A mid-stream offset returns only what follows it.
	tail, _, err := log.ReadFrom(6)
	if err != nil {
		t.Fatalf("ReadFrom(6): %v", err)
	}

	if string(tail) != "world" {
		t.Errorf("tail = %q, want %q", tail, "world")
	}
}

// TestOutputLog_WrapKeepsNewestAndOverruns is the ring's whole contract: once more than
// outputLogSize bytes have gone through, the oldest are gone, the newest are intact, and an offset
// pointing into the discarded region is an error rather than the wrong bytes.
func TestOutputLog_WrapKeepsNewestAndOverruns(t *testing.T) {
	t.Parallel()

	log := newOutputLog()

	const chunk = 4096

	filler := bytes.Repeat([]byte("a"), chunk)
	for written := 0; written < outputLogSize; written += chunk {
		log.Append(filler)
	}

	if log.Truncated() {
		t.Error("log reports truncation before anything was dropped")
	}

	tailMarker := []byte("TAIL-MARKER")
	log.Append(tailMarker)

	if !log.Truncated() {
		t.Error("log does not report truncation after wrapping")
	}

	start, end := log.Bounds()
	if end != uint64(outputLogSize)+uint64(len(tailMarker)) {
		t.Errorf("end = %d, want %d", end, outputLogSize+len(tailMarker))
	}

	if end-start != outputLogSize {
		t.Errorf("retained %d bytes, want %d", end-start, outputLogSize)
	}

	_, _, err := log.ReadFrom(0)
	if !errors.Is(err, ErrOverrun) {
		t.Errorf("ReadFrom(0) after wrap = %v, want ErrOverrun", err)
	}

	data, next, err := log.ReadFrom(start)
	if err != nil {
		t.Fatalf("ReadFrom(start): %v", err)
	}

	if next != end {
		t.Errorf("next = %d, want %d", next, end)
	}

	if len(data) != outputLogSize {
		t.Fatalf("read %d bytes, want %d", len(data), outputLogSize)
	}

	if !bytes.HasSuffix(data, tailMarker) {
		t.Error("the newest bytes are not at the end of the replay")
	}
}

// TestOutputLog_OversizeAppendKeepsTail covers a single write larger than the whole ring: only its
// tail can be kept, and the offsets must still advance by the full write so a reader's cursor
// stays aligned with the session's byte stream.
func TestOutputLog_OversizeAppendKeepsTail(t *testing.T) {
	t.Parallel()

	log := newOutputLog()
	log.Append([]byte("earlier"))

	oversize := append(
		bytes.Repeat([]byte("x"), outputLogSize),
		[]byte("LAST")...,
	)
	log.Append(oversize)

	start, end := log.Bounds()

	wantEnd := uint64(len("earlier")) + uint64(len(oversize))
	if end != wantEnd {
		t.Errorf("end = %d, want %d", end, wantEnd)
	}

	if end-start != outputLogSize {
		t.Errorf("retained %d bytes, want %d", end-start, outputLogSize)
	}

	data, _, err := log.ReadFrom(start)
	if err != nil {
		t.Fatalf("ReadFrom(start): %v", err)
	}

	if !bytes.HasSuffix(data, []byte("LAST")) {
		t.Error("the tail of an oversize append was not kept")
	}

	if bytes.Contains(data, []byte("earlier")) {
		t.Error("output older than the retained window survived an oversize append")
	}
}

func TestOutputLog_EmptyAppendIsNoop(t *testing.T) {
	t.Parallel()

	log := newOutputLog()
	log.Append(nil)
	log.Append([]byte{})

	_, end := log.Bounds()
	if end != 0 {
		t.Errorf("end = %d after empty appends, want 0", end)
	}
}

// TestOutputLog_ConcurrentAppendAndRead is the -race case for the one writer / many readers split.
// Readers accept ErrOverrun (they are meant to fall behind here); what they must never do is read
// a torn or out-of-range slice.
func TestOutputLog_ConcurrentAppendAndRead(t *testing.T) {
	t.Parallel()

	log := newOutputLog()

	const (
		writes  = 500
		readers = 4
	)

	stop := make(chan struct{})

	var wg sync.WaitGroup

	for range readers {
		wg.Go(func() {
			cursor := uint64(0)

			for {
				select {
				case <-stop:
					return
				default:
				}

				data, next, err := log.ReadFrom(cursor)
				if errors.Is(err, ErrOverrun) {
					start, _ := log.Bounds()
					cursor = start

					continue
				}

				if err != nil {
					t.Errorf("ReadFrom: %v", err)

					return
				}

				if strings.Contains(string(data), "\x00") {
					t.Error("read returned unwritten bytes")

					return
				}

				cursor = next
			}
		})
	}

	payload := bytes.Repeat([]byte("z"), 8192)
	for range writes {
		log.Append(payload)
	}

	close(stop)
	wg.Wait()
}
