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

// Wire pins: what every mutation, and every read whose defaults change what the daemon does, puts
// on the wire. Each scenario drives the package's own method against the recording engine and
// compares the requests, in order, with the pinned list. A difference that is not one of the
// wireAllowances fails.
//
// The pinned lists are what the v28 SDK sends against an API 1.47 engine, the configuration the
// integration suite has always run.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	pinContainerID = "c1c1c1c1c1c1"
	pinServiceID   = "svc1"
	pinExecID      = "e1e1e1e1"
	pinDigestOld   = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	pinDigestNew   = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

// pinServiceInspect is an API 1.47 service inspect, the shape `docker service inspect` returns for
// a stack service: every field in it is one the daemon itself writes, so the client decoding it
// and encoding its Spec back has to reproduce it exactly.
const pinServiceInspect = `{
  "ID": "svc1",
  "Version": {"Index": 42},
  "CreatedAt": "2026-01-01T00:00:00Z",
  "UpdatedAt": "2026-01-02T00:00:00Z",
  "Spec": {
    "Name": "shop_web",
    "Labels": {"com.docker.stack.namespace": "shop"},
    "TaskTemplate": {
      "ContainerSpec": {
        "Image": "registry.example/shop/web:1.2@` + pinDigestOld + `",
        "Labels": {"tier": "front"},
        "Env": ["A=1"],
        "Mounts": [{"Type": "volume", "Source": "shop_data", "Target": "/data"}],
        "Isolation": "default"
      },
      "Resources": {"Limits": {"MemoryBytes": 268435456}, "Reservations": {}},
      "RestartPolicy": {"Condition": "any", "MaxAttempts": 0},
      "Placement": {
        "Constraints": ["node.role==worker"],
        "Platforms": [{"Architecture": "amd64", "OS": "linux"}]
      },
      "Networks": [{"Target": "netshop", "Aliases": ["web"]}],
      "ForceUpdate": 3,
      "Runtime": "container"
    },
    "Mode": {"Replicated": {"Replicas": 2}},
    "UpdateConfig": {
      "Parallelism": 1, "FailureAction": "pause", "Monitor": 5000000000,
      "MaxFailureRatio": 0, "Order": "stop-first"
    },
    "RollbackConfig": {
      "Parallelism": 1, "FailureAction": "pause", "Monitor": 5000000000,
      "MaxFailureRatio": 0, "Order": "stop-first"
    },
    "EndpointSpec": {
      "Mode": "vip",
      "Ports": [{"Protocol": "tcp", "TargetPort": 80, "PublishedPort": 8080, "PublishMode": "ingress"}]
    }
  },
  "Endpoint": {"Spec": {"Mode": "vip"}}
}`

// pinnedSpecBody is the service fixture's Spec with one value replaced, as the canonical body a
// service update must carry: everything the daemon declared goes back exactly as it came.
func pinnedSpecBody(t *testing.T, change func(spec map[string]any)) string {
	t.Helper()

	var service map[string]any

	err := json.Unmarshal([]byte(pinServiceInspect), &service)
	if err != nil {
		t.Fatalf("decode service fixture: %v", err)
	}

	spec, _ := service["Spec"].(map[string]any)
	change(spec)

	encoded, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("encode service spec: %v", err)
	}

	return canonicalJSON(string(encoded))
}

func taskTemplate(spec map[string]any) map[string]any {
	template, _ := spec["TaskTemplate"].(map[string]any)

	return template
}

// assertWire compares the recorded requests with the pinned ones, in order.
func assertWire(t *testing.T, engine *recordingEngine, want ...string) {
	t.Helper()

	got := engine.recorded()
	if slices.Equal(got, want) {
		return
	}

	t.Errorf("requests on the wire differ from the pin\n got:\n  %s\nwant:\n  %s",
		strings.Join(got, "\n  "), strings.Join(want, "\n  "))
}

