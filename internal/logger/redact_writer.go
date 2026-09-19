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
	"fmt"
	"io"
	"sync"

	"github.com/leinardi/runhold/internal/redact"
)

// redactWriter is the one output every configured handler writes through. It scrubs URL userinfo
// and WebSocket ticket query parameters from each formatted line before the line reaches stdout or
// the ring, so a credential a daemon or transport error carried never lands in the process output,
// a log collector, or a browser reading the agent's logs back. The handler formats first and this
// redacts after, which covers the message and every attribute alike, whatever the format.
type redactWriter struct {
	mu   sync.Mutex
	out  io.Writer
	ring *Ring // nil when nothing reads the logs back
}

func newRedactWriter(out io.Writer, ring *Ring) *redactWriter {
	return &redactWriter{out: out, ring: ring}
}

// Write redacts p line by line. slog handlers write one whole record per call, newline included.
func (writer *redactWriter) Write(payload []byte) (int, error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()

	var redacted bytes.Buffer

	for _, line := range bytes.SplitAfter(payload, []byte("\n")) {
		if len(line) == 0 {
			continue
		}

		text := redact.Credentials(string(line))
		redacted.WriteString(text)

		if writer.ring != nil {
			writer.ring.Append(string(bytes.TrimRight([]byte(text), "\r\n")))
		}
	}

	_, err := writer.out.Write(redacted.Bytes())
	if err != nil {
		return 0, fmt.Errorf("write log output: %w", err)
	}

	// The caller's byte count, not the redacted one: a redaction that shortened the line is not a
	// short write.
	return len(payload), nil
}
