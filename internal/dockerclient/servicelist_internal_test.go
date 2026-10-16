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
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// rawServiceListBody is a service list as an API 1.47 daemon sends it: one service on the current
// field, one on the deprecated top-level one, and one mid-rollout whose previous spec named a
// network the current one no longer does.
const rawServiceListBody = `[
  {
    "ID": "svc-current",
    "Version": {"Index": 7},
    "Spec": {
      "Name": "current",
      "TaskTemplate": {
        "ContainerSpec": {"Image": "nginx:1.27"},
        "Networks": [{"Target": "net-current"}]
      },
      "Mode": {"Replicated": {"Replicas": 1}}
    },
    "Endpoint": {"VirtualIPs": [{"NetworkID": "net-current", "Addr": "10.0.1.2/24"}]},
    "ServiceStatus": {"RunningTasks": 1, "DesiredTasks": 1, "CompletedTasks": 0}
  },
  {
    "ID": "svc-legacy",
    "Version": {"Index": 8},
    "Spec": {
      "Name": "legacy",
      "TaskTemplate": {"ContainerSpec": {"Image": "nginx:1.27"}},
      "Mode": {"Replicated": {"Replicas": 1}},
      "Networks": [{"Target": "net-legacy"}]
    },
    "Endpoint": {},
    "ServiceStatus": {"RunningTasks": 1, "DesiredTasks": 1, "CompletedTasks": 0}
  },
  {
    "ID": "svc-rolling",
    "Version": {"Index": 9},
    "Spec": {
      "Name": "rolling",
      "TaskTemplate": {"ContainerSpec": {"Image": "nginx:1.28"}},
      "Mode": {"Replicated": {"Replicas": 2}}
    },
    "PreviousSpec": {
      "Name": "rolling",
      "TaskTemplate": {"ContainerSpec": {"Image": "nginx:1.27"}},
      "Mode": {"Replicated": {"Replicas": 2}},
      "Networks": [{"Target": "net-previous"}]
    },
    "Endpoint": {},
    "UpdateStatus": {"State": "updating", "Message": "update in progress"},
    "ServiceStatus": {"RunningTasks": 2, "DesiredTasks": 2, "CompletedTasks": 0}
  }
]`

func serviceListRoutes(body string) map[string]cannedResponse {
	return map[string]cannedResponse{"GET /services": jsonResponse(body)}
}

// TestListServices_OneRequestAfterNegotiation: the raw list costs what the SDK's list cost -- one
// request per call -- and negotiates the version once, not once per call.
func TestListServices_OneRequestAfterNegotiation(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(t, serviceListRoutes(rawServiceListBody))

	for range 3 {
		_, err := cli.ListServices(t.Context())
		if err != nil {
			t.Fatalf("list services: %v", err)
		}
	}

	assertWire(t, engine,
		"GET /services?status=true",
		"GET /services?status=true",
		"GET /services?status=true",
	)

	// The SDK pings with HEAD and does not fall back to GET when HEAD answers 200.
	if pings := engine.pingCount(); pings != 1 {
		t.Errorf("pings = %d, want 1", pings)
	}
}

// TestListServices_FailedNegotiationIsRetried: a ping that fails leaves the version unsettled, so
// the next call negotiates again instead of listing at a version nobody agreed on.
func TestListServices_FailedNegotiationIsRetried(t *testing.T) {
	t.Parallel()

	// The SDK's HEAD ping and its GET fallback both fail on the first call.
	engine := &recordingEngine{routes: serviceListRoutes(rawServiceListBody), failPings: 2}
	cli, _ := startRecordingEngine(t, engine)

	_, err := cli.ListServices(t.Context())
	if err == nil {
		t.Fatal("list services succeeded through a failed negotiation")
	}

	if got := engine.recorded(); len(got) != 0 {
		t.Fatalf("a service list was sent without a negotiated version: %v", got)
	}

	for range 2 {
		_, err = cli.ListServices(t.Context())
		if err != nil {
			t.Fatalf("list services after a failed negotiation: %v", err)
		}
	}

	if pings := engine.pingCount(); pings != 3 {
		t.Errorf("pings = %d, want 3: two failed, one answered, none after that", pings)
	}

	assertWire(t, engine, "GET /services?status=true", "GET /services?status=true")
}

// TestListServices_PrefixedHost: a DOCKER_HOST such as tcp://host:2375/prefix keeps its path, and
// the raw list must put it where the SDK puts it, in front of the version.
func TestListServices_PrefixedHost(t *testing.T) {
	t.Parallel()

	engine := &recordingEngine{routes: serviceListRoutes(rawServiceListBody), prefix: "/prefix"}
	cli, _ := startRecordingEngine(t, engine)

	_, err := cli.ListServices(t.Context())
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	want := []string{"HEAD /prefix/_ping", "GET /prefix/v" + pinnedAPIVersion + "/services"}
	if got := engine.sentPaths(); !slices.Equal(got, want) {
		t.Errorf("paths sent = %v, want %v", got, want)
	}

	// A prefix usually means a reverse proxy in front of the daemon, which may route by Host: the
	// raw list must name the daemon's address exactly as the SDK's own ping did.
	hostURL, err := client.ParseHostURL(cli.DaemonHost())
	if err != nil {
		t.Fatalf("parse daemon host: %v", err)
	}

	wantHosts := []string{hostURL.Host, hostURL.Host}
	if got := engine.sentHosts(); !slices.Equal(got, wantHosts) {
		t.Errorf("Host headers sent = %v, want %v", got, wantHosts)
	}
}

