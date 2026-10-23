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
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/leinardi/runhold/internal/logger"
)

// execRunPoll is how often ContainerExecRun re-inspects a command whose output has ended but whose
// exit the daemon has not recorded yet.
const execRunPoll = 20 * time.Millisecond

// ErrContainerNotRunning is what an exec into a container that is not running answers with: the
// daemon refuses it as a conflict, as it does a paused or restarting container. No command could
// start there, so a caller trying several stops at the first one.
var ErrContainerNotRunning = errors.New("the container is not running")

// ExecOptions configures a container exec session.
type ExecOptions struct {
	Cmd  []string
	Cols uint
	Rows uint
	// Env is added to the process's environment, on top of the container's own. A terminal session
	// marks its process here, so the process can be found again from inside the container.
	Env []string
}

// execStream is a raw, bidirectional TTY connection to a running exec process.
// TTY mode multiplexes stdout/stderr into a single stream, so unlike StreamContainerLogs
// there is no stdcopy demux here.
type execStream struct {
	reader io.Reader
	writer io.Writer
	hijack client.HijackedResponse
}

// Read and Write pass errors through unwrapped (including io.EOF) so callers that compare
// against io.EOF directly (e.g. io.ReadAll, io.Copy) work per the io.Reader contract.
func (s *execStream) Read(p []byte) (int, error) {
	return s.reader.Read(p) //nolint:wrapcheck // io.Reader contract requires unwrapped io.EOF
}

func (s *execStream) Write(p []byte) (int, error) {
	return s.writer.Write(p) //nolint:wrapcheck // io.Writer contract; passthrough is intentional
}

func (s *execStream) Close() error {
	s.hijack.Close()

	return nil
}

// ContainerExecStart creates an exec instance with a TTY, attaches to it, and sizes the TTY.
// The returned stream is a raw io.ReadWriteCloser; the caller is responsible for closing it.
func (cli *Client) ContainerExecStart(
	ctx context.Context,
	containerID string,
	opts ExecOptions,
) (io.ReadWriteCloser, string, error) {
	// No create-time ConsoleSize: the TTY is sized by the resize below, after attach, as it always
	// was -- the wire request stays the one the daemon has been answering.
	created, err := cli.docker.ExecCreate(ctx, containerID, client.ExecCreateOptions{
		Cmd:          opts.Cmd,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		TTY:          true,
		Env:          opts.Env,
	})
	if err != nil {
		if cerrdefs.IsConflict(err) {
			return nil, "", fmt.Errorf(
				"%w: exec create %q: %w",
				ErrContainerNotRunning,
				containerID,
				err,
			)
		}

		return nil, "", fmt.Errorf("exec create %q: %w", containerID, err)
	}

	attached, err := cli.docker.ExecAttach(ctx, created.ID, client.ExecAttachOptions{
		TTY: true,
	})
	if err != nil {
		return nil, "", fmt.Errorf("exec attach %q: %w", created.ID, err)
	}

	// Best-effort: a process that exits immediately (e.g. a short custom command) can race
	// past this resize before Docker's exec instance is ready to be sized, failing with
	// "cannot resize a stopped container" even though the exec itself started successfully.
	// Sizing only matters for a live interactive process, so a resize failure must not abort
	// the session.
	_, resizeErr := cli.docker.ExecResize(ctx, created.ID, client.ExecResizeOptions{
		Height: opts.Rows,
		Width:  opts.Cols,
	})
	if resizeErr != nil {
		logger.L().Debug("exec: initial resize failed",
			slog.String("exec_id", created.ID),
			slog.String("err", resizeErr.Error()),
		)
	}

	stream := &execStream{
		reader: attached.Reader,
		writer: attached.Conn,
		hijack: attached.HijackedResponse,
	}

	return stream, created.ID, nil
}

// ContainerExecResize resizes the TTY of an active exec session.
func (cli *Client) ContainerExecResize(ctx context.Context, execID string, cols, rows uint) error {
	_, err := cli.docker.ExecResize(ctx, execID, client.ExecResizeOptions{
		Height: rows,
		Width:  cols,
	})
	if err != nil {
		return fmt.Errorf("exec resize %q: %w", execID, err)
	}

	return nil
}

// ContainerExecInspect returns whether the exec process is still running and its exit code
// once it has exited.
func (cli *Client) ContainerExecInspect(
	ctx context.Context,
	execID string,
) (running bool, exitCode int, err error) {
	inspect, err := cli.docker.ExecInspect(ctx, execID, client.ExecInspectOptions{})
	if err != nil {
		return false, 0, fmt.Errorf("exec inspect %q: %w", execID, err)
	}

	return inspect.Running, inspect.ExitCode, nil
}

// ContainerExecRun runs cmd in the container without a TTY, waits for it to finish and returns its
// exit code. Its output is discarded: a caller of this asks only whether the command ran.
//
// The wait is bounded by ctx alone. Closing the connection when ctx ends is what unblocks the read,
// since a hijacked stream does not watch the context it was opened with.
func (cli *Client) ContainerExecRun(
	ctx context.Context,
	containerID string,
	cmd []string,
) (int, error) {
	created, err := cli.docker.ExecCreate(ctx, containerID, client.ExecCreateOptions{
		Cmd:          cmd,
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return 0, fmt.Errorf("exec create %q: %w", containerID, err)
	}

	attached, err := cli.docker.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		return 0, fmt.Errorf("exec attach %q: %w", created.ID, err)
	}

	stopWatching := context.AfterFunc(ctx, attached.Close)
	_, _ = io.Copy(io.Discard, attached.Reader)

	stopWatching()
	attached.Close()

	if ctx.Err() != nil {
		return 0, fmt.Errorf("exec run %q: %w", created.ID, ctx.Err())
	}

	// The stream closing and the daemon recording the exit are not one event: until it has, the
	// exec still reads as running with a placeholder exit code.
	for {
		inspect, inspectErr := cli.docker.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
		if inspectErr != nil {
			return 0, fmt.Errorf("exec inspect %q: %w", created.ID, inspectErr)
		}

		if !inspect.Running {
			return inspect.ExitCode, nil
		}

		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("exec run %q: %w", created.ID, ctx.Err())
		case <-time.After(execRunPoll):
		}
	}
}
