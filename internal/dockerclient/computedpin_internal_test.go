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

// Computed pins: the figures this package derives from what the daemon answers -- reclaimable
// bytes, prune plans and outcomes, and the network, port and CIDR shapes the inventory carries.
// Every canned body is an API 1.47 response written out as the daemon sends it, so the pins hold
// the arithmetic and the decoding together, whichever SDK does the decoding.

import (
	"reflect"
	"testing"
	"time"
)

// Unix times either side of any clock these tests run under: old enough for any until window,
// and in 2100, too recent for every one.
const (
	pinOld    = "1700000000"
	pinFuture = "4102444800"
)

const pinProtectLabel = `{"runhold.prune.protect": "true"}`

// pinContainers is GET /containers/json?all=1 (and with size=1: the daemon adds SizeRw).
const pinContainers = `[
  {"Id": "c-run", "Names": ["/shop-web-1"], "Image": "registry.example/shop/web:1.2",
   "ImageID": "sha256:img-used", "Command": "nginx", "Created": ` + pinOld + `,
   "Ports": [
     {"IP": "0.0.0.0", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
     {"IP": "::", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
     {"PrivatePort": 443, "Type": "tcp"}
   ],
   "SizeRw": 100, "Labels": {}, "State": "running", "Status": "Up 2 hours",
   "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []},
  {"Id": "c-old", "Names": ["/old"], "Image": "registry.example/shop/web:1.2",
   "ImageID": "sha256:img-used", "Command": "true", "Created": ` + pinOld + `, "Ports": [],
   "SizeRw": 250, "Labels": {}, "State": "exited", "Status": "Exited (0) 3 days ago",
   "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []},
  {"Id": "c-prot", "Names": ["/prot"], "Image": "busybox", "ImageID": "sha256:img-busybox",
   "Command": "true", "Created": ` + pinOld + `, "Ports": [], "SizeRw": 30,
   "Labels": ` + pinProtectLabel + `, "State": "exited", "Status": "Exited (0) 3 days ago",
   "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []},
  {"Id": "c-new", "Names": ["/new"], "Image": "busybox", "ImageID": "sha256:img-busybox",
   "Command": "true", "Created": ` + pinFuture + `, "Ports": [], "SizeRw": 7, "Labels": {},
   "State": "created", "Status": "Created",
   "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []},
  {"Id": "c-prot-run", "Names": ["/prot-run"], "Image": "busybox", "ImageID": "sha256:img-busybox",
   "Command": "sleep", "Created": ` + pinOld + `, "Ports": [], "SizeRw": 5,
   "Labels": ` + pinProtectLabel + `, "State": "running", "Status": "Up 1 hour",
   "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []}
]`

// pinImages is GET /images/json.
const pinImages = `[
  {"Containers": -1, "Created": ` + pinOld + `, "Id": "sha256:img-used", "Labels": {},
   "ParentId": "", "RepoDigests": ["registry.example/shop/web@` + pinDigestOld + `"],
   "RepoTags": ["registry.example/shop/web:1.2"], "SharedSize": -1, "Size": 5000},
  {"Containers": -1, "Created": ` + pinOld + `, "Id": "sha256:img-dangling", "Labels": null,
   "ParentId": "", "RepoDigests": [], "RepoTags": [], "SharedSize": -1, "Size": 300},
  {"Containers": -1, "Created": ` + pinOld + `, "Id": "sha256:img-tagged", "Labels": {},
   "ParentId": "", "RepoDigests": [], "RepoTags": ["old:1"], "SharedSize": -1, "Size": 1200},
  {"Containers": -1, "Created": ` + pinOld + `, "Id": "sha256:img-prot",
   "Labels": ` + pinProtectLabel + `, "ParentId": "", "RepoDigests": [], "RepoTags": [],
   "SharedSize": -1, "Size": 40},
  {"Containers": -1, "Created": ` + pinFuture + `, "Id": "sha256:img-new", "Labels": {},
   "ParentId": "", "RepoDigests": [], "RepoTags": [], "SharedSize": -1, "Size": 9}
]`

func pinNetwork(name, id, scope, driver, created, labels, ipam string, configOnly bool) string {
	configOnlyJSON := "false"
	if configOnly {
		configOnlyJSON = "true"
	}

	return `{"Name": "` + name + `", "Id": "` + id + `", "Created": "` + created + `",
    "Scope": "` + scope + `", "Driver": "` + driver + `", "EnableIPv6": false, "IPAM": ` + ipam + `,
    "Internal": false, "Attachable": false, "Ingress": false, "ConfigFrom": {"Network": ""},
    "ConfigOnly": ` + configOnlyJSON + `, "Containers": {}, "Options": {}, "Labels": ` + labels + `}`
}

const (
	pinCreatedOld    = "2026-01-01T00:00:00Z"
	pinCreatedFuture = "2100-01-01T00:00:00Z"
	pinNoIPAM        = `{"Driver": "default", "Options": null, "Config": []}`
)

