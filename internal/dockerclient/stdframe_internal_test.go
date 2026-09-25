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
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// errFrameTooLarge is a payload the frame header's 32-bit length cannot describe.
var errFrameTooLarge = errors.New("frame payload exceeds the 32-bit length field")

// The stream ids of the Engine's multiplexed framing: the first byte of every 8-byte header.
const (
	frameStdout    byte = 1
	frameStderr    byte = 2
	frameSystemErr byte = 3
)

// frameHeaderLen is the multiplexed frame header: one stream byte, three padding bytes, and the
// payload length as a big-endian uint32.
const frameHeaderLen = 8

// frameWriter writes each Write as one multiplexed frame on the given stream, the way the daemon
// frames a non-TTY log stream. It is the tests' own copy rather than the SDK's writer, so what the
// tests feed the demuxer does not depend on which SDK version happens to still ship one.
type frameWriter struct {
	out    io.Writer
	stream byte
}

func newFrameWriter(out io.Writer, stream byte) *frameWriter {
	return &frameWriter{out: out, stream: stream}
}

func (writer *frameWriter) Write(payload []byte) (int, error) {
	size := len(payload)
	if uint64(size) > math.MaxUint32 {
		return 0, errFrameTooLarge
	}

	frame := make([]byte, frameHeaderLen+size)
	frame[0] = writer.stream
	binary.BigEndian.PutUint32(frame[4:frameHeaderLen], uint32(size))
	copy(frame[frameHeaderLen:], payload)

	_, err := writer.out.Write(frame)
	if err != nil {
		return 0, fmt.Errorf("write frame: %w", err)
	}

	return len(payload), nil
}
