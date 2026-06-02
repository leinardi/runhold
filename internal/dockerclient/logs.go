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

package dockerclient

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"

	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

const (
	defaultLogTail   = "100"
	logReadBufSize   = 32 * 1024
	logChunkMaxLines = 100
)

// LogStreamOptions configures a log stream request.
type LogStreamOptions struct {
	Tail       string // number of lines from end; empty = "100"
	Follow     bool
	Timestamps bool
}

// LogChunkFn is called for each batch of log lines. If it returns an error, streaming stops.
type LogChunkFn func(lines []wire.LogLine) error

// StreamContainerLogs streams container logs, invoking chunkFn for each batch.
// Docker mux 8-byte header is stripped via stdcopy.
func (cli *Client) StreamContainerLogs(
	ctx context.Context,
	containerID string,
	opts LogStreamOptions,
	chunkFn LogChunkFn,
) error {
	tail := opts.Tail
	if tail == "" {
		tail = defaultLogTail
	}

	logReader, err := cli.docker.ContainerLogs(ctx, containerID, container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     opts.Follow,
		Timestamps: opts.Timestamps,
		Tail:       tail,
	})
	if err != nil {
		return fmt.Errorf("container logs %q: %w", containerID, err)
	}

	defer logReader.Close()

	return demuxLogs(logReader, chunkFn)
}

// logFlushInterval is the maximum time a partial batch waits before being flushed.
// Without a timer flush, lines accumulate until logChunkMaxLines is reached. With
// Follow=true and few log lines (e.g. quiet nginx), the batch never fills and no
// chunk is delivered until the stream ends.
const logFlushInterval = 50 * time.Millisecond

// demuxLogs reads Docker multiplexed stream, strips the 8-byte mux header,
// and delivers lines in chunks via chunkFn.
func demuxLogs(reader io.Reader, chunkFn LogChunkFn) error {
	stdoutPR, stdoutPW := io.Pipe()
	stderrPR, stderrPW := io.Pipe()

	go func() {
		_, copyErr := stdcopy.StdCopy(stdoutPW, stderrPW, reader)
		stdoutPW.CloseWithError(copyErr)
		stderrPW.CloseWithError(copyErr)
	}()

	lineCh := make(chan wire.LogLine, logReadBufSize)

	var scanWG sync.WaitGroup

	scanWG.Add(2)

	go func() {
		defer scanWG.Done()

		scanLines(stdoutPR, "stdout", lineCh)
	}()

	go func() {
		defer scanWG.Done()

		scanLines(stderrPR, "stderr", lineCh)
	}()

	go func() {
		scanWG.Wait()
		close(lineCh)
	}()

	ticker := time.NewTicker(logFlushInterval)
	defer ticker.Stop()

	var batch []wire.LogLine

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}

		err := chunkFn(batch)
		batch = batch[:0]

		return err
	}

	for {
		select {
		case line, ok := <-lineCh:
			if !ok {
				return flush()
			}

			batch = append(batch, line)

			if len(batch) >= logChunkMaxLines {
				flushErr := flush()
				if flushErr != nil {
					return flushErr
				}
			}
		case <-ticker.C:
			flushErr := flush()
			if flushErr != nil {
				return flushErr
			}
		}
	}
}

func scanLines(reader io.Reader, stream string, lineCh chan<- wire.LogLine) {
	scanner := bufio.NewScanner(reader)

	for scanner.Scan() {
		text := scanner.Text()

		var lineTS string

		// Docker timestamps are prepended as "2006-01-02T15:04:05.999999999Z " when enabled.
		if len(text) > 30 && strings.Contains(text[:35], "T") {
			parts := strings.SplitN(text, " ", 2)
			if len(parts) == 2 {
				_, parseErr := time.Parse(time.RFC3339Nano, parts[0])
				if parseErr == nil {
					lineTS = parts[0]
					text = parts[1]
				}
			}
		}

		lineCh <- wire.LogLine{TS: lineTS, Stream: stream, Line: text}
	}

	scanErr := scanner.Err()
	if scanErr != nil {
		logger.L().Warn("log scan error",
			slog.String("stream", stream),
			slog.String("err", scanErr.Error()),
		)
	}
}
