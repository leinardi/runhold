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
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
)

const testServiceID = "svcsvcsvcsvcsvcsvcsvcsvc1"

var apiVersionPrefix = regexp.MustCompile(`^/v[0-9.]+`)

// fakeDaemon answers just enough of the Engine API for the service log path, and negotiates
// apiVersion the way a real daemon's /_ping does.
type fakeDaemon struct {
	apiVersion string
	template   swarm.TaskSpec
	tasks      map[string]swarm.Task
	nodes      map[string]swarm.Node
	logs       func(resp http.ResponseWriter, req *http.Request)

	mu         sync.Mutex
	logQueries []url.Values
}

func (daemon *fakeDaemon) ServeHTTP(resp http.ResponseWriter, req *http.Request) {
	path := apiVersionPrefix.ReplaceAllString(req.URL.Path, "")

	switch path {
	case "/_ping":
		resp.Header().Set("Api-Version", daemon.apiVersion)
		_, _ = resp.Write([]byte("OK"))
	case "/services/" + testServiceID:
		writeJSON(
			resp,
			swarm.Service{
				ID:   testServiceID,
				Spec: swarm.ServiceSpec{TaskTemplate: daemon.template},
			},
		)
	case "/services/" + testServiceID + "/logs":
		daemon.mu.Lock()
		daemon.logQueries = append(daemon.logQueries, req.URL.Query())
		daemon.mu.Unlock()

		daemon.logs(resp, req)
	default:
		daemon.serveObject(resp, path)
	}
}

func (daemon *fakeDaemon) serveObject(resp http.ResponseWriter, path string) {
	if taskID, isTask := strings.CutPrefix(path, "/tasks/"); isTask {
		task, ok := daemon.tasks[taskID]
		if ok {
			writeJSON(resp, &task)

			return
		}
	}

	if nodeID, isNode := strings.CutPrefix(path, "/nodes/"); isNode {
		node, ok := daemon.nodes[nodeID]
		if ok {
			writeJSON(resp, &node)

			return
		}
	}

	resp.Header().Set("Content-Type", "application/json")
	resp.WriteHeader(http.StatusNotFound)
	_, _ = resp.Write([]byte(`{"message":"no such object"}`))
}

func writeJSON(resp http.ResponseWriter, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(resp, err.Error(), http.StatusInternalServerError)

		return
	}

	resp.Header().Set("Content-Type", "application/json")
	_, _ = resp.Write(body)
}

func newFakeDaemonClient(t *testing.T, daemon *fakeDaemon) *Client {
	t.Helper()

	srv := httptest.NewServer(daemon)
	t.Cleanup(srv.Close)

	docker, err := client.NewClientWithOpts(
		client.WithHost("tcp://"+srv.Listener.Addr().String()),
		client.WithHTTPClient(srv.Client()),
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	t.Cleanup(func() { _ = docker.Close() })

	return &Client{docker: docker}
}

// TestServiceLogTarget_Framing pins the daemon's own rule: a service's stream is multiplexed
// exactly when it has no TTY, whatever API version was negotiated. Before 1.42 the daemon still
// multiplexed a non-TTY stream and only labeled it raw, so reading it raw would fail every line.
func TestServiceLogTarget_Framing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		apiVersion string
		tty        bool
		want       bool
	}{
		{apiVersion: "1.41", tty: false, want: true},
		{apiVersion: "1.42", tty: false, want: true},
		{apiVersion: "1.41", tty: true, want: false},
		{apiVersion: "1.42", tty: true, want: false},
	}

	for _, tc := range cases {
		daemon := &fakeDaemon{
			apiVersion: tc.apiVersion,
			template:   swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{TTY: tc.tty}},
		}
		cli := newFakeDaemonClient(t, daemon)

		info, err := cli.ServiceLogTarget(t.Context(), testServiceID)
		if err != nil {
			t.Fatalf("api %s tty %t: %v", tc.apiVersion, tc.tty, err)
		}

		if cli.docker.ClientVersion() != tc.apiVersion {
			t.Fatalf("negotiated %s, want %s", cli.docker.ClientVersion(), tc.apiVersion)
		}

		if info.Multiplexed != tc.want {
			t.Errorf(
				"api %s tty %t: multiplexed = %t, want %t",
				tc.apiVersion,
				tc.tty,
				info.Multiplexed,
				tc.want,
			)
		}
	}
}

func TestServiceLogTarget_NoContainerSpec(t *testing.T) {
	t.Parallel()

	cli := newFakeDaemonClient(t, &fakeDaemon{apiVersion: "1.47", template: swarm.TaskSpec{}})

	_, err := cli.ServiceLogTarget(t.Context(), testServiceID)
	if !errors.Is(err, ErrServiceLogsUnsupported) {
		t.Errorf("err = %v, want ErrServiceLogsUnsupported", err)
	}
}

