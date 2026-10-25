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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/swarm"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// The SDK closes a stream's body when its context ends, so a read that loses that race fails with
// a closed-body error rather than the context's own. These tests end a live stream by canceling
// its context and require the context's error back, which is what tells a closed log view and a
// reached until bound apart from a broken stream.

// holdingEngine answers path with a stream that says one thing and then stays open until the
// client goes away, as a followed log or a stats sample in progress does. The channel closes once
// the stream has started.
func holdingEngine(
	t *testing.T,
	path, contentType string,
	write func(io.Writer),
) (cli *Client, started <-chan struct{}) {
	t.Helper()

	opened := make(chan struct{})

	var once sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/_ping") {
			resp.Header().Set("Api-Version", fixtureAPIVersion)
			_, _ = resp.Write([]byte("OK"))

			return
		}

		if apiVersionPrefix.ReplaceAllString(req.URL.Path, "") != path {
			http.NotFound(resp, req)

			return
		}

		resp.Header().Set("Content-Type", contentType)
		resp.WriteHeader(http.StatusOK)
		write(resp)

		_ = http.NewResponseController(resp).Flush()

		once.Do(func() { close(opened) })

		<-req.Context().Done()
	}))
	t.Cleanup(srv.Close)

	cli, err := NewWithHost("tcp://" + srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	t.Cleanup(func() { _ = cli.Close() })

	return cli, opened
}

func TestStreamContainerLogs_CancelledReturnsContextError(t *testing.T) {
	t.Parallel()

	cli, _ := holdingEngine(t, "/containers/"+pinContainerID+"/logs",
		"application/vnd.docker.multiplexed-stream", func(out io.Writer) {
			_, _ = newFrameWriter(out, frameStdout).Write([]byte("hello\n"))
		})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := cli.StreamContainerLogs(ctx, pinContainerID, LogStreamOptions{Follow: true},
		func([]wire.LogLine) error {
			cancel()

			return nil
		})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's own cancellation", err)
	}
}

func TestStreamServiceLogs_CancelledReturnsContextError(t *testing.T) {
	t.Parallel()

	line := serviceLine(
		time.Now().UTC().Format(time.RFC3339Nano),
		serviceDetails(testTaskA, testNode),
		"hello",
	)
	daemon := &fakeDaemon{
		apiVersion: fixtureAPIVersion,
		tasks:      map[string]swarm.Task{testTaskA: {ID: testTaskA, Slot: 1, NodeID: testNode}},
		nodes: map[string]swarm.Node{
			testNode: {ID: testNode, Description: swarm.NodeDescription{Hostname: "manager-1"}},
		},
		logs: func(resp http.ResponseWriter, req *http.Request) {
			resp.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
			_, _ = resp.Write([]byte(line + "\n"))
			_ = http.NewResponseController(resp).Flush()

			<-req.Context().Done()
		},
	}
	cli := newFakeDaemonClient(t, daemon)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	err := cli.StreamServiceLogs(ctx, testServiceID, ServiceLogOptions{Follow: true},
		ServiceLogInfo{Readable: true},
		func([]wire.LogLine) error {
			cancel()

			return nil
		})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's own cancellation", err)
	}
}

func TestContainerStats_CancelledReturnsContextError(t *testing.T) {
	t.Parallel()

	// The headers arrive and the sample never does: the daemon is still collecting its two cycles.
	cli, started := holdingEngine(t, "/containers/"+pinContainerID+"/stats", "application/json",
		func(io.Writer) {})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	sample := make(chan ContainerStats, 1)

	go func() { sample <- cli.sampleContainer(ctx, pinContainerID, AccountingConfirmed) }()

	// Canceled with the response under way, so the body is what the cancellation closes.
	<-started
	cancel()

	got := <-sample
	if !strings.Contains(got.Err, context.Canceled.Error()) {
		t.Errorf("sample error = %q, want the context's own cancellation", got.Err)
	}

	_, err := cli.ContainerStats(ctx, []string{pinContainerID})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's own cancellation", err)
	}
}

// failingBody is a body whose every read fails the way a body closed under it does.
type failingBody struct{}

var errClosedBody = errors.New("http: read on closed response body")

func (failingBody) Read([]byte) (int, error) { return 0, errClosedBody }

func (failingBody) Close() error { return nil }

type eofBody struct{}

func (eofBody) Read([]byte) (int, error) { return 0, io.EOF }

func (eofBody) Close() error { return nil }

func TestEndingStream(t *testing.T) {
	t.Parallel()

	live := t.Context()

	ended, cancel := context.WithCancel(t.Context())
	cancel()

	deadline, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	t.Cleanup(stop)

	contexts := map[string]context.Context{"live": live, "ended": ended, "deadline": deadline}

	cases := []struct {
		name string
		ctx  string
		body io.ReadCloser
		want error
	}{
		{
			name: "a failure while the context is live is the transport's", ctx: "live",
			body: failingBody{}, want: errClosedBody,
		},
		{
			name: "a failure after cancellation is the cancellation", ctx: "ended",
			body: failingBody{}, want: context.Canceled,
		},
		{
			name: "a failure past a deadline is the deadline", ctx: "deadline",
			body: failingBody{}, want: context.DeadlineExceeded,
		},
		{
			name: "the end of the stream is io.EOF itself", ctx: "ended",
			body: eofBody{}, want: io.EOF,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := newEndingStream(contexts[tc.ctx], tc.body).Read(make([]byte, 1))

			// A bufio.Scanner compares the end of a stream by identity, so a wrapped EOF would
			// read as a failure: the text is what tells the two apart.
			if errors.Is(tc.want, io.EOF) {
				if !errors.Is(err, io.EOF) || err.Error() != io.EOF.Error() {
					t.Errorf("err = %v, want io.EOF itself", err)
				}

				return
			}

			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