// TestListServices_SocketHost: over a unix socket the SDK sends client.DummyHost as the Host, and
// so does the raw list.
func TestListServices_SocketHost(t *testing.T) {
	t.Parallel()

	engine := &recordingEngine{routes: serviceListRoutes(rawServiceListBody)}

	socket := filepath.Join(t.TempDir(), "docker.sock")

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatalf("listen on socket: %v", err)
	}

	srv := httptest.NewUnstartedServer(engine)
	srv.Listener = listener
	srv.Start()
	t.Cleanup(srv.Close)

	cli, err := NewWithHost("unix://" + socket)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	t.Cleanup(func() { _ = cli.Close() })

	_, err = cli.ListServices(t.Context())
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	want := []string{client.DummyHost, client.DummyHost}
	if got := engine.sentHosts(); !slices.Equal(got, want) {
		t.Errorf("Host headers sent = %v, want %v", got, want)
	}
}

// TestWirePin_PrefixedHost runs a pinned mutation through a prefixed host: the SDK's own requests
// carry the prefix too, and the pin holds once it is stripped.
func TestWirePin_PrefixedHost(t *testing.T) {
	t.Parallel()

	engine := &recordingEngine{
		routes: map[string]cannedResponse{
			"POST /containers/" + pinContainerID + "/restart": noContent(),
		},
		prefix: "/prefix",
	}
	cli, _ := startRecordingEngine(t, engine)

	err := cli.RestartContainer(t.Context(), pinContainerID)
	if err != nil {
		t.Fatalf("restart container: %v", err)
	}

	assertWire(t, engine, "POST /containers/"+pinContainerID+"/restart")
}

// TestListServices_DecodesAsTheSDKDoes: the raw list is decoded by the SDK's own type, so every
// field it reports is the one the SDK's ServiceList would have reported.
func TestListServices_DecodesAsTheSDKDoes(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, serviceListRoutes(rawServiceListBody))

	raw, err := cli.rawServiceList(t.Context())
	if err != nil {
		t.Fatalf("raw service list: %v", err)
	}

	typed, err := cli.docker.ServiceList(t.Context(), client.ServiceListOptions{Status: true})
	if err != nil {
		t.Fatalf("typed service list: %v", err)
	}

	decoded := make([]any, 0, len(raw))
	for idx := range raw {
		decoded = append(decoded, raw[idx].service)
	}

	want := make([]any, 0, len(typed.Items))
	for idx := range typed.Items {
		want = append(want, typed.Items[idx])
	}

	if !reflect.DeepEqual(decoded, want) {
		t.Errorf("raw decode differs from the SDK's:\n got %+v\nwant %+v", decoded, want)
	}
}

// TestListServices_LegacyNetworksByRolloutState: the deprecated field's targets become references,
// the previous spec's only while a rollout is still in flight -- the gate specsInUse applies to
// the typed previous spec, for the same reason.
func TestListServices_LegacyNetworksByRolloutState(t *testing.T) {
	t.Parallel()

	cases := []struct {
		state        string // "" is no UpdateStatus at all
		withPrevious bool
	}{
		{state: "updating", withPrevious: true},
		{state: "paused", withPrevious: true},
		{state: "rollback_started", withPrevious: true},
		{state: "rollback_paused", withPrevious: true},
		{state: "completed", withPrevious: false},
		{state: "rollback_completed", withPrevious: false},
		{state: "", withPrevious: false},
	}

	for _, tc := range cases {
		name := tc.state
		if name == "" {
			name = "never updated"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			updateStatus := ""
			if tc.state != "" {
				updateStatus = fmt.Sprintf(`,"UpdateStatus": {"State": %q}`, tc.state)
			}

			body := `[{
			  "ID": "svc",
			  "Spec": {"Name": "svc", "Networks": [{"Target": "net-current"}]},
			  "PreviousSpec": {"Name": "svc", "Networks": [{"Target": "net-previous"}]}` +
				updateStatus + `}]`

			cli, _ := newRecordingClient(t, serviceListRoutes(body))

			services, err := cli.ListServices(t.Context())
			if err != nil {
				t.Fatalf("list services: %v", err)
			}

			want := []ObjectRef{{Target: "net-current"}}
			if tc.withPrevious {
				want = append(want, ObjectRef{Target: "net-previous"})
			}

			if len(services) != 1 || !reflect.DeepEqual(services[0].NetworkRefs, want) {
				t.Errorf("network refs = %+v, want %+v", services, want)
			}
		})
	}
}