// pinNetworks is GET /networks: one of each kind the prune and the inventory tell apart.
var pinNetworks = `[` +
	pinNetwork("bridge", "n-bridge", "local", "bridge", pinCreatedOld, `{}`,
		`{"Driver": "default", "Options": null,
		  "Config": [{"Subnet": "172.17.0.0/16", "Gateway": "172.17.0.1"}]}`, false) + `,` +
	pinNetwork("free", "n-free", "local", "bridge", pinCreatedOld, `{}`,
		`{"Driver": "default", "Options": {},
		  "Config": [{"Subnet": "172.20.0.0/16", "Gateway": "172.20.0.1"}]}`, false) + `,` +
	pinNetwork(
		"busy",
		"n-busy",
		"local",
		"bridge",
		pinCreatedOld,
		`{}`,
		`{"Driver": "default", "Options": {}, "Config": [{"Subnet": "172.21.0.0/16"}]}`,
		false,
	) + `,` +
	pinNetwork(
		"prot",
		"n-prot",
		"local",
		"bridge",
		pinCreatedOld,
		pinProtectLabel,
		pinNoIPAM,
		false,
	) + `,` +
	pinNetwork("shop", "n-swarm", "swarm", "overlay", pinCreatedOld, `{}`,
		`{"Driver": "default", "Options": null,
		  "Config": [{"Subnet": "10.0.1.0/24", "Gateway": "10.0.1.1"},
		             {"Subnet": "fd00:1::/64", "Gateway": "fd00:1::1"}]}`, false) + `,` +
	pinNetwork("new", "n-new", "local", "bridge", pinCreatedFuture, `{}`, pinNoIPAM, false) + `,` +
	pinNetwork("cfg", "n-cfg", "local", "null", pinCreatedOld, `{}`, pinNoIPAM, true) + `]`

// pinNetworkInspect is GET /networks/{id} for a network with no endpoints, and pinBusyInspect for
// one with a container attached.
func pinNetworkInspect(name, id string, attached bool) string {
	containers := `{}`
	if attached {
		containers = `{"c-run": {"Name": "shop-web-1", "EndpointID": "ep1", "MacAddress": "02:42:ac:15:00:02",
		  "IPv4Address": "172.21.0.2/16", "IPv6Address": ""}}`
	}

	return `{"Name": "` + name + `", "Id": "` + id + `", "Created": "` + pinCreatedOld + `",
    "Scope": "local", "Driver": "bridge", "EnableIPv6": false, "IPAM": ` + pinNoIPAM + `,
    "Internal": false, "Attachable": false, "Ingress": false, "ConfigFrom": {"Network": ""},
    "ConfigOnly": false, "Containers": ` + containers + `, "Options": {}, "Labels": {}}`
}

