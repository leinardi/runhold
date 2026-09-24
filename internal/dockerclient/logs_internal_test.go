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
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/pkg/stdcopy"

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

	err := demuxLogs(
		errReader{},
		containerLineParser(false),
		func(_ []wire.LogLine) error { return nil },
	)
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

	err := demuxLogs(
		strings.NewReader(""),
		containerLineParser(false),
		func(_ []wire.LogLine) error { return nil },
	)
	if err != nil {
		t.Errorf("demuxLogs error = %v, want nil for a clean EOF", err)
	}
}

// TestScanLines_TimestampPrefix guards two bugs in the timestamp split: a line of 31 to 34 bytes
// used to be sliced to 35 and panic the agent goroutine, and a line was parsed for a timestamp
// even when none had been requested, so an application line starting with an RFC3339 time lost
// its own first word.
func TestScanLines_TimestampPrefix(t *testing.T) {
	t.Parallel()

	const stamp = "2026-01-01T00:00:00.123456789Z"

	type want struct {
		ts   string
		line string
	}

	type testCase struct {
		name       string
		text       string
		timestamps bool
		want       want
	}

	fixed := []testCase{
		{
			name:       "timestamped line stripped into TS",
			text:       stamp + " hello",
			timestamps: true,
			want:       want{ts: stamp, line: "hello"},
		},
		{
			name:       "application time kept with timestamps off",
			text:       "2026-01-01T00:00:00Z ready",
			timestamps: false,
			want:       want{line: "2026-01-01T00:00:00Z ready"},
		},
		{
			name:       "non-time first word kept with timestamps on",
			text:       "not-a-time T message",
			timestamps: true,
			want:       want{line: "not-a-time T message"},
		},
	}

	lengths := []int{0, 30, 31, 32, 33, 34, 35, 36}
	timestampModes := []bool{true, false}

	cases := make([]testCase, 0, len(fixed)+len(lengths)*len(timestampModes))
	cases = append(cases, fixed...)

	for _, length := range lengths {
		// The T sits inside the first 35 bytes, where the old check looked before slicing.
		text := strings.Repeat("T", length)

		for _, timestamps := range timestampModes {
			cases = append(cases, testCase{
				name: fmt.Sprintf(
					"length %d timestamps %t",
					length,
					timestamps,
				),
				text:       text,
				timestamps: timestamps,
				want:       want{line: text},
			})
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			lineCh := make(chan wire.LogLine, 1)

			err := scanLines(
				strings.NewReader(tc.text+"\n"),
				"stdout",
				containerLineParser(tc.timestamps),
				lineCh,
				nil,
			)
			if err != nil {
				t.Fatalf("scanLines: %v", err)
			}

			got := <-lineCh
			if got.TS != tc.want.ts || got.Line != tc.want.line || got.Stream != "stdout" {
				t.Errorf(
					"scanLines(%q, timestamps=%t) = %+v, want TS %q line %q",
					tc.text,
					tc.timestamps,
					got,
					tc.want.ts,
					tc.want.line,
				)
			}
		})
	}
}

// TestDemuxLogs_LinesBeforeSystemErrorAllDelivered: when StdCopy aborts on a system-error frame
// both pipes close at once, and a scanner can still be handing over lines it read before the
// failure. Every one of them must be delivered; the stream error comes after them, not instead.
func TestDemuxLogs_LinesBeforeSystemErrorAllDelivered(t *testing.T) {
	t.Parallel()

	const perStream = 500

	var body bytes.Buffer

	stdout := stdcopy.NewStdWriter(&body, stdcopy.Stdout)
	stderr := stdcopy.NewStdWriter(&body, stdcopy.Stderr)
	systemErr := stdcopy.NewStdWriter(&body, stdcopy.Systemerr)

	for idx := range perStream {
		_, _ = fmt.Fprintf(stdout, "out %d\n", idx)
		_, _ = fmt.Fprintf(stderr, "err %d\n", idx)
	}

	_, _ = io.WriteString(systemErr, "Error grabbing logs: boom\n")

	for range 50 {
		var (
			mu    sync.Mutex
			count int
		)

		err := demuxLogs(
			bytes.NewReader(body.Bytes()),
			containerLineParser(false),
			func(lines []wire.LogLine) error {
				mu.Lock()
				defer mu.Unlock()

				count += len(lines)

				return nil
			},
		)
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("err = %v, want the daemon's error", err)
		}

		if count != 2*perStream {
			t.Fatalf("delivered %d lines, want all %d written before the error", count, 2*perStream)
		}
	}
}
