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
)

// endingStream reports the context's own error for a read that failed because the context ended.
//
// The SDK closes a stream's body as soon as the request's context is done, so a read racing that
// close fails with the transport's closed-body error rather than with context.Canceled or
// context.DeadlineExceeded. Whoever reads the stream decides what a cancellation means -- the
// clean end of a log view nobody watches any more, the until bound of a service log window -- and
// can only decide it when it is told the read ended because of one. Any other failure, and every
// read while the context is live, is reported as the transport's own.
type endingStream struct {
	body io.ReadCloser
	// ended is the context's Err, held as a function so the stream does not hold the context.
	ended func() error
}

func newEndingStream(ctx context.Context, body io.ReadCloser) *endingStream {
	return &endingStream{body: body, ended: ctx.Err}
}

func (stream *endingStream) Read(p []byte) (int, error) {
	read, err := stream.body.Read(p)

	switch {
	case err == nil:
		return read, nil
	case errors.Is(err, io.EOF):
		// The io.Reader contract: the end of the stream is io.EOF itself, which a bufio.Scanner
		// compares by identity.
		return read, io.EOF
	case stream.ended() != nil:
		return read, fmt.Errorf("read stream: %w", stream.ended())
	default:
		return read, fmt.Errorf("read stream: %w", err)
	}
}

func (stream *endingStream) Close() error {
	err := stream.body.Close()
	if err != nil {
		return fmt.Errorf("close stream: %w", err)
	}

	return nil
}