// pinDiskUsage is GET /system/df at API 1.47: every category's objects inline.
const pinDiskUsage = `{
  "LayersSize": 6000,
  "Images": [
    {"Containers": 1, "Created": ` + pinOld + `, "Id": "sha256:img1", "Labels": {}, "ParentId": "",
     "RepoDigests": [], "RepoTags": ["a:1"], "SharedSize": 4000, "Size": 5000},
    {"Containers": 0, "Created": ` + pinOld + `, "Id": "sha256:img2", "Labels": {}, "ParentId": "",
     "RepoDigests": [], "RepoTags": ["b:1"], "SharedSize": 4000, "Size": 5000},
    {"Containers": 2, "Created": ` + pinOld + `, "Id": "sha256:img3", "Labels": {}, "ParentId": "",
     "RepoDigests": [], "RepoTags": ["c:1"], "SharedSize": -1, "Size": -1}
  ],
  "Containers": [
    {"Id": "c-run", "Names": ["/a"], "Image": "a:1", "ImageID": "sha256:img1", "Command": "",
     "Created": ` + pinOld + `, "Ports": [], "SizeRw": 100, "SizeRootFs": 5100, "Labels": {},
     "State": "running", "Status": "Up", "HostConfig": {"NetworkMode": "bridge"},
     "NetworkSettings": {"Networks": {}}, "Mounts": []},
    {"Id": "c-old", "Names": ["/b"], "Image": "a:1", "ImageID": "sha256:img1", "Command": "",
     "Created": ` + pinOld + `, "Ports": [], "SizeRw": 250, "SizeRootFs": 5250, "Labels": {},
     "State": "exited", "Status": "Exited", "HostConfig": {"NetworkMode": "bridge"},
     "NetworkSettings": {"Networks": {}}, "Mounts": []},
    {"Id": "c-created", "Names": ["/c"], "Image": "a:1", "ImageID": "sha256:img1", "Command": "",
     "Created": ` + pinOld + `, "Ports": [], "SizeRw": 37, "SizeRootFs": 5037, "Labels": {},
     "State": "created", "Status": "Created", "HostConfig": {"NetworkMode": "bridge"},
     "NetworkSettings": {"Networks": {}}, "Mounts": []}
  ],
  "Volumes": [
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "local", "Labels": null, "Mountpoint": "/v/free",
     "Name": "v-free", "Options": null, "Scope": "local", "UsageData": {"RefCount": 0, "Size": 700}},
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "local", "Labels": null, "Mountpoint": "/v/used",
     "Name": "v-used", "Options": null, "Scope": "local", "UsageData": {"RefCount": 1, "Size": 900}},
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "local", "Labels": null,
     "Mountpoint": "/v/unknown", "Name": "v-unknown", "Options": null, "Scope": "local",
     "UsageData": {"RefCount": -1, "Size": -1}},
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "local", "Labels": null, "Mountpoint": "/v/nfs",
     "Name": "v-opts", "Options": {"type": "nfs"}, "Scope": "local",
     "UsageData": {"RefCount": 0, "Size": 0}},
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "local", "Labels": ` + pinProtectLabel + `,
     "Mountpoint": "/v/prot", "Name": "v-prot", "Options": null, "Scope": "local",
     "UsageData": {"RefCount": 0, "Size": 55}},
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "rexray", "Labels": null,
     "Mountpoint": "/v/plugin", "Name": "v-plugin", "Options": null, "Scope": "global",
     "UsageData": {"RefCount": 0, "Size": 11}},
    {"CreatedAt": "` + pinCreatedOld + `", "Driver": "local", "Labels": null,
     "Mountpoint": "/v/nousage", "Name": "v-nousage", "Options": null, "Scope": "local"}
  ],
  "BuildCache": [
    {"ID": "b-free", "Parents": null, "Type": "regular", "Description": "", "InUse": false,
     "Shared": false, "Size": 300, "CreatedAt": "` + pinCreatedOld + `",
     "LastUsedAt": "` + pinCreatedOld + `", "UsageCount": 1},
    {"ID": "b-shared", "Parents": null, "Type": "regular", "Description": "", "InUse": false,
     "Shared": true, "Size": 400, "CreatedAt": "` + pinCreatedOld + `",
     "LastUsedAt": "` + pinCreatedOld + `", "UsageCount": 1},
    {"ID": "b-busy", "Parents": null, "Type": "regular", "Description": "", "InUse": true,
     "Shared": false, "Size": 500, "CreatedAt": "` + pinCreatedOld + `",
     "LastUsedAt": "` + pinCreatedOld + `", "UsageCount": 1},
    {"ID": "b-new", "Parents": null, "Type": "regular", "Description": "", "InUse": false,
     "Shared": false, "Size": 60, "CreatedAt": "` + pinCreatedOld + `",
     "LastUsedAt": "2099-01-01T00:00:00Z", "UsageCount": 3},
    {"ID": "b-nolast", "Parents": null, "Type": "regular", "Description": "", "InUse": false,
     "Shared": false, "Size": 20, "CreatedAt": "` + pinCreatedOld + `", "LastUsedAt": null,
     "UsageCount": 0}
  ]
}`

// pinStats is GET /containers/{id}/stats?stream=0 on a cgroup v2 host.
const pinStats = `{
  "name": "/web", "id": "c1c1c1c1c1c1",
  "read": "2026-01-01T00:00:01Z", "preread": "2026-01-01T00:00:00Z",
  "cpu_stats": {"cpu_usage": {"total_usage": 2000000, "usage_in_kernelmode": 0,
    "usage_in_usermode": 0}, "system_cpu_usage": 20000000, "online_cpus": 4,
    "throttling_data": {"periods": 0, "throttled_periods": 0, "throttled_time": 0}},
  "precpu_stats": {"cpu_usage": {"total_usage": 1000000, "usage_in_kernelmode": 0,
    "usage_in_usermode": 0}, "system_cpu_usage": 10000000, "online_cpus": 4,
    "throttling_data": {"periods": 0, "throttled_periods": 0, "throttled_time": 0}},
  "memory_stats": {"usage": 104857600, "stats": {"inactive_file": 4857600}, "limit": 1073741824},
  "pids_stats": {"current": 3}, "blkio_stats": {}, "num_procs": 0, "storage_stats": {},
  "networks": {}
}`

// pruneRoutes answers every request a prune of every category can make.
func pruneRoutes() map[string]cannedResponse {
	return map[string]cannedResponse{
		"GET /containers/json":    jsonResponse(pinContainers),
		"GET /images/json":        jsonResponse(pinImages),
		"GET /networks":           jsonResponse(pinNetworks),
		"GET /networks/n-free":    jsonResponse(pinNetworkInspect("free", "n-free", false)),
		"GET /networks/n-busy":    jsonResponse(pinNetworkInspect("busy", "n-busy", true)),
		"GET /networks/n-prot":    jsonResponse(pinNetworkInspect("prot", "n-prot", false)),
		"GET /networks/n-new":     jsonResponse(pinNetworkInspect("new", "n-new", false)),
		"DELETE /networks/n-free": noContent(),
		"DELETE /networks/n-prot": noContent(),
		"DELETE /networks/n-new":  noContent(),
		"GET /system/df":          jsonResponse(pinDiskUsage),
		"POST /containers/prune": jsonResponse(
			`{"ContainersDeleted": ["c-old", "c-gone"], "SpaceReclaimed": 1000}`),
		"POST /images/prune": jsonResponse(`{"ImagesDeleted": [{"Untagged": "old:1"},
			{"Deleted": "sha256:img-tagged"}], "SpaceReclaimed": 5000}`),
		"POST /build/prune": jsonResponse(`{"CachesDeleted": ["b-free", "b-shared"],
			"SpaceReclaimed": 700}`),
		"POST /volumes/prune": jsonResponse(
			`{"VolumesDeleted": ["v-free"], "SpaceReclaimed": 700}`,
		),
	}
}

