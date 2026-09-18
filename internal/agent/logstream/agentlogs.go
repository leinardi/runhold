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

package logstream

import (
	"context"
	"time"

	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	// maxAgentLogsChunkBytes bounds the line text of one logs.chunk frame, well under
	// wire.MaxMessageBytes. The snapshot can be the whole 1 MiB ring, so it is sent in pieces.
	maxAgentLogsChunkBytes = 256 << 10

	// agentLogsStream is what every agent log line reports as its source: the agent writes one
	// stream, its own stdout.
	agentLogsStream = "stdout"
)

// StartAgentLogs streams this agent's own log output from ring: the last tail retained lines (all
// of them when tail is 0), then, when follow is set, every line written after them until the
// stream is stopped. It is registered like any other stream, so Stop, StopAll and logs.stop end it.
//
// A ring already feeding its maximum number of readers refuses the stream with a logs.end carrying
// wire.ErrorCodeTooManyStreams, rather than starting one that would slow the logger for everyone.
func (mgr *Manager) StartAgentLogs(
	ctx context.Context,
	streamID string,
	ring *logger.Ring,
	tail int,
	follow bool,
	sendFn SendFn,
) {
	if ring == nil {
		sendLogsEnd(
			streamID,
			"error",
			wire.ErrorCodeInternal,
			"this agent does not retain its logs",
			sendFn,
		)

		return
	}

	var (
		snapshot []logger.Line
		sub      *logger.Subscription
	)

	if follow {
		var err error

		snapshot, sub, err = ring.SnapshotAndSubscribe(tail)
		if err != nil {
			sendLogsEnd(streamID, "refused", wire.ErrorCodeTooManyStreams,
				"this agent already serves as many log readers as it allows", sendFn)

			return
		}
	} else {
		snapshot = ring.Snapshot(tail)
	}

	streamCtx, cancelCtx := context.WithCancel(ctx)

	// Stopping releases the ring's reader slot at once, not when the goroutine gets round to it: a
	// controller that reclaims an abandoned stream and starts a new one sends the stop and the
	// start back to back, and the start must find the slot free.
	cancel := func() {
		cancelCtx()

		if sub != nil {
			sub.Cancel()
		}
	}

	mgr.mu.Lock()
	mgr.streams[streamID] = cancel
	mgr.mu.Unlock()

	go mgr.runAgentLogs(streamCtx, cancel, streamID, snapshot, sub, sendFn)
}

func (mgr *Manager) runAgentLogs(
	ctx context.Context,
	cancel func(),
	streamID string,
	snapshot []logger.Line,
	sub *logger.Subscription,
	sendFn SendFn,
) {
	defer func() {
		cancel()

		mgr.mu.Lock()
		delete(mgr.streams, streamID)
		mgr.mu.Unlock()
	}()

	// A failed send ends the stream without logging it: this stream carries the agent's own log,
	// and a line about failing to send would be the next line it tries to send.
	if !sendAgentLogLines(streamID, snapshot, sendFn) {
		return
	}

	if sub == nil {
		sendLogsEnd(streamID, "eof", "", "", sendFn)

		return
	}

	for {
		select {
		case <-ctx.Done():
			sendLogsEnd(streamID, "stopped", "", "", sendFn)

			return
		case line, open := <-sub.Lines:
			if !open {
				// Closed by a stop, or dropped for falling behind the logger. The second ends the
				// stream saying so; resuming it silently would hide the lines that were lost.
				reason := "stopped"
				if ctx.Err() == nil && sub.Overflowed() {
					reason = "overflow"
				}

				sendLogsEnd(streamID, reason, "", "", sendFn)

				return
			}

			batch := append([]logger.Line{line}, drainBuffered(sub.Lines)...)
			if !sendAgentLogLines(streamID, batch, sendFn) {
				return
			}
		}
	}
}

// drainBuffered takes the lines already waiting on ch without blocking, so a burst is sent as one
// frame rather than one frame per line.
func drainBuffered(lines <-chan logger.Line) []logger.Line {
	var batch []logger.Line

	for {
		select {
		case line, open := <-lines:
			if !open {
				return batch
			}

			batch = append(batch, line)
		default:
			return batch
		}
	}
}

// sendAgentLogLines sends lines as logs.chunk frames of at most maxAgentLogsChunkBytes of text
// each. It reports false when a send failed.
func sendAgentLogLines(streamID string, lines []logger.Line, sendFn SendFn) bool {
	chunk := make([]wire.LogLine, 0, len(lines))
	chunkBytes := 0

	flush := func() bool {
		if len(chunk) == 0 {
			return true
		}

		err := sendFn(wire.TypeLogsChunk, wire.LogsChunkPayload{StreamID: streamID, Lines: chunk})
		chunk = make([]wire.LogLine, 0, len(lines))
		chunkBytes = 0

		return err == nil
	}

	for _, line := range lines {
		if chunkBytes+len(line.Text) > maxAgentLogsChunkBytes && !flush() {
			return false
		}

		chunk = append(chunk, wire.LogLine{
			TS:     line.TS.Format(time.RFC3339Nano),
			Stream: agentLogsStream,
			Line:   line.Text,
		})
		chunkBytes += len(line.Text)
	}

	return flush()
}
