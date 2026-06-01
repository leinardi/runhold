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

// Package logstream manages active container log streams on the agent side.
package logstream

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/leinardi/driftlock/internal/dockerclient"
	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

// logStreamer is the streaming subset of dockerclient.Client used by Manager.
type logStreamer interface {
	StreamContainerLogs(
		ctx context.Context,
		containerID string,
		opts dockerclient.LogStreamOptions,
		chunkFn dockerclient.LogChunkFn,
	) error
}

// SendFn sends a wire message to the controller.
type SendFn = func(msgType wire.MessageType, payload any) error

// Manager tracks active container log streams and cancels them on request.
type Manager struct {
	streamer logStreamer
	mu       sync.Mutex
	streams  map[string]context.CancelFunc
}

// New creates a Manager backed by the given Docker client.
func New(dockerCli logStreamer) *Manager {
	return &Manager{
		streamer: dockerCli,
		streams:  make(map[string]context.CancelFunc),
	}
}

// Start begins a Docker log stream for containerID.
// Each chunk of lines is sent via sendFn as a TypeLogsChunk message.
// A TypeLogsEnd frame is sent when the stream terminates for any reason.
// Calling Stop(streamID) or canceling ctx terminates the stream early.
func (mgr *Manager) Start(
	ctx context.Context,
	streamID, containerID string,
	opts dockerclient.LogStreamOptions,
	sendFn SendFn,
) {
	streamCtx, cancel := context.WithCancel(ctx)

	mgr.mu.Lock()
	mgr.streams[streamID] = cancel
	mgr.mu.Unlock()

	go mgr.run(streamCtx, cancel, streamID, containerID, opts, sendFn)
}

// Stop cancels the active stream with the given streamID.
// It is a no-op when the stream does not exist.
func (mgr *Manager) Stop(streamID string) {
	mgr.mu.Lock()
	cancelFn, ok := mgr.streams[streamID]
	mgr.mu.Unlock()

	if ok {
		cancelFn()
	}
}

// StopAll cancels all active streams. Used on agent disconnect.
func (mgr *Manager) StopAll() {
	mgr.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(mgr.streams))

	for _, cancelFn := range mgr.streams {
		cancels = append(cancels, cancelFn)
	}

	mgr.mu.Unlock()

	for _, cancelFn := range cancels {
		cancelFn()
	}
}

func (mgr *Manager) run(
	ctx context.Context,
	cancel context.CancelFunc,
	streamID, containerID string,
	opts dockerclient.LogStreamOptions,
	sendFn SendFn,
) {
	defer func() {
		// Check ctx.Err() before cancel() to distinguish natural EOF from Stop().
		reason := "eof"
		if ctx.Err() != nil {
			reason = "stopped"
		}

		cancel()

		mgr.mu.Lock()
		delete(mgr.streams, streamID)
		mgr.mu.Unlock()

		endPayload := wire.LogsEndPayload{StreamID: streamID, Reason: reason}

		sendErr := sendFn(wire.TypeLogsEnd, endPayload)
		if sendErr != nil {
			logger.L().Warn("logstream: send end frame",
				slog.String("stream_id", streamID),
				slog.String("err", sendErr.Error()),
			)
		}
	}()

	chunkFn := func(lines []wire.LogLine) error {
		return sendFn(wire.TypeLogsChunk, wire.LogsChunkPayload{
			StreamID: streamID,
			Lines:    lines,
		})
	}

	streamErr := mgr.streamer.StreamContainerLogs(ctx, containerID, opts, chunkFn)
	if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
		logger.L().Warn("logstream: stream error",
			slog.String("stream_id", streamID),
			slog.String("err", streamErr.Error()),
		)
	}
}
