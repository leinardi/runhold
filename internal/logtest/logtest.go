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

// Package logtest captures what code logs through internal/logger, so a test can assert a log line
// was written without depending on the output format.
package logtest

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/leinardi/runhold/internal/logger"
)

// Capture is a slog.Handler that keeps every record it handles. Safe for concurrent use.
type Capture struct {
	mu    sync.Mutex
	lines []line
}

type line struct {
	message string
	full    string
}

// Enabled reports true for every level: a capture keeps everything.
func (*Capture) Enabled(context.Context, slog.Level) bool { return true }

// Handle keeps rec's message, and its message followed by its attributes as key=value pairs.
//
//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (capture *Capture) Handle(_ context.Context, rec slog.Record) error {
	var full strings.Builder

	full.WriteString(rec.Message)

	rec.Attrs(func(attr slog.Attr) bool {
		full.WriteByte(' ')
		full.WriteString(attr.Key)
		full.WriteByte('=')
		full.WriteString(attr.Value.String())

		return true
	})

	capture.mu.Lock()
	defer capture.mu.Unlock()

	capture.lines = append(capture.lines, line{message: rec.Message, full: full.String()})

	return nil
}

// WithAttrs returns the capture itself; attributes added this way are not kept.
func (capture *Capture) WithAttrs([]slog.Attr) slog.Handler { return capture }

// WithGroup returns the capture itself; groups are not kept.
func (capture *Capture) WithGroup(string) slog.Handler { return capture }

// Messages returns the message of every record handled so far, in order.
func (capture *Capture) Messages() []string {
	return capture.collect(func(kept *line) string { return kept.message })
}

// Lines returns every record handled so far as its message followed by " key=value" for each of
// its attributes, in order.
func (capture *Capture) Lines() []string {
	return capture.collect(func(kept *line) string { return kept.full })
}

func (capture *Capture) collect(pick func(kept *line) string) []string {
	capture.mu.Lock()
	defer capture.mu.Unlock()

	out := make([]string, 0, len(capture.lines))
	for idx := range capture.lines {
		out = append(out, pick(&capture.lines[idx]))
	}

	return out
}

// Install points the global logger at a new Capture for the rest of the test, and restores the
// previous logger when the test ends. Tests that install one must not run in parallel with tests
// that log through the global logger.
func Install(tb testing.TB) *Capture {
	tb.Helper()

	capture := &Capture{}
	original := logger.L()

	logger.Set(slog.New(capture))

	tb.Cleanup(func() {
		logger.Set(original)
	})

	return capture
}
