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

// Package logstream manages active container and Swarm service log streams on the agent side.
package logstream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// logStreamer is the streaming subset of dockerclient.Client used by Manager.
type logStreamer interface {
	StreamContainerLogs(
		ctx context.Context,
		containerID string,
		opts dockerclient.LogStreamOptions,
		chunkFn dockerclient.LogChunkFn,
	) error
	ContainerLogDriver(
		ctx context.Context,
		containerID string,
	) (driver string, readable bool, err error)
	ServiceLogTarget(ctx context.Context, serviceID string) (dockerclient.ServiceLogInfo, error)
	StreamServiceLogs(
		ctx context.Context,
		serviceID string,
		opts dockerclient.ServiceLogOptions,
		info dockerclient.ServiceLogInfo,
		chunkFn dockerclient.LogChunkFn,
	) error
}

// targetKind says which Engine read a stream uses.
type targetKind int

const (
	targetContainer targetKind = iota
	targetService
)

// logTarget is what one stream reads: its kind, its ID, and the options for that kind's read.
type logTarget struct {
	kind          targetKind
	id            string
	containerOpts dockerclient.LogStreamOptions
	serviceOpts   dockerclient.ServiceLogOptions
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
	mgr.launch(
		ctx,
		streamID,
		&logTarget{kind: targetContainer, id: containerID, containerOpts: opts},
		sendFn,
	)
}