const (
	pinProtectFilter = `"label!":{"runhold.prune.protect=true":true}`
	pinUntilFilter   = `"until":{"24h0m0s":true}`
)

// TestComputedPin_PruneRealRun pins a real prune of every category: what each category asks the
// daemon to delete, with which filters, and the outcome reported from the daemon's answers.
func TestComputedPin_PruneRealRun(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		policy PrunePolicy
		wire   []string
		want   PruneResult
	}{
		{
			name: "protected, with an until window, all images",
			policy: PrunePolicy{
				Until: 24 * time.Hour, Containers: true, Networks: true, Images: true,
				BuildCache: true, AllImages: true, Volumes: true,
			},
			wire: []string{
				"POST /containers/prune?filters={" + pinProtectFilter + "," + pinUntilFilter + "}",
				"GET /containers/json?all=1",
				"GET /networks",
				"GET /networks/n-free",
				"DELETE /networks/n-free",
				"GET /networks/n-busy",
				`POST /images/prune?filters={"dangling":{"false":true},` + pinProtectFilter + "," +
					pinUntilFilter + "}",
				"GET /containers/json?all=1",
				"GET /images/json",
				"POST /build/prune?filters={" + pinUntilFilter + "}",
				`POST /volumes/prune?filters={"all":{"true":true},` + pinProtectFilter + "}",
			},
			want: PruneResult{
				Containers: &PruneCategoryResult{
					Count:            2,
					SpaceReclaimed:   1000,
					ProtectedSkipped: 1,
				},
				Networks: &PruneCategoryResult{Count: 1},
				Images: &PruneCategoryResult{
					Count:            2,
					SpaceReclaimed:   5000,
					ProtectedSkipped: 1,
				},
				BuildCache: &PruneCategoryResult{Count: 2, SpaceReclaimed: 700},
				Volumes:    &PruneCategoryResult{Count: 1, SpaceReclaimed: 700},
			},
		},
		{
			name: "protect override, no window, dangling images only",
			policy: PrunePolicy{
				Containers: true, Networks: true, Images: true, BuildCache: true, Volumes: true,
				ProtectOverride: true,
			},
			wire: []string{
				"POST /containers/prune",
				"GET /networks",
				"GET /networks/n-free",
				"DELETE /networks/n-free",
				"GET /networks/n-busy",
				"GET /networks/n-prot",
				"DELETE /networks/n-prot",
				"GET /networks/n-new",
				"DELETE /networks/n-new",
				`POST /images/prune?filters={"dangling":{"true":true}}`,
				"POST /build/prune?filters=",
				`POST /volumes/prune?filters={"all":{"true":true}}`,
			},
			want: PruneResult{
				Containers: &PruneCategoryResult{Count: 2, SpaceReclaimed: 1000},
				Networks:   &PruneCategoryResult{Count: 3},
				Images:     &PruneCategoryResult{Count: 2, SpaceReclaimed: 5000},
				BuildCache: &PruneCategoryResult{Count: 2, SpaceReclaimed: 700},
				Volumes:    &PruneCategoryResult{Count: 1, SpaceReclaimed: 700},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, pruneRoutes())

			got, err := cli.PruneNode(t.Context(), tc.policy)
			if err != nil {
				t.Fatalf("prune: %v", err)
			}

			assertWire(t, engine, tc.wire...)
			assertPruneResult(t, got, &tc.want)
		})
	}
}