func TestWirePin_ContainerActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		act  func(cli *Client) error
		want string
	}{
		{
			name: "restart",
			act:  func(cli *Client) error { return cli.RestartContainer(t.Context(), pinContainerID) },
			// No t and no signal: the daemon applies the container's own stop timeout and signal.
			want: "POST /containers/" + pinContainerID + "/restart",
		},
		{
			name: "stop",
			act:  func(cli *Client) error { return cli.StopContainer(t.Context(), pinContainerID) },
			want: "POST /containers/" + pinContainerID + "/stop",
		},
		{
			name: "remove",
			act:  func(cli *Client) error { return cli.RemoveContainer(t.Context(), pinContainerID) },
			// force, and never v=1: a container's volumes are not removed with it.
			want: "DELETE /containers/" + pinContainerID + "?force=1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, map[string]cannedResponse{
				"POST /containers/" + pinContainerID + "/restart": noContent(),
				"POST /containers/" + pinContainerID + "/stop":    noContent(),
				"DELETE /containers/" + pinContainerID:            noContent(),
			})

			err := tc.act(cli)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}

			assertWire(t, engine, tc.want)
		})
	}
}

func serviceRoutes() map[string]cannedResponse {
	return map[string]cannedResponse{
		"GET /services/" + pinServiceID:              jsonResponse(pinServiceInspect),
		"POST /services/" + pinServiceID + "/update": jsonResponse(`{"Warnings": null}`),
		"DELETE /services/" + pinServiceID:           {status: 200},
	}
}

// TestWirePin_ServiceRestart pins the restart: the inspected spec goes back unchanged except for
// ForceUpdate, against the inspected version, with no registry lookup and no credential.
func TestWirePin_ServiceRestart(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(t, serviceRoutes())

	err := cli.RestartService(t.Context(), pinServiceID)
	if err != nil {
		t.Fatalf("restart service: %v", err)
	}

	body := pinnedSpecBody(t, func(spec map[string]any) { taskTemplate(spec)["ForceUpdate"] = 4 })

	assertWire(t, engine,
		"GET /services/"+pinServiceID+"?insertDefaults=false",
		"POST /services/"+pinServiceID+"/update?version=42 "+body,
	)
}

// TestWirePin_ServiceRefresh pins the digest refresh: the inspected spec goes back unchanged except
// for the image's digest.
func TestWirePin_ServiceRefresh(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(t, serviceRoutes())

	err := cli.RefreshServiceImageDigest(t.Context(), pinServiceID, pinDigestNew)
	if err != nil {
		t.Fatalf("refresh service: %v", err)
	}

	body := pinnedSpecBody(t, func(spec map[string]any) {
		containerSpec, _ := taskTemplate(spec)["ContainerSpec"].(map[string]any)
		containerSpec["Image"] = "registry.example/shop/web:1.2@" + pinDigestNew
	})

	assertWire(t, engine,
		"GET /services/"+pinServiceID+"?insertDefaults=false",
		"POST /services/"+pinServiceID+"/update?version=42 "+body,
	)
}