// StartService begins a Swarm service's log stream, aggregated across its tasks. This agent must
// run on a manager: only a manager's engine serves service logs. It ends and is stopped exactly
// like a container's stream.
func (mgr *Manager) StartService(
	ctx context.Context,
	streamID, serviceID string,
	opts dockerclient.ServiceLogOptions,
	sendFn SendFn,
) {
	mgr.launch(
		ctx,
		streamID,
		&logTarget{kind: targetService, id: serviceID, serviceOpts: opts},
		sendFn,
	)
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

func (mgr *Manager) launch(ctx context.Context, streamID string, target *logTarget, sendFn SendFn) {
	streamCtx, cancel := context.WithCancel(ctx)

	mgr.mu.Lock()
	mgr.streams[streamID] = cancel
	mgr.mu.Unlock()

	go mgr.run(streamCtx, cancel, streamID, target, sendFn)
}

func (mgr *Manager) run(
	ctx context.Context,
	cancel context.CancelFunc,
	streamID string,
	target *logTarget,
	sendFn SendFn,
) {
	defer func() {
		cancel()

		mgr.mu.Lock()
		delete(mgr.streams, streamID)
		mgr.mu.Unlock()
	}()

	chunkFn := func(lines []wire.LogLine) error {
		return sendFn(wire.TypeLogsChunk, wire.LogsChunkPayload{
			StreamID: streamID,
			Lines:    lines,
		})
	}

	var streamErr error

	switch target.kind {
	case targetService:
		var ended bool

		streamErr, ended = mgr.streamService(ctx, streamID, target, chunkFn, sendFn)
		if ended {
			return
		}
	case targetContainer:
		if mgr.refuseUnreadableContainer(ctx, streamID, target.id, sendFn) {
			return
		}

		streamErr = mgr.streamer.StreamContainerLogs(ctx, target.id, target.containerOpts, chunkFn)
	}

	finish(ctx, streamID, streamErr, sendFn)
}

// refuseUnreadableContainer ends the stream as unsupported when the container's logging driver
// cannot be read back, and reports whether it did.
func (mgr *Manager) refuseUnreadableContainer(
	ctx context.Context,
	streamID, containerID string,
	sendFn SendFn,
) bool {
	driver, readable, driverErr := mgr.streamer.ContainerLogDriver(ctx, containerID)
	if driverErr != nil {
		logger.L().Warn("logstream: driver check",
			slog.String("stream_id", streamID),
			slog.String("err", driverErr.Error()),
		)

		return false
	}

	if readable {
		return false
	}

	sendDriverUnsupported(streamID, driver, sendFn)

	return true
}

// streamService reads a service's logs. ended is true when it already sent the end frame itself --
// the service cannot be read at all, or a node's logging driver refused partway through;
// otherwise the stream's own result is returned for finish.
func (mgr *Manager) streamService(
	ctx context.Context,
	streamID string,
	target *logTarget,
	chunkFn dockerclient.LogChunkFn,
	sendFn SendFn,
) (streamErr error, ended bool) {
	info, err := mgr.streamer.ServiceLogTarget(ctx, target.id)

	switch {
	case errors.Is(err, dockerclient.ErrServiceLogsUnsupported):
		logger.L().Info("logstream: service has no container", slog.String("stream_id", streamID))
		sendLogsEnd(
			streamID,
			"unsupported",
			wire.ErrorCodeServiceLogsUnsupported,
			err.Error(),
			sendFn,
		)

		return nil, true
	case err != nil:
		return fmt.Errorf("service log target: %w", err), false
	case !info.Readable:
		sendDriverUnsupported(streamID, info.Driver, sendFn)

		return nil, true
	}

	err = mgr.streamer.StreamServiceLogs(ctx, target.id, target.serviceOpts, info, chunkFn)

	// With no explicit driver each node's own default applies, and a node whose default cannot be
	// read back fails the stream once it reaches one of that node's tasks -- in the daemon's own
	// words, which are what the operator is shown. A stop that raced it is still a stop.
	if errors.Is(err, dockerclient.ErrLogDriverUnsupported) && ctx.Err() == nil {
		logger.L().Info("logstream: node log driver unsupported",
			slog.String("stream_id", streamID),
			slog.String("err", err.Error()),
		)
		sendLogsEnd(
			streamID,
			"unsupported",
			wire.ErrorCodeLogDriverUnsupported,
			err.Error(),
			sendFn,
		)

		return nil, true
	}

	if err != nil {
		return fmt.Errorf("stream service logs: %w", err), false
	}

	// nil includes the stream reaching its until bound, which ends eof like any natural end.
	return nil, false
}

func sendDriverUnsupported(streamID, driver string, sendFn SendFn) {
	logger.L().Info("logstream: unsupported log driver",
		slog.String("stream_id", streamID),
		slog.String("driver", driver),
	)
	sendLogsEnd(streamID, "unsupported", wire.ErrorCodeLogDriverUnsupported,
		fmt.Sprintf("logging driver %q does not support reading logs back", driver), sendFn)
}

// finish sends the end frame for a stream that ran.
func finish(ctx context.Context, streamID string, streamErr error, sendFn SendFn) {
	isRealErr := streamErr != nil && !errors.Is(streamErr, context.Canceled)

	// Check ctx.Err() before the deferred cancel() runs, to distinguish natural EOF from Stop().
	// A genuine stream error (daemon connection dropped, I/O failure, ...) must not be reported as
	// "eof" — that reads as normal completion and hides the failure from the browser, which has
	// no other signal that the stream ended abnormally rather than because the container's log
	// output was simply exhausted.
	var (
		reason  string
		code    wire.ErrorCode
		message string
	)

	switch {
	case ctx.Err() != nil:
		reason = "stopped"
	case isRealErr:
		reason = "error"
		code = wire.ErrorCodeInternal
		message = streamErr.Error()
	default:
		reason = "eof"
	}

	if isRealErr {
		logger.L().Warn("logstream: stream error",
			slog.String("stream_id", streamID),
			slog.String("err", streamErr.Error()),
		)
	}

	sendLogsEnd(streamID, reason, code, message, sendFn)
}

func sendLogsEnd(streamID, reason string, code wire.ErrorCode, message string, sendFn SendFn) {
	endPayload := wire.LogsEndPayload{
		StreamID: streamID,
		Reason:   reason,
		Code:     code,
		Message:  message,
	}

	sendErr := sendFn(wire.TypeLogsEnd, endPayload)
	if sendErr != nil {
		logger.L().Warn("logstream: send end frame",
			slog.String("stream_id", streamID),
			slog.String("err", sendErr.Error()),
		)
	}
}