// TestComputedPin_PrunePlan pins a dry run of every category: the reads a plan makes, and the
// candidates and bytes it predicts from them. Nothing is deleted.
func TestComputedPin_PrunePlan(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		policy PrunePolicy
		wire   []string
		want   PruneResult
	}{
		{
			name: "protected, with an until window, dangling images only",
			policy: PrunePolicy{
				Until: 24 * time.Hour, Containers: true, Networks: true, Images: true,
				BuildCache: true, Volumes: true, DryRun: true,
			},
			wire: []string{
				"GET /containers/json?all=1&size=1",
				"GET /networks",
				"GET /networks/n-free",
				"GET /networks/n-busy",
				"GET /containers/json?all=1",
				"GET /images/json",
				"GET /system/df?type=build-cache",
				"GET /system/df?type=volume",
			},
			want: PruneResult{
				Containers: &PruneCategoryResult{
					Count:            1,
					SpaceReclaimed:   250,
					ProtectedSkipped: 1,
				},
				Networks: &PruneCategoryResult{Count: 1},
				Images: &PruneCategoryResult{
					Count:            1,
					SpaceReclaimed:   300,
					ProtectedSkipped: 1,
				},
				BuildCache: &PruneCategoryResult{Count: 3, SpaceReclaimed: 720},
				Volumes:    &PruneCategoryResult{Count: 1, SpaceReclaimed: 700},
			},
		},
		{
			name: "protect override, no window, all images",
			policy: PrunePolicy{
				Containers: true, Networks: true, Images: true, BuildCache: true, Volumes: true,
				AllImages: true, ProtectOverride: true, DryRun: true,
			},
			wire: []string{
				"GET /containers/json?all=1&size=1",
				"GET /networks",
				"GET /networks/n-free",
				"GET /networks/n-busy",
				"GET /networks/n-prot",
				"GET /networks/n-new",
				"GET /containers/json?all=1",
				"GET /images/json",
				"GET /system/df?type=build-cache",
				"GET /system/df?type=volume",
			},
			want: PruneResult{
				Containers: &PruneCategoryResult{Count: 3, SpaceReclaimed: 287},
				Networks:   &PruneCategoryResult{Count: 3},
				Images:     &PruneCategoryResult{Count: 4, SpaceReclaimed: 1549},
				BuildCache: &PruneCategoryResult{Count: 4, SpaceReclaimed: 780},
				Volumes:    &PruneCategoryResult{Count: 2, SpaceReclaimed: 755},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, pruneRoutes())

			got, err := cli.PruneNode(t.Context(), tc.policy)
			if err != nil {
				t.Fatalf("prune plan: %v", err)
			}

			assertWire(t, engine, tc.wire...)
			assertPruneResult(t, got, &tc.want)
		})
	}
}

func assertPruneResult(t *testing.T, got, want *PruneResult) {
	t.Helper()

	categories := []struct {
		name      string
		got, want *PruneCategoryResult
	}{
		{"containers", got.Containers, want.Containers},
		{"networks", got.Networks, want.Networks},
		{"images", got.Images, want.Images},
		{"build cache", got.BuildCache, want.BuildCache},
		{"volumes", got.Volumes, want.Volumes},
	}

	for _, category := range categories {
		if !reflect.DeepEqual(category.got, category.want) {
			t.Errorf("%s = %+v, want %+v", category.name, category.got, category.want)
		}
	}
}

// TestComputedPin_DiskUsage pins the reclaimable figures from an API 1.47 answer: shared image
// layers counted once, running containers and in-use or shared records left out, a volume of
// unknown size never counted as free.
func TestComputedPin_DiskUsage(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /system/df": jsonResponse(pinDiskUsage),
	})

	got, err := cli.DiskUsage(t.Context(), DiskUsageOptions{Volumes: true})
	if err != nil {
		t.Fatalf("disk usage: %v", err)
	}

	want := ReclaimableUsage{Images: 5000, Containers: 287, Volumes: 766, BuildCache: 380}
	if *got != want {
		t.Errorf("reclaimable = %+v, want %+v", *got, want)
	}
}

// TestComputedPin_NetworkIPAM pins the IPAM map the inventory carries: an absent gateway is an
// empty string, an empty config list stays an empty list, and IPv6 text is kept as written.
func TestComputedPin_NetworkIPAM(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /networks": jsonResponse(pinNetworks),
	})

	networks, err := cli.ListNetworks(t.Context())
	if err != nil {
		t.Fatalf("list networks: %v", err)
	}

	got := map[string]map[string]any{}
	for _, network := range networks {
		got[network.NetworkID] = network.IPAM
	}

	none := map[string]any{"driver": "default", "configs": []map[string]string{}}
	want := map[string]map[string]any{
		"n-bridge": {"driver": "default", "configs": []map[string]string{
			{"subnet": "172.17.0.0/16", "gateway": "172.17.0.1"},
		}},
		"n-free": {"driver": "default", "configs": []map[string]string{
			{"subnet": "172.20.0.0/16", "gateway": "172.20.0.1"},
		}},
		"n-busy": {"driver": "default", "configs": []map[string]string{
			{"subnet": "172.21.0.0/16", "gateway": ""},
		}},
		"n-prot": none,
		"n-swarm": {"driver": "default", "configs": []map[string]string{
			{"subnet": "10.0.1.0/24", "gateway": "10.0.1.1"},
			{"subnet": "fd00:1::/64", "gateway": "fd00:1::1"},
		}},
		"n-new": none,
		"n-cfg": none,
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("ipam = %+v\nwant %+v", got, want)
	}
}

