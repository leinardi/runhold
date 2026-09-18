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

package logstream_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const agentLogsWait = 3 * time.Second

// frameRecorder is a SendFn that keeps every frame it is given. gate, when set, blocks each chunk
// send until it is closed — a controller that is not reading.
type frameRecorder struct {
	mu     sync.Mutex
	chunks []wire.LogsChunkPayload
	ends   []wire.LogsEndPayload
	gate   chan struct{}
}

func (rec *frameRecorder) send(msgType wire.MessageType, payload any) error {
	if msgType == wire.TypeLogsChunk && rec.gate != nil {
		<-rec.gate
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()

	switch frame := payload.(type) {
	case wire.LogsChunkPayload:
		rec.chunks = append(rec.chunks, frame)
	case wire.LogsEndPayload:
		rec.ends = append(rec.ends, frame)
	}

	return nil
}

func (rec *frameRecorder) lines() []string {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	var out []string

	for _, chunk := range rec.chunks {
		for _, line := range chunk.Lines {
			out = append(out, line.Line)
		}
	}

	return out
}

func (rec *frameRecorder) end(t *testing.T) wire.LogsEndPayload {
	t.Helper()

	testsync.WaitFor(t, agentLogsWait, "the stream to end", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()

		return len(rec.ends) > 0
	})

	rec.mu.Lock()
	defer rec.mu.Unlock()

	if len(rec.ends) != 1 {
		t.Fatalf("stream ended %d times, want once", len(rec.ends))
	}

	return rec.ends[0]
}

func ringWith(lines ...string) *logger.Ring {
	ring := logger.NewRing(0)
	for _, line := range lines {
		ring.Append(line)
	}

	return ring
}

// requireFreeSubscriberSlots proves every subscription a stream held was released: the ring takes
// its full complement of new subscribers again.
func requireFreeSubscriberSlots(t *testing.T, ring *logger.Ring) {
	t.Helper()

	testsync.WaitFor(t, agentLogsWait, "the ring's subscriber slots to be released", func() bool {
		subs := make([]*logger.Subscription, 0, ring.MaxSubscribers)
		defer func() {
			for _, sub := range subs {
				sub.Cancel()
			}
		}()

		for range ring.MaxSubscribers {
			sub, err := ring.Subscribe()
			if err != nil {
				return false
			}

			subs = append(subs, sub)
		}

		return true
	})
}

func TestStartAgentLogs_SnapshotThenEOF(t *testing.T) {
	t.Parallel()

	ring := ringWith("one", "two", "three")
	rec := &frameRecorder{}

	logstream.New(nil).StartAgentLogs(context.Background(), "s1", ring, 2, false, rec.send)

	if end := rec.end(t); end.Reason != "eof" {
		t.Errorf("end reason = %q, want eof", end.Reason)
	}

	if got := rec.lines(); strings.Join(got, ",") != "two,three" {
		t.Errorf("lines = %v, want the last two", got)
	}
}

func TestStartAgentLogs_FollowsUntilStoppedAndReleases(t *testing.T) {
	t.Parallel()

	ring := ringWith("before")
	rec := &frameRecorder{}
	mgr := logstream.New(nil)

	mgr.StartAgentLogs(context.Background(), "s1", ring, 0, true, rec.send)

	testsync.WaitFor(t, agentLogsWait, "the snapshot", func() bool { return len(rec.lines()) == 1 })

	ring.Append("after")

	testsync.WaitFor(
		t,
		agentLogsWait,
		"the followed line",
		func() bool { return len(rec.lines()) == 2 },
	)

	mgr.Stop("s1")

	if end := rec.end(t); end.Reason != "stopped" {
		t.Errorf("end reason = %q, want stopped", end.Reason)
	}

	requireFreeSubscriberSlots(t, ring)
}