func TestServiceLogTarget_Driver(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		driver       *swarm.Driver
		wantDriver   string
		wantReadable bool
	}{
		"node default": {driver: nil, wantDriver: "", wantReadable: true},
		"empty name":   {driver: &swarm.Driver{}, wantDriver: "", wantReadable: true},
		"readable": {
			driver:       &swarm.Driver{Name: "local"},
			wantDriver:   "local",
			wantReadable: true,
		},
		"forwarding only": {
			driver:       &swarm.Driver{Name: "none"},
			wantDriver:   "none",
			wantReadable: false,
		},
	}

	for name, tc := range cases {
		cli := newFakeDaemonClient(t, &fakeDaemon{
			apiVersion: "1.47",
			template:   swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{}, LogDriver: tc.driver},
		})

		info, err := cli.ServiceLogTarget(t.Context(), testServiceID)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if info.Driver != tc.wantDriver || info.Readable != tc.wantReadable {
			t.Errorf(
				"%s: info = %+v, want driver %q readable %t",
				name,
				info,
				tc.wantDriver,
				tc.wantReadable,
			)
		}
	}
}

func TestResolveTaskAndNodeHostname_ThroughTheEngine(t *testing.T) {
	t.Parallel()

	cli := newFakeDaemonClient(t, &fakeDaemon{
		apiVersion: "1.47",
		tasks:      map[string]swarm.Task{testTaskA: {ID: testTaskA, Slot: 2, NodeID: testNode}},
		nodes: map[string]swarm.Node{
			testNode: {ID: testNode, Description: swarm.NodeDescription{Hostname: "manager-1"}},
		},
	})

	slot, nodeID, err := cli.ResolveTask(t.Context(), testTaskA)
	if err != nil || slot != 2 || nodeID != testNode {
		t.Errorf("ResolveTask = %d, %q, %v; want 2, %q, nil", slot, nodeID, err, testNode)
	}

	host, err := cli.NodeHostname(t.Context(), testNode)
	if err != nil || host != "manager-1" {
		t.Errorf("NodeHostname = %q, %v; want manager-1", host, err)
	}

	// A task gone past Swarm's history retention is a not-found the attributor falls back on.
	_, _, err = cli.ResolveTask(t.Context(), testTaskB)
	if !cerrdefs.IsNotFound(err) {
		t.Errorf("ResolveTask(gone) err = %v, want a not-found", err)
	}
}

// TestStreamServiceLogs_ThroughTheEngine drives the real SDK call: what is asked of the daemon,
// and how a followed stream ends once until has passed -- through net/http's own cancellation,
// whose error is what the until translation has to recognize.
func TestStreamServiceLogs_ThroughTheEngine(t *testing.T) {
	t.Parallel()

	line := serviceLine(
		time.Now().UTC().Format(time.RFC3339Nano),
		serviceDetails(testTaskA, testNode),
		"hello",
	)
	daemon := &fakeDaemon{
		apiVersion: "1.47",
		tasks:      map[string]swarm.Task{testTaskA: {ID: testTaskA, Slot: 1, NodeID: testNode}},
		nodes: map[string]swarm.Node{
			testNode: {ID: testNode, Description: swarm.NodeDescription{Hostname: "manager-1"}},
		},
		logs: func(resp http.ResponseWriter, req *http.Request) {
			resp.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
			_, _ = resp.Write([]byte(line + "\n"))

			flushErr := http.NewResponseController(resp).Flush()
			if flushErr != nil {
				t.Errorf("flush: %v", flushErr)
			}

			// A followed stream stays open until the client goes away.
			<-req.Context().Done()
		},
	}
	cli := newFakeDaemonClient(t, daemon)

	var col collected

	opts := ServiceLogOptions{
		Tail:   "7",
		Since:  "1700000000",
		Follow: true,
		Until:  time.Now().Add(100 * time.Millisecond),
	}

	err := cli.StreamServiceLogs(
		t.Context(),
		testServiceID,
		opts,
		ServiceLogInfo{Readable: true},
		col.chunk,
	)
	if err != nil {
		t.Fatalf("err = %v, want nil once until has passed", err)
	}

	lines := col.all()
	if len(lines) != 1 || lines[0].Line != "hello" || lines[0].Slot != 1 ||
		lines[0].Node != "manager-1" ||
		lines[0].TS != "" {
		t.Errorf("lines = %+v, want one attributed line with no TS", lines)
	}

	daemon.mu.Lock()
	defer daemon.mu.Unlock()

	if len(daemon.logQueries) != 1 {
		t.Fatalf("log requests = %d, want 1", len(daemon.logQueries))
	}

	query := daemon.logQueries[0]
	for key, want := range map[string]string{
		"timestamps": "1", "details": "1", "follow": "1", "tail": "7", "since": "1700000000",
		"stdout": "1", "stderr": "1",
	} {
		if query.Get(key) != want {
			t.Errorf("query %s = %q, want %q", key, query.Get(key), want)
		}
	}

	if query.Has("until") {
		t.Errorf("query carries until %q; the daemon ignores it for services", query.Get("until"))
	}
}