// TestComputedPin_ContainerPortsAndState pins the port strings, the state and the health the
// inventory reports: a binding with no host address is the bare container port, and IPv6 keeps
// its own spelling.
func TestComputedPin_ContainerPortsAndState(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /containers/json": jsonResponse(pinContainers),
		"GET /images/sha256:img-used/json": jsonResponse(`{"Id": "sha256:img-used",
			"RepoTags": ["registry.example/shop/web:1.2"],
			"RepoDigests": ["registry.example/shop/web@` + pinDigestOld + `"],
			"Os": "linux", "Architecture": "amd64", "Size": 5000, "Config": {}, "RootFS": {"Type": "layers"}}`),
		"GET /containers/c-run/json": jsonResponse(
			`{"Id": "c-run", "Created": "` + pinCreatedOld + `",
			"Path": "nginx", "Args": [], "Name": "/shop-web-1", "RestartCount": 2,
			"State": {"Status": "running", "Running": true, "Paused": false, "Restarting": false,
			  "OOMKilled": false, "Dead": false, "Pid": 42, "ExitCode": 0, "Error": "",
			  "StartedAt": "` + pinCreatedOld + `", "FinishedAt": "0001-01-01T00:00:00Z",
			  "Health": {"Status": "healthy", "FailingStreak": 0, "Log": []}},
			"Image": "sha256:img-used", "HostConfig": {"LogConfig": {"Type": "json-file"}},
			"Config": {"Image": "registry.example/shop/web:1.2"}, "Mounts": [],
			"NetworkSettings": {"Networks": {}}}`,
		),
		"GET /containers/c-old/json": jsonResponse(`{"Id": "c-old", "RestartCount": 0,
			"State": {"Status": "exited", "Running": false, "OOMKilled": true, "ExitCode": 137,
			  "Error": "", "StartedAt": "2026-01-02T03:04:05.123456789Z",
			  "FinishedAt": "2026-01-02T05:00:00.5+01:00"}}`),
		// A container whose start failed: the daemon leaves it created, with the reason in Error,
		// the runtime's exit code, and zero times for a run that never happened.
		"GET /containers/c-new/json": jsonResponse(`{"Id": "c-new", "RestartCount": 0,
			"State": {"Status": "created", "Running": false, "OOMKilled": false, "ExitCode": 127,
			  "Error": "exec: \"nope\": executable file not found in $PATH",
			  "StartedAt": "0001-01-01T00:00:00Z", "FinishedAt": "0001-01-01T00:00:00Z"}}`),
	})

	containers, err := cli.ListContainers(t.Context())
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}

	type facts struct {
		ports        []string
		status       string
		health       string
		stateKnown   bool
		restarts     int64
		imageDigest  string
		platformOS   string
		platformArch string
		startedAt    string
		finishedAt   string
		exitCode     *int64
		oomKilled    *bool
		startError   *string
	}

	got := map[string]facts{}
	for _, info := range containers {
		got[info.ContainerID] = facts{
			ports: info.Ports, status: info.Status, health: info.HealthStatus,
			stateKnown: info.StateKnown, restarts: info.RestartCount, imageDigest: info.ImageDigest,
			platformOS: info.PlatformOS, platformArch: info.PlatformArch,
			startedAt: info.StartedAt, finishedAt: info.FinishedAt,
			exitCode: info.ExitCode, oomKilled: info.OOMKilled, startError: info.Error,
		}
	}

	webDigest := "registry.example/shop/web@" + pinDigestOld
	want := map[string]facts{
		"c-run": {
			ports:  []string{"0.0.0.0:8080->80/tcp", ":::8080->80/tcp", "443/tcp"},
			status: "running", health: "healthy", stateKnown: true, restarts: 2,
			imageDigest: webDigest, platformOS: "linux", platformArch: "amd64",
			// The zero FinishedAt of a container that has never stopped is no time at all.
			startedAt: pinCreatedOld, exitCode: new(int64(0)), oomKilled: new(false),
			startError: new(""),
		},
		"c-old": {
			status: "exited", stateKnown: true, imageDigest: webDigest,
			platformOS: "linux", platformArch: "amd64",
			// Nanoseconds and offsets normalised to RFC 3339 UTC, like every other inventory time.
			startedAt: "2026-01-02T03:04:05Z", finishedAt: "2026-01-02T04:00:00Z",
			exitCode: new(int64(137)), oomKilled: new(true), startError: new(""),
		},
		"c-new": {
			status: "created", stateKnown: true, exitCode: new(int64(127)), oomKilled: new(false),
			startError: new(`exec: "nope": executable file not found in $PATH`),
		},
		// Inspect answers not-found for the rest: still reported, state unknown.
		"c-prot":     {status: "exited"},
		"c-prot-run": {status: "running"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("containers = %+v\nwant %+v", got, want)
	}
}

