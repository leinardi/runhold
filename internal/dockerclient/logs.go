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

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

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
	inspected, err := cli.docker.ContainerInspect(
		ctx,
		containerID,
		client.ContainerInspectOptions{},
	)
	if err != nil {
		return "", false, fmt.Errorf("inspect container %q: %w", containerID, err)
	}

	info := &inspected.Container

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

	body, err := cli.docker.ContainerLogs(ctx, containerID, client.ContainerLogsOptions{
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

	logReader := newEndingStream(ctx, body)

	defer func() { _ = logReader.Close() }()

	return demuxLogs(logReader, containerLineParser(opts.Timestamps), chunkFn)
}

// logFlushInterval is the maximum time a partial batch waits before being flushed.
// Without a timer flush, lines accumulate until logChunkMaxLines is reached. With
// Follow=true and few log lines (e.g. quiet nginx), the batch never fills and no
// chunk is delivered until the stream ends.
const logFlushInterval = 50 * time.Millisecond

// logLineParser turns one scanned line into the lines that are sent -- none when it is dropped,
// several when it held more than one message -- or fails the whole stream. It runs on the scanner
// goroutines -- two at once for a multiplexed stream -- so it must hold no state shared between
// calls.
type logLineParser func(text, stream string) ([]wire.LogLine, error)

// containerLineParser is the container path's parser. A timestamp prefix is split off only when
// the daemon was asked for timestamps: with them off, an application line that happens to start
// with an RFC3339 time is the application's own text.
func containerLineParser(timestamps bool) logLineParser {
	return func(text, stream string) ([]wire.LogLine, error) {
		var lineTS string

		if timestamps {
			lineTS, text = splitLogTimestamp(text)
		}

		return []wire.LogLine{{TS: lineTS, Stream: stream, Line: text}}, nil
	}
}

// firstError keeps the first non-nil error any scanner reports, so a failure that cascades
// through the other pipe is not what the caller sees.
type firstError struct {
	mu  sync.Mutex
	err error
}

func (first *firstError) record(err error) {
	if err == nil {
		return
	}

	first.mu.Lock()
	defer first.mu.Unlock()

	if first.err == nil {
		first.err = err
	}
}

func (first *firstError) get() error {
	first.mu.Lock()
	defer first.mu.Unlock()

	return first.err
}

// demuxLogs reads Docker multiplexed stream, strips the 8-byte mux header,
// and delivers lines in chunks via chunkFn.
func demuxLogs(reader io.Reader, parse logLineParser, chunkFn LogChunkFn) error {
	stdoutPR, stdoutPW := io.Pipe()
	stderrPR, stderrPW := io.Pipe()

	go func() {
		_, copyErr := stdcopy.StdCopy(stdoutPW, stderrPW, reader)
		stdoutPW.CloseWithError(copyErr)
		stderrPW.CloseWithError(copyErr)
	}()

	lineCh := make(chan wire.LogLine, logReadBufSize)
	done := make(chan struct{})

	defer close(done)

	var (
		scanWG  sync.WaitGroup
		scanErr firstError
	)

	// A scanner that fails -- a line that does not parse -- closes both pipes with its error. On a
	// quiet followed stream StdCopy sits in Read and may never write to either pipe again, so
	// waiting for it to notice would leave the other scanner, and the stream, open forever.
	// Closing the writers instead lets each scanner hand over the lines it has already buffered
	// and stop, and lineCh closes the ordinary way with nothing lost. The caller's deferred Close
	// of the reader is what releases StdCopy.
	scan := func(pipeReader *io.PipeReader, stream string) {
		defer scanWG.Done()

		err := scanLines(pipeReader, stream, parse, lineCh, done)
		scanErr.record(err)

		if err != nil {
			stdoutPW.CloseWithError(err)
			stderrPW.CloseWithError(err)
		}

		pipeReader.CloseWithError(err)
	}

	scanWG.Add(2)

	go scan(stdoutPR, "stdout")
	go scan(stderrPR, "stderr")

	go func() {
		scanWG.Wait()
		close(lineCh)
	}()

	return deliverLines(lineCh, chunkFn, &scanErr)
}

// rawLogs reads a stream the daemon did not multiplex -- a TTY service's -- where stdout and
// stderr arrive as one undivided byte stream, so every line is reported as stdout. It must never
// go through stdcopy: a raw line's first bytes would be read as a frame header.
func rawLogs(reader io.Reader, parse logLineParser, chunkFn LogChunkFn) error {
	lineCh := make(chan wire.LogLine, logReadBufSize)
	done := make(chan struct{})

	defer close(done)

	var scanErr firstError

	go func() {
		scanErr.record(scanLines(reader, "stdout", parse, lineCh, done))
		close(lineCh)
	}()

	return deliverLines(lineCh, chunkFn, &scanErr)
}

// deliverLines batches lines into chunks for chunkFn until the scanners close lineCh, then
// returns the first scanner error. It always waits for lineCh to close, so every line a scanner
// took off the stream before a failure is delivered. It is the only goroutine that calls chunkFn.
func deliverLines(lineCh <-chan wire.LogLine, chunkFn LogChunkFn, scanErr *firstError) error {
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

				return scanErr.get()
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
// log-transport error to the browser as a clean "eof". A parse error stops the scan and is
// returned as it is. done closes when nobody reads lineCh any more.
func scanLines(
	reader io.Reader,
	stream string,
	parse logLineParser,
	lineCh chan<- wire.LogLine,
	done <-chan struct{},
) error {
	scanner := bufio.NewScanner(reader)

	for scanner.Scan() {
		lines, parseErr := parse(scanner.Text(), stream)
		if parseErr != nil {
			return parseErr
		}

		for _, line := range lines {
			select {
			case lineCh <- line:
			case <-done:
				return nil
			}
		}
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