func TestWirePin_ResourceRemovals(t *testing.T) {
	t.Parallel()

	routes := map[string]cannedResponse{
		"DELETE /services/" + pinServiceID: {status: 200},
		"GET /networks/net1": jsonResponse(
			`{"Name": "scratch", "Id": "net1", "Created": "2026-01-01T00:00:00Z",
			"Scope": "local", "Driver": "bridge", "EnableIPv6": false,
			"IPAM": {"Driver": "default", "Options": null, "Config": []},
			"Internal": false, "Attachable": false, "Ingress": false, "ConfigFrom": {"Network": ""},
			"ConfigOnly": false, "Containers": {}, "Options": {}, "Labels": {}}`,
		),
		"DELETE /networks/net1": noContent(),
		"GET /volumes/vol1": jsonResponse(`{"CreatedAt": "2026-01-01T00:00:00Z", "Driver": "local",
			"Labels": null, "Mountpoint": "/var/lib/docker/volumes/vol1/_data", "Name": "vol1",
			"Options": null, "Scope": "local"}`),
		"DELETE /volumes/vol1": noContent(),
		"DELETE /configs/cfg1": noContent(),
		"DELETE /secrets/sec1": noContent(),
	}

	cases := []struct {
		name string
		act  func(cli *Client) error
		want []string
	}{
		{
			name: "service",
			act:  func(cli *Client) error { return cli.RemoveService(t.Context(), pinServiceID) },
			want: []string{"DELETE /services/" + pinServiceID},
		},
		{
			name: "network",
			act:  func(cli *Client) error { return cli.RemoveNetwork(t.Context(), "net1") },
			want: []string{"GET /networks/net1", "DELETE /networks/net1"},
		},
		{
			name: "volume",
			act:  func(cli *Client) error { return cli.RemoveVolume(t.Context(), "vol1") },
			// Never force: see RemoveVolume.
			want: []string{"GET /volumes/vol1", "DELETE /volumes/vol1"},
		},
		{
			name: "config",
			act:  func(cli *Client) error { return cli.RemoveConfig(t.Context(), "cfg1") },
			want: []string{"DELETE /configs/cfg1"},
		},
		{
			name: "secret",
			act:  func(cli *Client) error { return cli.RemoveSecret(t.Context(), "sec1") },
			want: []string{"DELETE /secrets/sec1"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, routes)

			err := tc.act(cli)
			if err != nil {
				t.Fatalf("remove %s: %v", tc.name, err)
			}

			assertWire(t, engine, tc.want...)
		})
	}
}

// TestWirePin_Exec pins a terminal session's requests: create with a TTY and all three streams,
// attach, size after attach rather than at create, a later resize, and the exit-code inspect.
func TestWirePin_Exec(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(t, map[string]cannedResponse{
		"POST /containers/" + pinContainerID + "/exec": {
			status: 201,
			body:   `{"Id": "` + pinExecID + `"}`,
		},
		"POST /exec/" + pinExecID + "/start":  {hijack: true},
		"POST /exec/" + pinExecID + "/resize": {status: 200},
		"GET /exec/" + pinExecID + "/json": jsonResponse(
			`{"ID": "` + pinExecID + `", "Running": false,
			"ExitCode": 3, "ProcessConfig": {"tty": true, "entrypoint": "sh", "arguments": []},
			"OpenStdin": true, "OpenStderr": true, "OpenStdout": true, "CanRemove": false,
			"ContainerID": "` + pinContainerID + `", "DetachKeys": "", "Pid": 0}`,
		),
	})

	stream, execID, err := cli.ContainerExecStart(
		t.Context(),
		pinContainerID,
		ExecOptions{
			Cmd:  []string{"sh"},
			Cols: 120,
			Rows: 40,
			Env:  []string{"RUNHOLD_TERM_SESSION=s1"},
		},
	)
	if err != nil {
		t.Fatalf("exec start: %v", err)
	}

	_ = stream.Close()

	if execID != pinExecID {
		t.Errorf("exec id = %q, want %q", execID, pinExecID)
	}

	err = cli.ContainerExecResize(t.Context(), pinExecID, 100, 30)
	if err != nil {
		t.Fatalf("exec resize: %v", err)
	}

	running, exitCode, err := cli.ContainerExecInspect(t.Context(), pinExecID)
	if err != nil || running || exitCode != 3 {
		t.Errorf("exec inspect = %t, %d, %v; want false, 3, nil", running, exitCode, err)
	}

	assertWire(t, engine,
		"POST /containers/"+pinContainerID+"/exec "+
			`{"AttachStderr":true,"AttachStdin":true,"AttachStdout":true,"Cmd":["sh"],"Detach":false,`+
			`"DetachKeys":"","Env":["RUNHOLD_TERM_SESSION=s1"],"Privileged":false,"Tty":true,"User":"",`+
			`"WorkingDir":""}`,
		"POST /exec/"+pinExecID+`/start {"Detach":false,"Tty":true}`,
		"POST /exec/"+pinExecID+"/resize?h=40&w=120",
		"POST /exec/"+pinExecID+"/resize?h=30&w=100",
		"GET /exec/"+pinExecID+"/json",
	)
}