// TestListServices_LegacyNetworksInTheList: across a whole list, each service keeps its own legacy
// targets, and a service on the current field gets none it did not declare.
func TestListServices_LegacyNetworksInTheList(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, serviceListRoutes(rawServiceListBody))

	services, err := cli.ListServices(t.Context())
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	got := make(map[string][]ObjectRef, len(services))
	for idx := range services {
		got[services[idx].ServiceID] = services[idx].NetworkRefs
	}

	want := map[string][]ObjectRef{
		"svc-current": {{ID: "net-current"}},
		"svc-legacy":  {{Target: "net-legacy"}},
		"svc-rolling": {{Target: "net-previous"}},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("network refs = %+v, want %+v", got, want)
	}
}

// TestListServices_ErrorClassMatchesTheSDK: a daemon error on the raw list is classified the way
// the SDK classifies the same response, so whatever reads a cerrdefs class off a failed collection
// -- "not a swarm manager" as unavailable, above all -- reads the same one.
func TestListServices_ErrorClassMatchesTheSDK(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		response cannedResponse
	}{
		{
			name: "not a swarm manager",
			response: cannedResponse{
				status: http.StatusServiceUnavailable,
				body: `{"message":"This node is not a swarm manager. Use \"docker swarm init\" or ` +
					`\"docker swarm join\" to connect this node to swarm and try again."}`,
			},
		},
		{
			name:     "not found",
			response: cannedResponse{status: http.StatusNotFound, body: `{"message":"no such"}`},
		},
		{
			name: "bad request",
			response: cannedResponse{
				status: http.StatusBadRequest,
				body:   `{"message":"bad filter"}`,
			},
		},
		{
			name:     "conflict",
			response: cannedResponse{status: http.StatusConflict, body: `{"message":"busy"}`},
		},
		{
			name:     "forbidden",
			response: cannedResponse{status: http.StatusForbidden, body: `{"message":"denied"}`},
		},
		{
			name: "internal",
			response: cannedResponse{
				status: http.StatusInternalServerError, body: `{"message":"raft lost"}`,
			},
		},
		{
			name:     "a 4xx errhttp does not name",
			response: cannedResponse{status: http.StatusTeapot, body: `{"message":"teapot"}`},
		},
		{
			name: "a plain-text body",
			response: cannedResponse{
				status: http.StatusBadGateway, contentType: "text/plain", body: "proxy down\n",
			},
		},
		{
			name:     "no body at all",
			response: cannedResponse{status: http.StatusServiceUnavailable},
		},
		{
			name:     "JSON without a message",
			response: cannedResponse{status: http.StatusInternalServerError, body: `{}`},
		},
	}

	classes := []struct {
		name string
		is   func(error) bool
	}{
		{"NotFound", cerrdefs.IsNotFound},
		{"InvalidArgument", cerrdefs.IsInvalidArgument},
		{"Unavailable", cerrdefs.IsUnavailable},
		{"Conflict", cerrdefs.IsConflict},
		{"PermissionDenied", cerrdefs.IsPermissionDenied},
		{"Internal", cerrdefs.IsInternal},
		{"NotImplemented", cerrdefs.IsNotImplemented},
		{"Unknown", cerrdefs.IsUnknown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, _ := newRecordingClient(t, map[string]cannedResponse{"GET /services": tc.response})

			_, rawErr := cli.ListServices(t.Context())

			_, sdkErr := cli.docker.ServiceList(
				t.Context(),
				client.ServiceListOptions{Status: true},
			)

			if rawErr == nil || sdkErr == nil {
				t.Fatalf("errors: raw %v, SDK %v; want both", rawErr, sdkErr)
			}

			if tc.name == "not a swarm manager" && !cerrdefs.IsUnavailable(rawErr) {
				t.Errorf("a worker's refusal is not unavailable: %v", rawErr)
			}

			for _, class := range classes {
				if class.is(rawErr) != class.is(sdkErr) {
					t.Errorf("%s: raw %v, SDK %v", class.name, class.is(rawErr), class.is(sdkErr))
				}
			}

			var daemon *daemonError
			if errors.As(rawErr, &daemon) && tc.response.body != "" &&
				daemon.message != sdkErr.Error() {
				t.Errorf("message: raw %q, SDK %q", daemon.message, sdkErr.Error())
			}
		})
	}
}

// TestListServices_GlobalDesiredComesFromTheDaemon: a global service declares no count, so the
// list's own DesiredTasks — one per eligible node — is the desired count; a global service short
// of a node is then visibly short.
func TestListServices_GlobalDesiredComesFromTheDaemon(t *testing.T) {
	t.Parallel()

	const body = `[{
    "ID": "svc-global",
    "Version": {"Index": 3},
    "Spec": {
      "Name": "agent",
      "TaskTemplate": {"ContainerSpec": {"Image": "agent:1"}},
      "Mode": {"Global": {}}
    },
    "Endpoint": {},
    "ServiceStatus": {"RunningTasks": 2, "DesiredTasks": 3, "CompletedTasks": 0}
  }]`

	cli, _ := newRecordingClient(t, serviceListRoutes(body))

	services, err := cli.ListServices(t.Context())
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	if len(services) != 1 || services[0].ReplicasDesired != 3 || services[0].ReplicasRunning != 2 {
		t.Fatalf("services = %+v, want desired 3 and running 2 from the daemon's counts", services)
	}
}