// TestComputedPin_MovedTagKeepsDeclaredReference: once the tag a container was created from moves to
// another image, the summary reports the image ID in its place. The inventory keeps the reference the
// container was declared with, from its config, and picks the digest by that reference's repository.
// A container run from an ID has no name anywhere, and keeps the ID.
func TestComputedPin_MovedTagKeepsDeclaredReference(t *testing.T) {
	t.Parallel()

	const movedImageID = "sha256:3333333333333333333333333333333333333333333333333333333333333333"

	summary := `[
	  {"Id": "c-moved", "Names": ["/moved"], "Image": "` + movedImageID + `", "ImageID": "` + movedImageID + `",
	   "Command": "nginx", "Created": ` + pinOld + `, "Ports": [], "Labels": {}, "State": "running",
	   "Status": "Up", "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []},
	  {"Id": "c-byid", "Names": ["/byid"], "Image": "` + movedImageID + `", "ImageID": "` + movedImageID + `",
	   "Command": "nginx", "Created": ` + pinOld + `, "Ports": [], "Labels": {}, "State": "running",
	   "Status": "Up", "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []},
	  {"Id": "c-tagged", "Names": ["/tagged"], "Image": "registry.example/shop/web:1.2", "ImageID": "` + movedImageID + `",
	   "Command": "nginx", "Created": ` + pinOld + `, "Ports": [], "Labels": {}, "State": "running",
	   "Status": "Up", "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {}}, "Mounts": []}
	]`

	inspect := func(id, configImage string) cannedResponse {
		return jsonResponse(`{"Id": "` + id + `", "RestartCount": 0,
			"State": {"Status": "running", "Running": true, "ExitCode": 0, "Error": "",
			  "StartedAt": "` + pinCreatedOld + `", "FinishedAt": "0001-01-01T00:00:00Z"},
			"Image": "` + movedImageID + `", "Config": {"Image": "` + configImage + `"}}`)
	}

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /containers/json": jsonResponse(summary),
		// The first repo digest is another repository's, so only the corrected reference picks the
		// right one.
		"GET /images/" + movedImageID + "/json": jsonResponse(`{"Id": "` + movedImageID + `",
			"RepoTags": [], "RepoDigests": ["mirror.example/other@` + pinDigestNew + `",
			  "registry.example/shop/web@` + pinDigestOld + `"],
			"Os": "linux", "Architecture": "amd64", "Size": 5000, "Config": {}, "RootFS": {"Type": "layers"}}`),
		"GET /containers/c-moved/json":  inspect("c-moved", "registry.example/shop/web:1.2"),
		"GET /containers/c-byid/json":   inspect("c-byid", movedImageID),
		"GET /containers/c-tagged/json": inspect("c-tagged", "registry.example/shop/web:1.1"),
	})

	containers, err := cli.ListContainers(t.Context())
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}

	type ref struct{ imageRef, digest string }

	got := map[string]ref{}
	for _, info := range containers {
		got[info.ContainerID] = ref{info.ImageRef, info.ImageDigest}
	}

	want := map[string]ref{
		"c-moved": {"registry.example/shop/web:1.2", "registry.example/shop/web@" + pinDigestOld},
		"c-byid":  {movedImageID, "mirror.example/other@" + pinDigestNew},
		// A summary that already names a reference keeps it: the config is consulted only for an ID.
		"c-tagged": {"registry.example/shop/web:1.2", "registry.example/shop/web@" + pinDigestOld},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("containers = %+v\nwant %+v", got, want)
	}
}

// TestComputedPin_EngineInspect pins the served engine document, the insecure-registry CIDRs in
// particular: each one in the daemon's own notation, in the daemon's order.
func TestComputedPin_EngineInspect(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /info": jsonResponse(pinInfo),
	})

	raw, err := cli.EngineInspect(t.Context())
	if err != nil {
		t.Fatalf("engine inspect: %v", err)
	}

	want := canonicalJSON(`{
	  "ID": "ENGINE-1", "Name": "node-1", "ServerVersion": "27.5.1", "OSType": "linux",
	  "OperatingSystem": "Debian GNU/Linux 12 (bookworm)", "KernelVersion": "6.1.0",
	  "Architecture": "x86_64", "NCPU": 4, "MemTotal": 8589934592, "Driver": "overlay2",
	  "DriverStatus": [["Backing Filesystem", "extfs"]], "DockerRootDir": "/var/lib/docker",
	  "Containers": 3, "ContainersRunning": 1, "ContainersPaused": 0, "ContainersStopped": 2,
	  "Images": 5, "LoggingDriver": "json-file", "CgroupDriver": "systemd", "CgroupVersion": "2",
	  "DefaultRuntime": "runc", "Runtimes": ["io.containerd.runc.v2", "runc"],
	  "Plugins": {"Volume": ["local"], "Network": ["bridge", "host", "overlay"],
	    "Authorization": [], "Log": ["json-file", "local"]},
	  "Labels": [], "Warnings": [],
	  "Swarm": {"LocalNodeState": "active", "ControlAvailable": true, "NodeID": "node1id",
	    "NodeAddr": "10.0.0.2", "Managers": 1, "Nodes": 2},
	  "RegistryConfig": {"IndexConfigs": ["docker.io", "registry.example"], "Mirrors": [],
	    "InsecureRegistryCIDRs": ["127.0.0.0/8", "::1/128", "10.20.0.0/16"]}
	}`)

	if got := canonicalJSON(string(raw)); got != want {
		t.Errorf("engine inspect =\n%s\nwant\n%s", got, want)
	}
}