// TestWirePin_ExecRun pins the command a terminal teardown runs to signal a session: no TTY and no
// stdin, output attached only to be drained, then the exit code inspect.
func TestWirePin_ExecRun(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(t, map[string]cannedResponse{
		"POST /containers/" + pinContainerID + "/exec": {
			status: 201,
			body:   `{"Id": "` + pinExecID + `"}`,
		},
		"POST /exec/" + pinExecID + "/start": {hijack: true, finished: true},
		"GET /exec/" + pinExecID + "/json": jsonResponse(
			`{"ID": "` + pinExecID + `", "Running": false,
			"ExitCode": 127, "ProcessConfig": {"tty": false, "entrypoint": "sh", "arguments": []},
			"OpenStdin": false, "OpenStderr": true, "OpenStdout": true, "CanRemove": false,
			"ContainerID": "` + pinContainerID + `", "DetachKeys": "", "Pid": 0}`,
		),
	})

	exitCode, err := cli.ContainerExecRun(
		t.Context(),
		pinContainerID,
		[]string{"sh", "-c", "exit 0"},
	)
	if err != nil || exitCode != 127 {
		t.Errorf("exec run = %d, %v; want 127, nil", exitCode, err)
	}

	assertWire(t, engine,
		"POST /containers/"+pinContainerID+"/exec "+
			`{"AttachStderr":true,"AttachStdin":false,"AttachStdout":true,"Cmd":["sh","-c","exit 0"],`+
			`"Detach":false,"DetachKeys":"","Env":null,"Privileged":false,"Tty":false,"User":"",`+
			`"WorkingDir":""}`,
		"POST /exec/"+pinExecID+`/start {"Detach":false,"Tty":false}`,
		"GET /exec/"+pinExecID+"/json",
	)
}

// TestWirePin_Stats pins the stats read: stream=0 and no one-shot, so the daemon collects two
// cycles and the CPU figure is a real delta rather than a since-boot average.
func TestWirePin_Stats(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(t, map[string]cannedResponse{
		"GET /info": jsonResponse(pinInfo),
		"GET /containers/" + pinContainerID + "/stats": jsonResponse(pinStats),
	})

	samples, err := cli.ContainerStats(t.Context(), []string{pinContainerID})
	if err != nil {
		t.Fatalf("stats: %v", err)
	}

	assertWire(t, engine, "GET /info", "GET /containers/"+pinContainerID+"/stats?stream=0")

	if len(samples) != 1 {
		t.Fatalf("samples = %+v, want one", samples)
	}

	got := samples[0]
	got.SampledAt = ""

	want := ContainerStats{
		ContainerID:      pinContainerID,
		Name:             "web",
		CPUPercent:       40,
		MemoryBytes:      100000000,
		MemoryLimitBytes: 1073741824,
		Accounting:       AccountingConfirmed,
	}
	if got != want {
		t.Errorf("sample = %+v, want %+v", got, want)
	}
}

// TestWirePin_DiskUsage pins the category list: naming the categories is what keeps the daemon
// from walking every volume when the caller did not ask for volumes.
func TestWirePin_DiskUsage(t *testing.T) {
	t.Parallel()

	cases := []struct {
		volumes bool
		want    string
	}{
		{volumes: false, want: "GET /system/df?type=image&type=container&type=build-cache"},
		{
			volumes: true,
			want:    "GET /system/df?type=image&type=container&type=build-cache&type=volume",
		},
	}

	for _, tc := range cases {
		cli, engine := newRecordingClient(t, map[string]cannedResponse{
			"GET /system/df": jsonResponse(pinDiskUsage),
		})

		_, err := cli.DiskUsage(t.Context(), DiskUsageOptions{Volumes: tc.volumes})
		if err != nil {
			t.Fatalf("disk usage: %v", err)
		}

		assertWire(t, engine, tc.want)
	}
}

