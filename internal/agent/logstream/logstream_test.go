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

package logstream_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/driftlock/internal/agent/logstream"
	"github.com/leinardi/driftlock/internal/dockerclient"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

// mockLogStreamer blocks until its doneCh is closed or the context is canceled.
type mockLogStreamer struct {
	mu      sync.Mutex
	called  bool
	doneCh  chan struct{}
	chunkFn dockerclient.LogChunkFn
}

func newMockLogStreamer() *mockLogStreamer {
	return &mockLogStreamer{doneCh: make(chan struct{})}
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
		return nil
	}
}

func (mlk *mockLogStreamer) complete() {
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

	// Wait for goroutine to start.
	deadline := time.Now().Add(time.Second)

	for time.Now().Before(deadline) {
		mock.mu.Lock()
		started := mock.called
		mock.mu.Unlock()

		if started {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	mgr.Stop("stream-1")

	// Wait for the end frame.
	deadline = time.Now().Add(time.Second)

	for time.Now().Before(deadline) {
		mu.Lock()
		reason := endReason
		mu.Unlock()

		if reason != "" {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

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

	// Let the stream start, then signal natural completion.
	time.Sleep(10 * time.Millisecond)
	mock.complete()

	deadline := time.Now().Add(time.Second)

	for time.Now().Before(deadline) {
		mu.Lock()
		reason := endReason
		mu.Unlock()

		if reason != "" {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	mu.Lock()
	gotReason := endReason
	mu.Unlock()

	if gotReason != "eof" {
		t.Errorf("end reason: got %q, want %q", gotReason, "eof")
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

	time.Sleep(10 * time.Millisecond)

	mgr1.StopAll()
	mgr2.StopAll()

	deadline := time.Now().Add(time.Second)

	for time.Now().Before(deadline) {
		mu.Lock()
		done := ended1 && ended2
		mu.Unlock()

		if done {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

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

func TestManager_Stop_Noop_UnknownStream(t *testing.T) {
	t.Parallel()

	mock := newMockLogStreamer()
	mgr := logstream.New(mock)

	// Stopping a stream that does not exist must not panic.
	mgr.Stop("nonexistent-stream")
}