// pinInfo is GET /info at API 1.47, trimmed to what a daemon of that version sends for the fields
// the projection reads, plus a few it must drop.
const pinInfo = `{
  "ID": "ENGINE-1", "Containers": 3, "ContainersRunning": 1, "ContainersPaused": 0,
  "ContainersStopped": 2, "Images": 5, "Driver": "overlay2",
  "DriverStatus": [["Backing Filesystem", "extfs"]],
  "Plugins": {"Volume": ["local"], "Network": ["bridge", "host", "overlay"], "Authorization": null,
    "Log": ["json-file", "local"]},
  "MemoryLimit": true, "SwapLimit": true, "CpuCfsPeriod": true, "CpuCfsQuota": true,
  "CPUShares": true, "CPUSet": true, "PidsLimit": true, "IPv4Forwarding": true,
  "Debug": false, "NFd": 30, "OomKillDisable": false, "NGoroutines": 50,
  "SystemTime": "2026-01-01T00:00:00Z", "LoggingDriver": "json-file", "CgroupDriver": "systemd",
  "CgroupVersion": "2", "NEventsListener": 1, "KernelVersion": "6.1.0",
  "OperatingSystem": "Debian GNU/Linux 12 (bookworm)", "OSVersion": "12", "OSType": "linux",
  "Architecture": "x86_64", "IndexServerAddress": "https://index.docker.io/v1/",
  "RegistryConfig": {
    "AllowNondistributableArtifactsCIDRs": null, "AllowNondistributableArtifactsHostnames": null,
    "InsecureRegistryCIDRs": ["127.0.0.0/8", "::1/128", "10.20.0.0/16"],
    "IndexConfigs": {
      "docker.io": {"Name": "docker.io", "Mirrors": [], "Secure": true, "Official": true},
      "registry.example": {"Name": "registry.example", "Mirrors": [], "Secure": true, "Official": false}
    },
    "Mirrors": null
  },
  "NCPU": 4, "MemTotal": 8589934592, "GenericResources": null, "DockerRootDir": "/var/lib/docker",
  "HttpProxy": "http://user:secret@proxy.example:3128", "HttpsProxy": "", "NoProxy": "",
  "Name": "node-1", "Labels": [], "ExperimentalBuild": false, "ServerVersion": "27.5.1",
  "Runtimes": {"io.containerd.runc.v2": {"path": "runc"}, "runc": {"path": "runc"}},
  "DefaultRuntime": "runc",
  "Swarm": {"NodeID": "node1id", "NodeAddr": "10.0.0.2", "LocalNodeState": "active",
    "ControlAvailable": true, "Error": "", "RemoteManagers": [{"NodeID": "node1id",
    "Addr": "10.0.0.2:2377"}], "Nodes": 2, "Managers": 1},
  "LiveRestoreEnabled": false, "Isolation": "", "InitBinary": "docker-init",
  "ContainerdCommit": {"ID": "abc"}, "RuncCommit": {"ID": "def"}, "InitCommit": {"ID": "ghi"},
  "SecurityOptions": ["name=seccomp,profile=builtin", "name=cgroupns"], "Warnings": null
}`

// TestComputedPin_ArchIsNormalisedAtTheBoundary: Docker reports a node's and an engine's
// architecture as the kernel does. The agent reports the spelling image indexes use, with the
// variant the kernel name implies, so the controller never sees x86_64 or armv7l.
func TestComputedPin_ArchIsNormalisedAtTheBoundary(t *testing.T) {
	t.Parallel()

	node := func(id, arch string) string {
		return `{"ID": "` + id + `", "Version": {"Index": 5},
		  "Spec": {"Role": "worker", "Availability": "active"},
		  "Description": {"Hostname": "` + id + `", "Platform": {"Architecture": "` + arch + `", "OS": "linux"},
		    "Engine": {"EngineVersion": "27.5.1"}, "Resources": {}},
		  "Status": {"State": "ready", "Addr": "10.0.0.1"}}`
	}

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /info": jsonResponse(pinInfo),
		"GET /nodes": jsonResponse(
			`[` + node("n-x86", "x86_64") + `,` + node("n-arm64", "aarch64") + `,` +
				node("n-armv7", "armv7l") + `,` + node("n-oci", "amd64") + `]`,
		),
	})

	info, err := cli.Info(t.Context())
	if err != nil {
		t.Fatalf("info: %v", err)
	}

	if info.Arch != "amd64" {
		t.Errorf("engine arch = %q, want amd64", info.Arch)
	}

	nodes, err := cli.NodeList(t.Context())
	if err != nil {
		t.Fatalf("node list: %v", err)
	}

	got := map[string]string{}
	for _, listed := range nodes {
		got[listed.NodeID] = listed.Arch
	}

	want := map[string]string{
		"n-x86":   "amd64",
		"n-arm64": "arm64",
		"n-armv7": "arm/v7",
		"n-oci":   "amd64",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("node arches = %v, want %v", got, want)
	}
}
