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
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// streamWait is how long these tests give the streaming goroutine to reach an observable state.
const streamWait = time.Second

// errSimulatedStreamFailure stands in for a real stream I/O error (connection reset, daemon
// dropped, etc.) in TestManager_StreamError_SendsErrorEnd.
var errSimulatedStreamFailure = errors.New("read tcp: connection reset by peer")

// mockLogStreamer blocks until its doneCh is closed or the context is canceled.
type mockLogStreamer struct {
	mu       sync.Mutex
	called   bool
	doneCh   chan struct{}
	chunkFn  dockerclient.LogChunkFn
	driver   string
	readable bool
	failErr  error // returned by StreamContainerLogs on doneCh close, instead of nil, if set
}

func newMockLogStreamer() *mockLogStreamer {
	return &mockLogStreamer{doneCh: make(chan struct{}), readable: true}
}

func (mlk *mockLogStreamer) StreamContainerLogs(
	ctx context.Context,
	_ string,
	_ dockerclient.LogStreamOptions,
	chunkFn dockerclient.LogChunkFn,
) error {
	mlk.mu.Lock()
	mlk.called = true
	mlk.chunkFn = chunkFn
	mlk.mu.Unlock()

	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // test mock; returning raw context error is intentional
	case <-mlk.doneCh:
		mlk.mu.Lock()
		defer mlk.mu.Unlock()

		return mlk.failErr
	}
}

func (mlk *mockLogStreamer) ContainerLogDriver(
	_ context.Context,
	_ string,
) (driver string, readable bool, err error) {
	mlk.mu.Lock()
	defer mlk.mu.Unlock()

	return mlk.driver, mlk.readable, nil
}

func (mlk *mockLogStreamer) complete() {
	close(mlk.doneCh)
}

// fail signals StreamContainerLogs to return err instead of nil — a genuine stream failure, as
// opposed to complete()'s natural end.
func (mlk *mockLogStreamer) fail(err error) {
	mlk.mu.Lock()
	mlk.failErr = err
	mlk.mu.Unlock()
	close(mlk.doneCh)
}

func TestManager_Stop_SendsStoppedEnd(t *testing.T) {
	t.Parallel()

	mock := newMockLogStreamer()
	mgr := logstream.New(mock)

	var (
		mu        sync.Mutex
		endReason string
	)

	sendFn := func(msgType wire.MessageType, payload any) error {
		if msgType == wire.TypeLogsEnd {
			end, ok := payload.(wire.LogsEndPayload)
			if ok {
				mu.Lock()
				endReason = end.Reason
				mu.Unlock()
			}
		}

		return nil
	}

	mgr.Start(
		context.Background(),
		"stream-1",
		"container-1",
		dockerclient.LogStreamOptions{},
		sendFn,
	)

	testsync.WaitFor(t, streamWait, "the stream goroutine to start", func() bool {
		mock.mu.Lock()
		defer mock.mu.Unlock()

		return mock.called
	})

	mgr.Stop("stream-1")

	testsync.WaitFor(t, streamWait, "the end frame", func() bool {
		mu.Lock()
		defer mu.Unlock()

		return endReason != ""
	})

	mu.Lock()
	gotReason := endReason
	mu.Unlock()

	if gotReason != "stopped" {
		t.Errorf("end reason: got %q, want %q", gotReason, "stopped")
	}
}

func TestManager_NaturalEnd_SendsEOFEnd(t *testing.T) {
	t.Parallel()

	mock := newMockLogStreamer()
	mgr := logstream.New(mock)

	var (
		mu        sync.Mutex
		endReason string
	)

	sendFn := func(msgType wire.MessageType, payload any) error {
		if msgType == wire.TypeLogsEnd {
			end, ok := payload.(wire.LogsEndPayload)
			if ok {
				mu.Lock()
				endReason = end.Reason
				mu.Unlock()
			}
		}

		return nil
	}

	mgr.Start(
		context.Background(),
		"stream-2",
		"container-2",
		dockerclient.LogStreamOptions{},
		sendFn,
	)

	testsync.WaitFor(t, streamWait, "the stream goroutine to start", func() bool {
		mock.mu.Lock()
		defer mock.mu.Unlock()

		return mock.called
	})

	mock.complete()

	testsync.WaitFor(t, streamWait, "the end frame", func() bool {
		mu.Lock()
		defer mu.Unlock()

		return endReason != ""
	})

	mu.Lock()
	gotReason := endReason
	mu.Unlock()

	if gotReason != "eof" {
		t.Errorf("end reason: got %q, want %q", gotReason, "eof")
	}
}

