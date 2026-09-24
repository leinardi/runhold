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

	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	defaultLogTail   = "100"
	logReadBufSize   = 32 * 1024
	logChunkMaxLines = 100
)

// LogStreamOptions configures a log stream request.
type LogStreamOptions struct {
	Tail       string // number of lines from end, or "all"; empty = "100"
	Follow     bool
	Timestamps bool
	Since      string // RFC3339; empty = unbounded
	Until      string // RFC3339; empty = unbounded
}

// readableLogDrivers lists logging drivers whose output the Engine API can read
// back via ContainerLogs. Drivers outside this set (e.g. "none", "syslog",
// "fluentd") forward output elsewhere and reject log reads.
var readableLogDrivers = map[string]bool{
	"json-file": true,
	"local":     true,
	"journald":  true,
}

// ContainerLogDriver returns the logging driver configured for containerID and
// whether the Engine API can read its output back via ContainerLogs.
func (cli *Client) ContainerLogDriver(
	ctx context.Context,
	containerID string,
) (driver string, readable bool, err error) {
	info, err := cli.docker.ContainerInspect(ctx, containerID)
	if err != nil {
		return "", false, fmt.Errorf("inspect container %q: %w", containerID, err)
	}

	if info.HostConfig == nil {
		return "", true, nil
	}

	driver = info.HostConfig.LogConfig.Type

	return driver, readableLogDrivers[driver], nil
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
		Since:      opts.Since,
		Until:      opts.Until,
	})
	if err != nil {
		return fmt.Errorf("container logs %q: %w", containerID, err)
	}

	defer logReader.Close()

	return demuxLogs(logReader, opts.Timestamps, chunkFn)
}

// logFlushInterval is the maximum time a partial batch waits before being flushed.
// Without a timer flush, lines accumulate until logChunkMaxLines is reached. With
// Follow=true and few log lines (e.g. quiet nginx), the batch never fills and no
// chunk is delivered until the stream ends.
const logFlushInterval = 50 * time.Millisecond

// demuxLogs reads Docker multiplexed stream, strips the 8-byte mux header,
// and delivers lines in chunks via chunkFn. timestamps says whether the daemon was asked to
// prefix each line with its timestamp.
func demuxLogs(reader io.Reader, timestamps bool, chunkFn LogChunkFn) error {
	stdoutPR, stdoutPW := io.Pipe()
	stderrPR, stderrPW := io.Pipe()

	go func() {
		_, copyErr := stdcopy.StdCopy(stdoutPW, stderrPW, reader)
		stdoutPW.CloseWithError(copyErr)
		stderrPW.CloseWithError(copyErr)
	}()

	lineCh := make(chan wire.LogLine, logReadBufSize)

	var (
		scanWG    sync.WaitGroup
		scanErrMu sync.Mutex
		scanErr   error
	)

	recordScanErr := func(err error) {
		if err == nil {
			return
		}

		scanErrMu.Lock()
		defer scanErrMu.Unlock()

		if scanErr == nil {
			scanErr = err
		}
	}

	scanWG.Add(2)

	go func() {
		defer scanWG.Done()

		recordScanErr(scanLines(stdoutPR, "stdout", timestamps, lineCh))
	}()

	go func() {
		defer scanWG.Done()

		recordScanErr(scanLines(stderrPR, "stderr", timestamps, lineCh))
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
				flushErr := flush()
				if flushErr != nil {
					return flushErr
				}

				scanErrMu.Lock()
				finalErr := scanErr
				scanErrMu.Unlock()

				return finalErr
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

// scanLines returns the scanner's error (if any) instead of just logging it, so demuxLogs can
// distinguish a genuine stream failure (e.g. a stdcopy demux error surfaced through the pipe by
// CloseWithError) from a normal end of stream — a caller that ignores this would report every
// log-transport error to the browser as a clean "eof".
//
// A timestamp prefix is split off only when the daemon was asked for timestamps: with them off,
// an application line that happens to start with an RFC3339 time is the application's own text.
func scanLines(reader io.Reader, stream string, timestamps bool, lineCh chan<- wire.LogLine) error {
	scanner := bufio.NewScanner(reader)

	for scanner.Scan() {
		text := scanner.Text()

		var lineTS string

		if timestamps {
			lineTS, text = splitLogTimestamp(text)
		}

		lineCh <- wire.LogLine{TS: lineTS, Stream: stream, Line: text}
	}

	scanErr := scanner.Err()
	if scanErr != nil {
		logger.L().Warn("log scan error",
			slog.String("stream", stream),
			slog.String("err", scanErr.Error()),
		)

		return fmt.Errorf("scan %s: %w", stream, scanErr)
	}

	return nil
}

// splitLogTimestamp splits the "2006-01-02T15:04:05.999999999Z " prefix Docker prepends when
// timestamps are requested. A line whose first word does not parse as RFC3339Nano is returned
// whole with an empty timestamp.
func splitLogTimestamp(text string) (lineTS, rest string) {
	prefix, after, found := strings.Cut(text, " ")
	if !found {
		return "", text
	}

	_, parseErr := time.Parse(time.RFC3339Nano, prefix)
	if parseErr != nil {
		return "", text
	}

	return prefix, after
}
