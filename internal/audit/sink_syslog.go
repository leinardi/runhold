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

package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

// errSyslogShortWrite marks a successful Write() that didn't write the whole message — a
// delivery failure that returns no error is otherwise indistinguishable from a healthy send.
var errSyslogShortWrite = errors.New("short write")

const (
	syslogTag = "runhold-audit"
	// syslogPriority is facility daemon (3) × 8 + severity info (6) = 30, per RFC 3164.
	syslogPriority   = 30
	syslogNetworkUDP = "udp"
	syslogNetworkTCP = "tcp"
)

// syslogSink writes each audit event as a JSON-bodied RFC 3164 message to a remote syslog daemon
// over udp:// or tcp://. Dialing and writing honor the delivery context's deadline, so a stalled
// collector cannot block the worker (and therefore Close) indefinitely.
type syslogSink struct {
	network  string
	raddr    string
	hostname string
	mu       sync.Mutex
	conn     net.Conn
}

func newSyslogSink(cfg *config.AuditSinkConfig) (*syslogSink, error) {
	network, raddr, err := parseSyslogAddress(cfg.Address)
	if err != nil {
		return nil, err
	}

	hostname, hostErr := os.Hostname()
	if hostErr != nil || hostname == "" {
		hostname = "runhold"
	}

	return &syslogSink{network: network, raddr: raddr, hostname: hostname}, nil
}

// parseSyslogAddress splits an address like "udp://host:514" into a network and remote address.
func parseSyslogAddress(address string) (network, raddr string, err error) {
	scheme, remainder, found := strings.Cut(address, "://")
	if !found || remainder == "" {
		return "", "", fmt.Errorf( //nolint:err113 // dynamic value from user config
			"audit syslog sink: address %q must be of the form udp://host:port or tcp://host:port",
			address,
		)
	}

	switch scheme {
	case syslogNetworkUDP, syslogNetworkTCP:
		return scheme, remainder, nil
	default:
		return "", "", fmt.Errorf( //nolint:err113 // dynamic value from user config
			"audit syslog sink: address %q: scheme must be udp or tcp",
			address,
		)
	}
}

func (*syslogSink) Name() string { return sinkTypeSyslog }

func (s *syslogSink) Target() string { return s.network + "://" + s.raddr }

func (s *syslogSink) Deliver(ctx context.Context, evt *Event) error {
	body, err := json.Marshal(newSinkPayload(evt))
	if err != nil {
		return fmt.Errorf("marshal audit syslog payload: %w", err)
	}

	msg := s.format(body)

	s.mu.Lock()
	defer s.mu.Unlock()

	conn, err := s.connLocked(ctx)
	if err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetWriteDeadline(deadline)
	}

	// Canceling ctx alone does not stop a Write already blocked on a full socket buffer: only a
	// deadline does, since net.Conn deadlines apply to pending I/O. So ctx ending moves the write
	// deadline into the past, which fails the Write, and the broken connection is dropped below.
	// Registered after the deadline above, which it must not be overwritten by.
	stopInterrupt := context.AfterFunc(ctx, func() {
		_ = conn.SetWriteDeadline(time.Unix(1, 0))
	})
	defer stopInterrupt()

	n, err := conn.Write([]byte(msg))
	if err == nil && n != len(msg) {
		// A short write with no error is still a delivery failure: the record on the wire is
		// truncated. Without this check it would be marked healthy and never retried.
		err = fmt.Errorf("%w: wrote %d of %d bytes", errSyslogShortWrite, n, len(msg))
	}

	if err != nil {
		// Drop the connection so the next attempt redials.
		_ = conn.Close()
		s.conn = nil

		return fmt.Errorf("write audit syslog %s: %w", s.Target(), err)
	}

	return nil
}

// format builds an RFC 3164 syslog line. TCP transports get a trailing newline for octet framing.
func (s *syslogSink) format(body []byte) string {
	timestamp := time.Now().Format(time.Stamp)
	msg := fmt.Sprintf("<%d>%s %s %s: %s", syslogPriority, timestamp, s.hostname, syslogTag, body)

	if s.network == syslogNetworkTCP {
		msg += "\n"
	}

	return msg
}

// connLocked returns a connected socket, dialing lazily with the context's deadline. Callers hold mu.
func (s *syslogSink) connLocked(ctx context.Context) (net.Conn, error) {
	if s.conn != nil {
		return s.conn, nil
	}

	var dialer net.Dialer

	conn, err := dialer.DialContext(ctx, s.network, s.raddr)
	if err != nil {
		return nil, fmt.Errorf("dial syslog %s: %w", s.Target(), err)
	}

	s.conn = conn

	return conn, nil
}