// TestManager_StreamError_SendsErrorEnd guards against a genuine stream failure (daemon
// connection dropped, I/O error, ...) being reported as "eof" — that reads as normal completion
// and gives the browser no signal that the stream ended abnormally rather than the container's
// log output simply running out.
func TestManager_StreamError_SendsErrorEnd(t *testing.T) {
	t.Parallel()

	mock := newMockLogStreamer()
	mgr := logstream.New(mock)

	var (
		mu  sync.Mutex
		end wire.LogsEndPayload
	)

	sendFn := func(msgType wire.MessageType, payload any) error {
		if msgType == wire.TypeLogsEnd {
			got, ok := payload.(wire.LogsEndPayload)
			if ok {
				mu.Lock()
				end = got
				mu.Unlock()
			}
		}

		return nil
	}

	mgr.Start(
		context.Background(),
		"stream-error",
		"container-error",
		dockerclient.LogStreamOptions{},
		sendFn,
	)

	testsync.WaitFor(t, streamWait, "the stream goroutine to start", func() bool {
		mock.mu.Lock()
		defer mock.mu.Unlock()

		return mock.called
	})

	mock.fail(errSimulatedStreamFailure)

	testsync.WaitFor(t, streamWait, "the end frame", func() bool {
		mu.Lock()
		defer mu.Unlock()

		return end.Reason != ""
	})

	mu.Lock()
	got := end
	mu.Unlock()

	if got.Reason != "error" {
		t.Errorf("end reason: got %q, want %q", got.Reason, "error")
	}

	if got.Code != wire.ErrorCodeInternal {
		t.Errorf("end code: got %q, want %q", got.Code, wire.ErrorCodeInternal)
	}

	if got.Message == "" {
		t.Error("end message: got empty, want the underlying stream error")
	}
}

func TestManager_StopAll_CancelsAllStreams(t *testing.T) {
	t.Parallel()

	mock1 := newMockLogStreamer()
	mock2 := newMockLogStreamer()

	// Use a single Manager but we need two streams. Since Manager holds one streamer,
	// test StopAll with two consecutive starts on separate managers.
	mgr1 := logstream.New(mock1)
	mgr2 := logstream.New(mock2)

	var (
		mu     sync.Mutex
		ended1 bool
		ended2 bool
	)

	makeSendFn := func(flagPtr *bool) func(wire.MessageType, any) error {
		return func(msgType wire.MessageType, _ any) error {
			if msgType == wire.TypeLogsEnd {
				mu.Lock()
				*flagPtr = true
				mu.Unlock()
			}

			return nil
		}
	}

	mgr1.Start(
		context.Background(),
		"s1",
		"c1",
		dockerclient.LogStreamOptions{},
		makeSendFn(&ended1),
	)
	mgr2.Start(
		context.Background(),
		"s2",
		"c2",
		dockerclient.LogStreamOptions{},
		makeSendFn(&ended2),
	)

	testsync.WaitFor(t, streamWait, "both stream goroutines to start", func() bool {
		mock1.mu.Lock()
		defer mock1.mu.Unlock()

		mock2.mu.Lock()
		defer mock2.mu.Unlock()

		return mock1.called && mock2.called
	})

	mgr1.StopAll()
	mgr2.StopAll()

	testsync.WaitFor(t, streamWait, "both managers to end their streams", func() bool {
		mu.Lock()
		defer mu.Unlock()

		return ended1 && ended2
	})

	mu.Lock()
	gotEnded1, gotEnded2 := ended1, ended2
	mu.Unlock()

	if !gotEnded1 {
		t.Error("stream-1 end frame not received after StopAll")
	}

	if !gotEnded2 {
		t.Error("stream-2 end frame not received after StopAll")
	}
}

func TestManager_UnsupportedDriver_EndsWithoutStreaming(t *testing.T) {
	t.Parallel()

	mock := newMockLogStreamer()
	mock.driver = "none"
	mock.readable = false
	mgr := logstream.New(mock)

	var (
		mu  sync.Mutex
		end wire.LogsEndPayload
		got bool
	)

	sendFn := func(msgType wire.MessageType, payload any) error {
		if msgType == wire.TypeLogsEnd {
			payloadVal, ok := payload.(wire.LogsEndPayload)
			if ok {
				mu.Lock()
				end = payloadVal
				got = true
				mu.Unlock()
			}
		}

		return nil
	}

	mgr.Start(
		context.Background(),
		"stream-unsupported",
		"container-unsupported",
		dockerclient.LogStreamOptions{},
		sendFn,
	)

	testsync.WaitFor(t, streamWait, "the frame to arrive", func() bool {
		mu.Lock()
		defer mu.Unlock()

		return got
	})

	mu.Lock()
	gotEnd := end
	mu.Unlock()

	if gotEnd.Reason != "unsupported" {
		t.Errorf("reason: got %q, want %q", gotEnd.Reason, "unsupported")
	}

	if gotEnd.Code != wire.ErrorCodeLogDriverUnsupported {
		t.Errorf("code: got %q, want %q", gotEnd.Code, wire.ErrorCodeLogDriverUnsupported)
	}

	mock.mu.Lock()
	streamCalled := mock.called
	mock.mu.Unlock()

	if streamCalled {
		t.Error("StreamContainerLogs must not be called for an unreadable driver")
	}
}

func TestManager_Stop_Noop_UnknownStream(t *testing.T) {
	t.Parallel()

	mock := newMockLogStreamer()
	mgr := logstream.New(mock)

	// Stopping a stream that does not exist must not panic.
	mgr.Stop("nonexistent-stream")
}
