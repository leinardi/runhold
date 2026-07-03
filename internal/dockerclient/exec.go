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
	"fmt"
	"io"
	"log/slog"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"

	"github.com/leinardi/runhold/internal/logger"
)

// ExecOptions configures a container exec session.
type ExecOptions struct {
	Cmd  []string
	Cols uint
	Rows uint
}

// execStream is a raw, bidirectional TTY connection to a running exec process.
// TTY mode multiplexes stdout/stderr into a single stream, so unlike StreamContainerLogs
// there is no stdcopy demux here.
type execStream struct {
	reader io.Reader
	writer io.Writer
	hijack types.HijackedResponse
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
	created, err := cli.docker.ContainerExecCreate(ctx, containerID, container.ExecOptions{
		Cmd:          opts.Cmd,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Tty:          true,
	})
	if err != nil {
		return nil, "", fmt.Errorf("exec create %q: %w", containerID, err)
	}

	attached, err := cli.docker.ContainerExecAttach(ctx, created.ID, container.ExecAttachOptions{
		Tty: true,
	})
	if err != nil {
		return nil, "", fmt.Errorf("exec attach %q: %w", created.ID, err)
	}

	// Best-effort: a process that exits immediately (e.g. a short custom command) can race
	// past this resize before Docker's exec instance is ready to be sized, failing with
	// "cannot resize a stopped container" even though the exec itself started successfully.
	// Sizing only matters for a live interactive process, so a resize failure must not abort
	// the session.
	resizeErr := cli.docker.ContainerExecResize(ctx, created.ID, container.ResizeOptions{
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
		hijack: attached,
	}

	return stream, created.ID, nil
}

// ContainerExecResize resizes the TTY of an active exec session.
func (cli *Client) ContainerExecResize(ctx context.Context, execID string, cols, rows uint) error {
	err := cli.docker.ContainerExecResize(ctx, execID, container.ResizeOptions{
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
	inspect, err := cli.docker.ContainerExecInspect(ctx, execID)
	if err != nil {
		return false, 0, fmt.Errorf("exec inspect %q: %w", execID, err)
	}

	return inspect.Running, inspect.ExitCode, nil
}