// TestWirePin_ContainerLogs pins the container log query across the options a caller can set.
func TestWirePin_ContainerLogs(t *testing.T) {
	t.Parallel()

	path := "/containers/" + pinContainerID + "/logs"

	cases := []struct {
		name string
		opts LogStreamOptions
		want string
	}{
		{
			name: "tail all",
			opts: LogStreamOptions{Tail: "all"},
			want: "GET " + path + "?stderr=1&stdout=1&tail=all",
		},
		{
			name: "tail empty is the package default",
			opts: LogStreamOptions{},
			want: "GET " + path + "?stderr=1&stdout=1&tail=100",
		},
		{
			name: "numeric tail, window, follow and timestamps",
			opts: LogStreamOptions{
				Tail:       "7",
				Follow:     true,
				Timestamps: true,
				Since:      "2026-01-01T00:00:00Z",
				Until:      "2026-01-02T00:00:00Z",
			},
			want: "GET " + path + "?follow=1&since=1767225600.000000000&stderr=1&stdout=1&tail=7" +
				"&timestamps=1&until=1767312000.000000000",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, map[string]cannedResponse{
				"GET " + path: {
					status:      200,
					contentType: "application/vnd.docker.multiplexed-stream",
				},
			})

			err := cli.StreamContainerLogs(t.Context(), pinContainerID, tc.opts, discardChunks)
			if err != nil {
				t.Fatalf("container logs: %v", err)
			}

			assertWire(t, engine, tc.want)
		})
	}
}

// TestWirePin_ServiceLogs pins the service log query. Timestamps and details are always asked for,
// whatever the caller wants shown, and until is never sent: the daemon does not honor it for
// services, so it is enforced on this side.
func TestWirePin_ServiceLogs(t *testing.T) {
	t.Parallel()

	path := "/services/" + pinServiceID + "/logs"

	cases := []struct {
		name string
		opts ServiceLogOptions
		want string
	}{
		{
			name: "tail all",
			opts: ServiceLogOptions{Tail: "all"},
			want: "GET " + path + "?details=1&stderr=1&stdout=1&tail=all&timestamps=1",
		},
		{
			name: "tail empty is the package default",
			opts: ServiceLogOptions{},
			want: "GET " + path + "?details=1&stderr=1&stdout=1&tail=100&timestamps=1",
		},
		{
			name: "numeric tail, since, until, follow and timestamps shown",
			opts: ServiceLogOptions{
				Tail:       "7",
				Follow:     true,
				Timestamps: true,
				Since:      "1767225600",
				Until:      time.Now().Add(time.Hour),
			},
			want: "GET " + path + "?details=1&follow=1&since=1767225600&stderr=1&stdout=1&tail=7" +
				"&timestamps=1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, map[string]cannedResponse{
				"GET " + path: {
					status:      200,
					contentType: "application/vnd.docker.multiplexed-stream",
				},
			})

			err := cli.StreamServiceLogs(
				t.Context(),
				pinServiceID,
				tc.opts,
				ServiceLogInfo{Readable: true, Multiplexed: true},
				discardChunks,
			)
			if err != nil {
				t.Fatalf("service logs: %v", err)
			}

			assertWire(t, engine, tc.want)
		})
	}
}

