/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package wire

// LogLine carries a single log line with its timestamp and stream source.
type LogLine struct {
	TS     string `json:"ts"`     // RFC 3339 UTC
	Stream string `json:"stream"` // "stdout" | "stderr"
	Line   string `json:"line"`
}

// LogsChunkPayload carries a batch of log lines for a given stream.
// The Docker mux 8-byte header is stripped agent-side before populating Lines.
type LogsChunkPayload struct {
	StreamID string    `json:"streamId"`
	Lines    []LogLine `json:"lines"`
}

// LogsEndPayload signals that a log stream has terminated.
type LogsEndPayload struct {
	StreamID string `json:"streamId"`
	Reason   string `json:"reason"` // e.g. "eof", "stopped", "error"
}
