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

package dockerclient

import (
	"errors"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// errSimulatedStreamFailure stands in for a genuine transport failure partway through a Docker
// log stream (e.g. the daemon connection dropping) — a static sentinel, not a dynamic error,
// per err113.
var errSimulatedStreamFailure = errors.New("simulated stream read failure")

// errReader always fails its Read with errSimulatedStreamFailure.
type errReader struct{}

func (errReader) Read(_ []byte) (int, error) {
	return 0, errSimulatedStreamFailure
}

// TestDemuxLogs_PropagatesStreamError guards the fix for a bug where a genuine stdcopy/scanner
// error was silently discarded: demuxLogs returned success (nil) even when the underlying stream
// failed, so logstream.go reported reason "eof" to the browser instead of "error". A real stream
// failure must surface as a non-nil error from demuxLogs.
func TestDemuxLogs_PropagatesStreamError(t *testing.T) {
	t.Parallel()

	err := demuxLogs(errReader{}, func(_ []wire.LogLine) error { return nil })
	if err == nil {
		t.Fatal("demuxLogs returned nil error for a genuine stream failure, want non-nil")
	}

	if !errors.Is(err, errSimulatedStreamFailure) &&
		!strings.Contains(err.Error(), errSimulatedStreamFailure.Error()) {
		t.Errorf(
			"demuxLogs error = %q, want it to wrap %q",
			err.Error(),
			errSimulatedStreamFailure.Error(),
		)
	}
}

// TestDemuxLogs_CleanEOFReturnsNilError is the counterpart to
// TestDemuxLogs_PropagatesStreamError: a stream that simply ends (no error, just EOF) must still
// return nil, so the fix does not turn every normal stream close into a reported error.
func TestDemuxLogs_CleanEOFReturnsNilError(t *testing.T) {
	t.Parallel()

	err := demuxLogs(strings.NewReader(""), func(_ []wire.LogLine) error { return nil })
	if err != nil {
		t.Errorf("demuxLogs error = %v, want nil for a clean EOF", err)
	}
}