// TestWireAllowances_LeaveThePinsAlone checks the allowance table against itself: every entry
// carries its evidence, and none of them rewrites a request in the form the pins already hold. An
// allowance that did would be widening a pin rather than forgiving a known difference.
func TestWireAllowances_LeaveThePinsAlone(t *testing.T) {
	t.Parallel()

	ids := make([]string, 0, len(wireAllowances))

	for _, allowance := range wireAllowances {
		ids = append(ids, allowance.id)

		if strings.TrimSpace(allowance.evidence) == "" {
			t.Errorf("allowance %s carries no evidence", allowance.id)
		}
	}

	if !slices.Equal(ids, []string{"W3", "W4", "W5", "W6", "W9", "W10", "W11"}) {
		t.Errorf(
			"allowances = %v, want exactly W3 to W6 and W9 to W11; "+
				"a new one needs its evidence and this list",
			ids,
		)
	}

	pinned := []recordedRequest{
		{
			method: "POST", path: "/containers/c1/exec",
			body: `{"Cmd":["sh"],"Detach":false,"Tty":true}`,
		},
		{method: "POST", path: "/build/prune", query: map[string][]string{"filters": {""}}},
		{method: "GET", path: "/containers/c1/logs", query: map[string][]string{"tail": {"all"}}},
		{method: "GET", path: "/services/s1/logs", query: map[string][]string{"tail": {"7"}}},
		{method: "GET", path: "/system/df", query: map[string][]string{"type": {"image"}}},
		{
			method: "GET", path: "/containers/c1/stats",
			query: map[string][]string{"stream": {"0"}},
		},
		{
			method: "GET", path: "/services/s1",
			query: map[string][]string{"insertDefaults": {"false"}},
		},
		{
			method: "GET", path: "/system/df",
			query: map[string][]string{"type": {"image", "container", "build-cache", "volume"}},
		},
	}

	for _, req := range pinned {
		if got := applyWireAllowances(req).String(); got != req.String() {
			t.Errorf("allowances rewrote a pinned request:\n got %s\nwant %s", got, req.String())
		}
	}

	moby := map[string]recordedRequest{
		`POST /containers/c1/exec {"Cmd":["sh"],"Detach":false,"Tty":true}`: {
			method: "POST", path: "/containers/c1/exec", body: `{"Cmd":["sh"],"Tty":true}`,
		},
		"POST /build/prune?filters=":       {method: "POST", path: "/build/prune"},
		"GET /containers/c1/logs?tail=all": {method: "GET", path: "/containers/c1/logs"},
		"GET /services/s1/logs?tail=all":   {method: "GET", path: "/services/s1/logs"},
		"GET /system/df?type=image": {
			method: "GET", path: "/system/df",
			query: map[string][]string{"type": {"image"}, "verbose": {"1"}},
		},
		// Near misses each allowance must leave alone.
		`POST /exec/e1/start {"Tty":true}`: {
			method: "POST",
			path:   "/exec/e1/start",
			body:   `{"Tty":true}`,
		},
		"POST /volumes/prune": {method: "POST", path: "/volumes/prune"},
		"GET /tasks/t1/logs":  {method: "GET", path: "/tasks/t1/logs"},
		"GET /system/df?verbose=0": {
			method: "GET", path: "/system/df", query: map[string][]string{"verbose": {"0"}},
		},
		"GET /containers/c1/stats?stream=0": {
			method: "GET", path: "/containers/c1/stats",
			query: map[string][]string{"stream": {"false"}},
		},
		"GET /services/s1?insertDefaults=false": {method: "GET", path: "/services/s1"},
		"GET /system/df?type=image&type=container&type=build-cache": {
			method: "GET", path: "/system/df",
			query: map[string][]string{"type": {"container", "image", "build-cache"}},
		},
		"GET /containers/c1/stats?stream=true": {
			method: "GET", path: "/containers/c1/stats",
			query: map[string][]string{"stream": {"true"}},
		},
		"GET /services": {method: "GET", path: "/services"},
		"GET /services/s1/logs?tail=7": {
			method: "GET", path: "/services/s1/logs", query: map[string][]string{"tail": {"7"}},
		},
	}

	for want, req := range moby {
		if got := applyWireAllowances(req).String(); got != want {
			t.Errorf("allowances turned %s into %s, want %s", req.String(), got, want)
		}
	}
}

func discardChunks([]wire.LogLine) error { return nil }