func TestStartAgentLogs_StopAllEndsEveryStreamOnDisconnect(t *testing.T) {
	t.Parallel()

	ring := ringWith("line")
	mgr := logstream.New(nil)
	first, second := &frameRecorder{}, &frameRecorder{}

	mgr.StartAgentLogs(context.Background(), "s1", ring, 0, true, first.send)
	mgr.StartAgentLogs(context.Background(), "s2", ring, 0, true, second.send)

	mgr.StopAll()

	for _, rec := range []*frameRecorder{first, second} {
		if end := rec.end(t); end.Reason != "stopped" {
			t.Errorf("end reason = %q, want stopped", end.Reason)
		}
	}

	requireFreeSubscriberSlots(t, ring)
}

// A controller that stops reading must not block the agent's logger: the reader is dropped and the
// stream ends saying why.
func TestStartAgentLogs_SlowReaderEndsWithOverflow(t *testing.T) {
	t.Parallel()

	ring := ringWith("first")
	rec := &frameRecorder{gate: make(chan struct{})}

	logstream.New(nil).StartAgentLogs(context.Background(), "s1", ring, 0, true, rec.send)

	for i := range 1000 {
		ring.Append(fmt.Sprintf("burst %d", i))
	}

	close(rec.gate)

	if end := rec.end(t); end.Reason != "overflow" {
		t.Errorf("end reason = %q, want overflow", end.Reason)
	}

	requireFreeSubscriberSlots(t, ring)
}

func TestStartAgentLogs_RefusesPastTheRingsReaderCap(t *testing.T) {
	t.Parallel()

	ring := ringWith("line")
	ring.MaxSubscribers = 1
	mgr := logstream.New(nil)

	held := &frameRecorder{}
	mgr.StartAgentLogs(context.Background(), "s1", ring, 0, true, held.send)

	refused := &frameRecorder{}
	mgr.StartAgentLogs(context.Background(), "s2", ring, 0, true, refused.send)

	end := refused.end(t)
	if end.Code != wire.ErrorCodeTooManyStreams {
		t.Errorf("refusal code = %q, want %q", end.Code, wire.ErrorCodeTooManyStreams)
	}

	if len(refused.lines()) != 0 {
		t.Error("a refused stream still sent lines")
	}

	mgr.Stop("s1")
	held.end(t)
}

func TestStartAgentLogs_SplitsALargeSnapshot(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", logger.MaxLineBytes)

	ring := logger.NewRing(0)
	for range 100 { // 800 KiB of text
		ring.Append(long)
	}

	rec := &frameRecorder{}
	logstream.New(nil).StartAgentLogs(context.Background(), "s1", ring, 0, false, rec.send)
	rec.end(t)

	rec.mu.Lock()
	defer rec.mu.Unlock()

	if len(rec.chunks) < 2 {
		t.Fatalf("snapshot sent as %d chunk(s), want it split", len(rec.chunks))
	}

	total := 0

	for _, chunk := range rec.chunks {
		size := 0
		for _, line := range chunk.Lines {
			size += len(line.Line)
		}

		if size > 256<<10 {
			t.Errorf("a chunk carries %d bytes of text, over the 256 KiB bound", size)
		}

		total += len(chunk.Lines)
	}

	if total != 100 {
		t.Errorf("sent %d lines, want 100", total)
	}
}

// A controller reclaiming an abandoned stream sends logs.stop and the next agentlogs.start back to
// back; the start must find the ring's reader slot already free.
func TestStartAgentLogs_StopFreesTheReaderSlotAtOnce(t *testing.T) {
	t.Parallel()

	ring := ringWith("line")
	ring.MaxSubscribers = 1
	mgr := logstream.New(nil)
	rec := &frameRecorder{}

	mgr.StartAgentLogs(context.Background(), "s1", ring, 0, true, rec.send)
	mgr.Stop("s1")

	sub, err := ring.Subscribe()
	if err != nil {
		t.Fatalf("subscribe right after the stop: %v", err)
	}

	sub.Cancel()

	if end := rec.end(t); end.Reason != "stopped" {
		t.Errorf("end reason = %q, want stopped, not an overflow", end.Reason)
	}
}
