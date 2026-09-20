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

package pprofserve_test

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/pprofserve"
	"github.com/leinardi/runhold/internal/testsync"
)

func TestValidateAddr(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		addr string
		// wantErr is the sentinel the address must be refused with; nil with malformed set means
		// refused by net.SplitHostPort, which has no sentinel; nil with neither means accepted.
		wantErr   error
		malformed bool
	}{
		{name: "loopback ipv4", addr: "127.0.0.1:6060"},
		{name: "loopback ipv6", addr: "[::1]:6060"},
		{name: "loopback ipv4 other than one", addr: "127.0.0.2:6060"},
		{
			name:    "wildcard host",
			addr:    ":6060",
			wantErr: pprofserve.ErrHostRequired,
		},
		{
			name:    "all interfaces ipv4",
			addr:    "0.0.0.0:6060",
			wantErr: pprofserve.ErrHostNotLoopback,
		},
		{
			name:    "all interfaces ipv6",
			addr:    "[::]:6060",
			wantErr: pprofserve.ErrHostNotLoopback,
		},
		{
			name:    "routable host",
			addr:    "192.168.1.10:6060",
			wantErr: pprofserve.ErrHostNotLoopback,
		},
		{
			// A name is refused rather than resolved: what "localhost" points at is the host's
			// business, and resolving it would make the guarantee depend on /etc/hosts.
			name:    "hostname",
			addr:    "localhost:6060",
			wantErr: pprofserve.ErrHostNotIP,
		},
		{
			name:    "empty port",
			addr:    "127.0.0.1:",
			wantErr: pprofserve.ErrPortInvalid,
		},
		{
			name:    "port zero",
			addr:    "127.0.0.1:0",
			wantErr: pprofserve.ErrPortInvalid,
		},
		{
			name:    "port out of range",
			addr:    "127.0.0.1:99999",
			wantErr: pprofserve.ErrPortInvalid,
		},
		{
			name:    "non-numeric port",
			addr:    "127.0.0.1:http",
			wantErr: pprofserve.ErrPortInvalid,
		},
		{name: "bare port", addr: "6060", malformed: true},
		{name: "no port", addr: "127.0.0.1", malformed: true},
		{name: "extra colon segment", addr: "127.0.0.1:6060:1", malformed: true},
		{name: "empty", addr: "", malformed: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := pprofserve.ValidateAddr(tc.addr)

			switch {
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
			case tc.malformed:
				// Rejected by net.SplitHostPort itself, which has no sentinel to match on; what
				// matters is that none of these forms is accepted.
				require.Error(t, err)
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestStartRefusesInvalidAddress(t *testing.T) {
	t.Parallel()

	err := pprofserve.Start(t.Context(), "0.0.0.0:6060")

	require.ErrorIs(t, err, pprofserve.ErrHostNotLoopback)
}

func TestStartFromEnvDoesNothingWhenUnset(t *testing.T) {
	t.Setenv(pprofserve.AddrEnv, "")

	require.NoError(t, pprofserve.StartFromEnv(t.Context()))
}

func TestStartFromEnvReportsAnInvalidAddress(t *testing.T) {
	t.Setenv(pprofserve.AddrEnv, "example.com:6060")

	require.ErrorIs(t, pprofserve.StartFromEnv(t.Context()), pprofserve.ErrHostNotIP)
}

func TestStartServesAndStopsWithTheContext(t *testing.T) {
	t.Parallel()

	addr := freeLoopbackAddr(t.Context(), t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	require.NoError(t, pprofserve.Start(ctx, addr))

	url := "http://" + addr + "/debug/pprof/cmdline"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: 5 * time.Second}

	resp, err := client.Do(req)
	require.NoError(t, err)

	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	cancel()

	dialer := net.Dialer{Timeout: time.Second}

	testsync.WaitFor(t, 5*time.Second, "the pprof listener to stop accepting", func() bool {
		conn, dialErr := dialer.DialContext(t.Context(), "tcp", addr)
		if dialErr != nil {
			return true
		}

		_ = conn.Close()

		return false
	})
}

// freeLoopbackAddr returns a loopback address nothing is listening on.
//
// Asking the kernel for a port and then releasing it is the only way to name one in advance:
// Start takes the address it is told to bind, because that is what an operator passes it. The
// window between the close and the bind is inherent to that, and is why this is a helper with a
// comment rather than a line inside each test.
func freeLoopbackAddr(ctx context.Context, tb testing.TB) string {
	tb.Helper()

	var listenCfg net.ListenConfig

	listener, err := listenCfg.Listen(ctx, "tcp", "127.0.0.1:0")
	require.NoError(tb, err)

	addr := listener.Addr().String()
	require.NoError(tb, listener.Close())

	return addr
}
