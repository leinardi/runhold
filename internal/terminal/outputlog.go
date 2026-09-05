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
	"errors"
	"sync"
)

// outputLogSize is how much of a session's recent output is kept for replay on re-attach. It is a
// deliberate compromise: enough that a full-screen program's last frame usually survives a
// reconnect, small enough that the controller-wide worst case (terminal.max_sessions × this) is a
// bounded amount of memory rather than an unbounded one.
//
// The log is memory-only. It is never persisted, logged, audited, exported, served over REST, or
// published on the event bus — it holds PTY contents, which leave the controller only through an
// authenticated owner's terminal WebSocket.
const outputLogSize = 256 * 1024

// ErrOverrun is returned by outputLog.ReadFrom when the requested offset has already been
// overwritten. It means the reader fell far enough behind that the bytes it asked for are gone, so
// there is no honest way to continue its stream — the session ends rather than serving output with
// an unannounced hole in it.
var ErrOverrun = errors.New("terminal output log overrun")

// outputLog is a fixed-size ring of a session's recent output, addressed by monotonic byte offsets
// into the session's whole output stream rather than by position in the ring. Offsets never rewind,
// so an attachment's cursor stays meaningful across wraps and a control event can be recorded at
// the exact offset it happened at.
//
// One writer (the session actor) and any number of readers (attachments), so the mutex covers
// short copies only. Each reader keeps its own cursor; the log keeps none.
type outputLog struct {
	mu  sync.Mutex
	buf []byte
	// start is the offset of the oldest byte still in the ring, end the offset one past the
	// newest. end-start never exceeds len(buf).
	start uint64
	end   uint64
	// truncated records whether anything has ever been dropped, so an attachment can tell the
	// browser that earlier output is missing rather than letting it read a clean-looking replay
	// that silently begins mid-stream.
	truncated bool
}

// newOutputLog returns an empty log.
func newOutputLog() *outputLog {
	return &outputLog{buf: make([]byte, outputLogSize)}
}

// Append adds data to the log, dropping the oldest bytes to make room. Offsets advance by the full
// length of data even when only its tail is retained: they index the session's output stream, not
// the ring, and a reader that asks for a dropped offset must get ErrOverrun rather than the wrong
// bytes.
func (log *outputLog) Append(data []byte) {
	if len(data) == 0 {
		return
	}

	log.mu.Lock()
	defer log.mu.Unlock()

	kept := data
	if len(kept) > len(log.buf) {
		kept = kept[len(kept)-len(log.buf):]
	}

	log.end += uint64(len(data))

	writeAt := log.end - uint64(len(kept))
	//nolint:gosec // the modulus is by definition below len(log.buf), which is an int
	idx := int(writeAt % uint64(len(log.buf)))

	copied := copy(log.buf[idx:], kept)
	if copied < len(kept) {
		copy(log.buf, kept[copied:])
	}

	if log.end-log.start > uint64(len(log.buf)) {
		log.start = log.end - uint64(len(log.buf))
		log.truncated = true
	}
}

// ReadFrom returns everything from off to the current end, and the offset the caller should ask
// for next. It returns ErrOverrun when off is older than the oldest retained byte.
//
// An offset at or beyond end yields no data and off unchanged — the reader is caught up. That also
// covers an off past end, which can only be a caller bug; returning nothing is safer than
// computing a length from an underflowed subtraction.
func (log *outputLog) ReadFrom(off uint64) (data []byte, next uint64, err error) {
	log.mu.Lock()
	defer log.mu.Unlock()

	if off < log.start {
		return nil, 0, ErrOverrun
	}

	if off >= log.end {
		return nil, off, nil
	}

	out := make([]byte, log.end-off)
	//nolint:gosec // the modulus is by definition below len(log.buf), which is an int
	idx := int(off % uint64(len(log.buf)))

	copied := copy(out, log.buf[idx:])
	if copied < len(out) {
		copy(out[copied:], log.buf[:len(out)-copied])
	}

	return out, log.end, nil
}

// Bounds returns the oldest retained offset and the offset one past the newest. The actor uses
// start to detect a reader that has fallen behind the ring (D3 slow-client rule) and end to record
// the offset a control event happened at.
func (log *outputLog) Bounds() (start, end uint64) {
	log.mu.Lock()
	defer log.mu.Unlock()

	return log.start, log.end
}

// Truncated reports whether any output has been dropped over the session's life.
func (log *outputLog) Truncated() bool {
	log.mu.Lock()
	defer log.mu.Unlock()

	return log.truncated
}
