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
	"net/netip"
	"reflect"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// The Docker SDK calls themselves are exercised against a real daemon in test/integration (DinD).
// These cover the pure shaping logic for the v0.6 consumer-inventory evidence — no Docker
// dependency.

func TestContainerNetworkRefs_SortedAndIdentityOnly(t *testing.T) {
	t.Parallel()

	settings := &container.NetworkSettingsSummary{
		Networks: map[string]*network.EndpointSettings{
			"zeta":   {NetworkID: "net-z", IPAddress: netip.MustParseAddr("10.0.0.9")},
			"alpha":  {NetworkID: "net-a", IPAddress: netip.MustParseAddr("10.0.0.2")},
			"orphan": nil,
		},
	}

	got := containerNetworkRefs(settings)

	want := []ObjectRef{
		{ID: "net-a", Name: "alpha"},
		{Name: "orphan"},
		{ID: "net-z", Name: "zeta"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("refs: got %+v, want %+v", got, want)
	}
}

// TestContainerNetworkRefs_StableAcrossCalls guards the reason the refs are sorted at all: Go
// randomizes map iteration order, so an unsorted list would produce a different JSON array on every
// collection cycle and rewrite containers.networks_json for containers that have not changed.
func TestContainerNetworkRefs_StableAcrossCalls(t *testing.T) {
	t.Parallel()

	settings := &container.NetworkSettingsSummary{
		Networks: map[string]*network.EndpointSettings{
			"n1": {NetworkID: "id1"},
			"n2": {NetworkID: "id2"},
			"n3": {NetworkID: "id3"},
			"n4": {NetworkID: "id4"},
			"n5": {NetworkID: "id5"},
		},
	}

	first := containerNetworkRefs(settings)

	for range 20 {
		if !reflect.DeepEqual(containerNetworkRefs(settings), first) {
			t.Fatal("network refs must be stable across calls, not map-iteration order")
		}
	}
}

func TestContainerNetworkRefs_Empty(t *testing.T) {
	t.Parallel()

	// Never nil: an empty list is the positive claim "attached to nothing", and only that claim
	// can retire a network's last consumer. nil would mean "not reported" and preserve stale
	// attachments forever.
	if got := containerNetworkRefs(nil); got == nil || len(got) != 0 {
		t.Errorf("nil settings: got %+v, want non-nil empty", got)
	}

	if got := containerNetworkRefs(&container.NetworkSettingsSummary{}); got == nil ||
		len(got) != 0 {
		t.Errorf("empty settings: got %+v, want non-nil empty", got)
	}
}

// TestContainerMountRefs_DropsHostSource is the disclosure guard: the host-side Source path must
// never leave the agent, for named volumes (where it is Docker's internal storage location) or for
// bind mounts (where it is raw host filesystem layout).
func TestContainerMountRefs_DropsHostSource(t *testing.T) {
	t.Parallel()

	mounts := []container.MountPoint{
		{
			Type:        mount.TypeVolume,
			Name:        "pgdata",
			Source:      "/var/lib/docker/volumes/pgdata/_data",
			Destination: "/var/lib/postgresql/data",
			Driver:      dockerLocalScope,
		},
		{
			Type:        mount.TypeBind,
			Source:      "/home/operator/secrets",
			Destination: "/run/secrets",
		},
	}

	got := containerMountRefs(mounts)

	want := []MountRef{
		{
			Type:        "volume",
			Name:        "pgdata",
			Destination: "/var/lib/postgresql/data",
			Driver:      dockerLocalScope,
		},
		{Type: "bind", Destination: "/run/secrets"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mounts: got %+v, want %+v", got, want)
	}

	if got := containerMountRefs(nil); got == nil || len(got) != 0 {
		t.Errorf("nil mounts: got %+v, want non-nil empty", got)
	}
}

func TestContainerPlatform(t *testing.T) {
	t.Parallel()

	summary := &container.Summary{
		ImageManifestDescriptor: &ocispec.Descriptor{
			Platform: &ocispec.Platform{OS: "linux", Architecture: "arm64"},
		},
	}

	osName, arch := containerPlatform(summary)
	if osName != "linux" || arch != "arm64" {
		t.Errorf("platform: got %q/%q, want linux/arm64", osName, arch)
	}

	// Older daemons and image stores that do not populate the descriptor: unknown, not guessed.
	osName, arch = containerPlatform(&container.Summary{})
	if osName != "" || arch != "" {
		t.Errorf("absent descriptor: got %q/%q, want empty/empty", osName, arch)
	}

	osName, arch = containerPlatform(&container.Summary{
		ImageManifestDescriptor: &ocispec.Descriptor{},
	})
	if osName != "" || arch != "" {
		t.Errorf("descriptor with no platform: got %q/%q, want empty/empty", osName, arch)
	}
}

// TestApplyImageFacts covers the platform fallback that makes a Compose digest refresh reachable on
// a classic-graphdriver daemon.
//
// Only a daemon using the containerd image store populates Summary.ImageManifestDescriptor, so on
// the more common configuration the container's platform is unknown — and an unknown platform
// refuses every refresh, because the image check it was made against cannot be tied to what is
// running. The image's own inspect answers the same question about the same image.
func TestRefIsImageID(t *testing.T) {
	t.Parallel()

	const fullID = "sha256:3333333333333333333333333333333333333333333333333333333333333333"

	cases := []struct {
		name    string
		ref     string
		imageID string
		want    bool
	}{
		{"full_id", fullID, fullID, true},
		{"full_id_without_image_id", fullID, "", true},
		{"short_id", "333333333333", fullID, true},
		{
			"bare_hex",
			"3333333333333333333333333333333333333333333333333333333333333333",
			fullID,
			true,
		},
		{"equals_an_unusual_image_id", "img-1", "img-1", true},
		{"tag", "registry.example/shop/web:1.2", fullID, false},
		{"library_name", "nginx", fullID, false},
		{"digest_pinned", "nginx@" + fullID, fullID, false},
		{"empty_ref_and_id", "", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := refIsImageID(tc.ref, tc.imageID); got != tc.want {
				t.Errorf("refIsImageID(%q, %q) = %v, want %v", tc.ref, tc.imageID, got, tc.want)
			}
		})
	}
}

func TestApplyImageFacts(t *testing.T) {
	t.Parallel()

	// The descriptor answered, so the image inspect must not overwrite it.
	info := ContainerInfo{PlatformOS: "linux", PlatformArch: "arm64"}
	applyImageFacts(&info, imageFacts{os: "linux", arch: "amd64"})

	if info.PlatformOS != "linux" || info.PlatformArch != "arm64" {
		t.Errorf("descriptor overridden: got %q/%q, want linux/arm64",
			info.PlatformOS, info.PlatformArch)
	}

	// The descriptor said nothing, so the image's own platform stands in.
	info = ContainerInfo{}
	applyImageFacts(&info, imageFacts{os: "linux", arch: "amd64"})

	if info.PlatformOS != "linux" || info.PlatformArch != "amd64" {
		t.Errorf("fallback: got %q/%q, want linux/amd64", info.PlatformOS, info.PlatformArch)
	}

	// Neither source answered: unknown, never the node's platform.
	info = ContainerInfo{}
	applyImageFacts(&info, imageFacts{})

	if info.PlatformOS != "" || info.PlatformArch != "" {
		t.Errorf("no source: got %q/%q, want empty/empty", info.PlatformOS, info.PlatformArch)
	}

	// A half-answer names no platform, and keeping the half would be reported as a known one.
	info = ContainerInfo{PlatformOS: "linux"}
	applyImageFacts(&info, imageFacts{os: "", arch: "amd64"})

	if info.PlatformOS != "" || info.PlatformArch != "" {
		t.Errorf("half answer: got %q/%q, want empty/empty", info.PlatformOS, info.PlatformArch)
	}

	// The digests still come from the inspect, and an image with none leaves them empty.
	info = ContainerInfo{ImageRef: "registry.example/app:1"}
	applyImageFacts(&info, imageFacts{
		repoDigests: []string{"registry.example/app@sha256:abc"},
		os:          "linux",
		arch:        "amd64",
	})

	if info.ImageDigest != "registry.example/app@sha256:abc" {
		t.Errorf("digest: got %q", info.ImageDigest)
	}
}

// TestResolveServiceNetworkRefs_IDsAndNamesNotGuessed is the core of ObjectRef's contract: a
// declared network target may be an ID or a name, and only the ones Docker resolved into an
// endpoint carry a definite ID. An unresolvable target must be reported as a name, never as an ID
// that would silently match nothing — or the wrong network.
func TestResolveServiceNetworkRefs_IDsAndNamesNotGuessed(t *testing.T) {
	t.Parallel()

	svc := &swarm.Service{
		Spec: swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{
				Networks: []swarm.NetworkAttachmentConfig{
					{Target: "net-resolved-id"},
					{Target: "frontend"},
					{Target: ""}, // skipped
				},
			},
		},
		Endpoint: swarm.Endpoint{
			VirtualIPs: []swarm.EndpointVirtualIP{
				{NetworkID: "net-resolved-id"},
				{NetworkID: "net-ingress"}, // attached by Docker, never declared
			},
		},
	}

	got := resolveServiceNetworkRefs(svc, nil)

	want := []ObjectRef{
		{ID: "net-resolved-id"},
		{Target: "frontend"},
		{ID: "net-ingress"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("network refs: got %+v, want %+v", got, want)
	}
}

// TestRealExtractionPathsNeverReturnNilForEmpty is the guard for the whole nil-versus-empty
// contract, asserted at the two entry points production actually uses. If a container attached to
// nothing, or a service referencing nothing, came out of these with nil lists, the receiver would
// read that as "this agent does not report the field" and COALESCE the previous values back —
// leaving a resource's last consumer recorded forever after it was genuinely detached.
func TestRealExtractionPathsNeverReturnNilForEmpty(t *testing.T) {
	t.Parallel()

	info := containerInfoFromSummary(&container.Summary{ID: "bare"}, "2026-01-01T00:00:00Z")

	if info.Networks == nil {
		t.Error("ContainerInfo.Networks from a bare summary must be empty, not nil")
	}

	if info.Mounts == nil {
		t.Error("ContainerInfo.Mounts from a bare summary must be empty, not nil")
	}

	svc := serviceInfoFromSwarm(&swarm.Service{ID: "bare"}, nil, "2026-01-01T00:00:00Z")

	if svc.NetworkRefs == nil {
		t.Error("ServiceInfo.NetworkRefs from a bare service must be empty, not nil")
	}

	if svc.ConfigRefs == nil {
		t.Error("ServiceInfo.ConfigRefs from a bare service must be empty, not nil")
	}

	if svc.SecretRefs == nil {
		t.Error("ServiceInfo.SecretRefs from a bare service must be empty, not nil")
	}
}

// TestResolveServiceNetworkRefs_DNSRRServiceHasNoVirtualIPs is why an unmatched target is reported
// as an unresolved Target rather than as a name. A service with endpoint_mode: dnsrr has no
// VirtualIPs at all, so VirtualIP presence cannot rule an ID out — recording its perfectly valid ID
// targets as names would produce references matching no network, which the consumer projection
// reads as "these networks are unused".
func TestResolveServiceNetworkRefs_DNSRRServiceHasNoVirtualIPs(t *testing.T) {
	t.Parallel()

	svc := &swarm.Service{
		Spec: swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{
				Networks: []swarm.NetworkAttachmentConfig{
					{Target: "o8dm4dnnhzu9x1n1nqk3xhpzy"}, // a real network ID
					{Target: "frontend"},                  // a name
				},
			},
			EndpointSpec: &swarm.EndpointSpec{Mode: swarm.ResolutionModeDNSRR},
		},
		// No VirtualIPs: dnsrr services never get one.
	}

	got := resolveServiceNetworkRefs(svc, nil)

	want := []ObjectRef{
		{Target: "o8dm4dnnhzu9x1n1nqk3xhpzy"},
		{Target: "frontend"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("network refs: got %+v, want %+v", got, want)
	}

	for idx := range got {
		if got[idx].Name != "" {
			t.Errorf("refs[%d]: an undecidable target must not be asserted as a name", idx)
		}
	}
}

// TestResolveServiceNetworkRefs_DeprecatedTopLevelSpec covers services created by older clients,
// which populate the deprecated top-level Spec.Networks instead of TaskTemplate.Networks. Ignoring
// it would silently drop real attachments and let a network look unused. The SDK's types no longer
// have the field, so the input is the daemon's own JSON, decoded the way ListServices decodes it.
func TestResolveServiceNetworkRefs_DeprecatedTopLevelSpec(t *testing.T) {
	t.Parallel()

	got := refsFromRawService(t, `{
	  "ID": "legacy",
	  "Spec": {"Name": "legacy", "Networks": [{"Target": "legacy-net"}]}
	}`)

	want := []ObjectRef{{Target: "legacy-net"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("network refs: got %+v, want %+v", got, want)
	}
}

// TestResolveServiceNetworkRefs_DeduplicatesAcrossSources: the same network declared in both the
// task template and the deprecated top-level field must produce one reference, not two.
func TestResolveServiceNetworkRefs_DeduplicatesAcrossSources(t *testing.T) {
	t.Parallel()

	got := refsFromRawService(t, `{
	  "ID": "both",
	  "Spec": {
	    "Name": "both",
	    "TaskTemplate": {"Networks": [{"Target": "shared"}, {"Target": "shared"}]},
	    "Networks": [{"Target": "shared"}]
	  },
	  "Endpoint": {"VirtualIPs": [{"NetworkID": "vip"}, {"NetworkID": "vip"}]}
	}`)

	want := []ObjectRef{{Target: "shared"}, {ID: "vip"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("network refs: got %+v, want %+v", got, want)
	}
}

// refsFromRawService decodes one service as the raw service list does and resolves its network
// references.
func refsFromRawService(t *testing.T, raw string) []ObjectRef {
	t.Helper()

	decoded, err := decodeRawService(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("decode service: %v", err)
	}

	return resolveServiceNetworkRefs(&decoded.service, decoded.legacyTargets)
}

func TestResolveServiceNetworkRefs_None(t *testing.T) {
	t.Parallel()

	if got := resolveServiceNetworkRefs(&swarm.Service{}, nil); got == nil || len(got) != 0 {
		t.Errorf("no networks: got %+v, want non-nil empty", got)
	}
}

// TestResolveServiceConfigAndSecretRefs_IdentityOnly: configs and secrets are reported by ID and
// name only. The reference's file target (mount path, uid/gid, mode) says how the object is
// delivered, not which object is in use, and a secret's value is not present in the reference at
// all — nor is it ever read.
func TestResolveServiceConfigAndSecretRefs_IdentityOnly(t *testing.T) {
	t.Parallel()

	svc := &swarm.Service{
		Spec: swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{
				ContainerSpec: &swarm.ContainerSpec{
					Configs: []*swarm.ConfigReference{
						{
							ConfigID:   "cfg-1",
							ConfigName: "nginx-conf",
							File:       &swarm.ConfigReferenceFileTarget{Name: "/etc/nginx.conf"},
						},
						nil,
					},
					Secrets: []*swarm.SecretReference{
						{
							SecretID:   "sec-1",
							SecretName: "db-password",
							File:       &swarm.SecretReferenceFileTarget{Name: "/run/secrets/db"},
						},
						nil,
					},
				},
			},
		},
	}

	gotConfigs := resolveServiceConfigRefs(svc)
	if want := []ObjectRef{
		{ID: "cfg-1", Name: "nginx-conf"},
	}; !reflect.DeepEqual(
		gotConfigs,
		want,
	) {
		t.Errorf("config refs: got %+v, want %+v", gotConfigs, want)
	}

	gotSecrets := resolveServiceSecretRefs(svc)
	if want := []ObjectRef{
		{ID: "sec-1", Name: "db-password"},
	}; !reflect.DeepEqual(
		gotSecrets,
		want,
	) {
		t.Errorf("secret refs: got %+v, want %+v", gotSecrets, want)
	}
}

// updatingService builds a service mid-rollout whose previous spec references objects the current
// spec no longer does — the shape a Swarm rolling update produces while old and new tasks run side
// by side.
func updatingService(state swarm.UpdateState) *swarm.Service {
	return &swarm.Service{
		Spec: swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{
				Networks: []swarm.NetworkAttachmentConfig{{Target: "new-net"}},
				ContainerSpec: &swarm.ContainerSpec{
					Configs: []*swarm.ConfigReference{
						{ConfigID: "cfg-new", ConfigName: "new-conf"},
					},
					Secrets: []*swarm.SecretReference{
						{SecretID: "sec-new", SecretName: "new-secret"},
					},
				},
			},
		},
		PreviousSpec: &swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{
				Networks: []swarm.NetworkAttachmentConfig{{Target: "old-net"}},
				ContainerSpec: &swarm.ContainerSpec{
					Configs: []*swarm.ConfigReference{
						{ConfigID: "cfg-old", ConfigName: "old-conf"},
					},
					Secrets: []*swarm.SecretReference{
						{SecretID: "sec-old", SecretName: "old-secret"},
					},
				},
			},
		},
		UpdateStatus: &swarm.UpdateStatus{State: state},
	}
}

func refIDs(refs []ObjectRef) []string {
	ids := make([]string, 0, len(refs))
	for idx := range refs {
		ids = append(ids, refs[idx].ID+"|"+refs[idx].Name+"|"+refs[idx].Target)
	}

	return ids
}

// TestResolveServiceRefs_InFlightRolloutIncludesPreviousSpec covers the non-terminal update states.
// A rolling update runs old and new tasks side by side, so a config, secret or network the previous
// spec named may still be mounted by a running task. Reading only the current spec would report it
// consumed by nothing, and the projection would call it safe to remove while it is in use.
func TestResolveServiceRefs_InFlightRolloutIncludesPreviousSpec(t *testing.T) {
	t.Parallel()

	inFlight := []swarm.UpdateState{
		swarm.UpdateStateUpdating,
		swarm.UpdateStatePaused,
		swarm.UpdateStateRollbackStarted,
		swarm.UpdateStateRollbackPaused,
	}

	for _, state := range inFlight {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			svc := updatingService(state)

			gotConfigs := refIDs(resolveServiceConfigRefs(svc))
			wantConfigs := []string{"cfg-new|new-conf|", "cfg-old|old-conf|"}

			if !reflect.DeepEqual(gotConfigs, wantConfigs) {
				t.Errorf("config refs: got %v, want %v", gotConfigs, wantConfigs)
			}

			gotSecrets := refIDs(resolveServiceSecretRefs(svc))
			wantSecrets := []string{"sec-new|new-secret|", "sec-old|old-secret|"}

			if !reflect.DeepEqual(gotSecrets, wantSecrets) {
				t.Errorf("secret refs: got %v, want %v", gotSecrets, wantSecrets)
			}

			gotNetworks := refIDs(resolveServiceNetworkRefs(svc, nil))
			wantNetworks := []string{"||new-net", "||old-net"}

			if !reflect.DeepEqual(gotNetworks, wantNetworks) {
				t.Errorf("network refs: got %v, want %v", gotNetworks, wantNetworks)
			}
		})
	}
}

// TestResolveServiceRefs_ConvergedRolloutRetiresPreviousSpec is the other side: once the service has
// converged on one spec, the previous spec's references really are retired and must not keep the
// old objects looking in use forever.
func TestResolveServiceRefs_ConvergedRolloutRetiresPreviousSpec(t *testing.T) {
	t.Parallel()

	converged := []swarm.UpdateState{
		swarm.UpdateStateCompleted,
		swarm.UpdateStateRollbackCompleted,
	}

	for _, state := range converged {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			svc := updatingService(state)

			gotConfigs := refIDs(resolveServiceConfigRefs(svc))
			if want := []string{"cfg-new|new-conf|"}; !reflect.DeepEqual(gotConfigs, want) {
				t.Errorf("config refs: got %v, want %v", gotConfigs, want)
			}

			gotSecrets := refIDs(resolveServiceSecretRefs(svc))
			if want := []string{"sec-new|new-secret|"}; !reflect.DeepEqual(gotSecrets, want) {
				t.Errorf("secret refs: got %v, want %v", gotSecrets, want)
			}

			gotNetworks := refIDs(resolveServiceNetworkRefs(svc, nil))
			if want := []string{"||new-net"}; !reflect.DeepEqual(gotNetworks, want) {
				t.Errorf("network refs: got %v, want %v", gotNetworks, want)
			}
		})
	}
}

// TestResolveServiceRefs_UnknownUpdateStateKeepsPreviousSpec: a state this build does not recognize
// must fail safe. Docker only ever adds states describing an update's progress, so assuming
// convergence would retire references whose tasks may still be running.
func TestResolveServiceRefs_UnknownUpdateStateKeepsPreviousSpec(t *testing.T) {
	t.Parallel()

	svc := updatingService(swarm.UpdateState("some_future_state"))

	gotConfigs := refIDs(resolveServiceConfigRefs(svc))
	if want := []string{"cfg-new|new-conf|", "cfg-old|old-conf|"}; !reflect.DeepEqual(
		gotConfigs, want,
	) {
		t.Errorf("config refs: got %v, want %v", gotConfigs, want)
	}
}

// TestResolveServiceRefs_NeverUpdatedIgnoresPreviousSpec: a nil UpdateStatus means the service has
// never been updated, so there is nothing in flight regardless of what PreviousSpec happens to hold.
func TestResolveServiceRefs_NeverUpdatedIgnoresPreviousSpec(t *testing.T) {
	t.Parallel()

	svc := updatingService(swarm.UpdateStateCompleted)
	svc.UpdateStatus = nil

	gotConfigs := refIDs(resolveServiceConfigRefs(svc))
	if want := []string{"cfg-new|new-conf|"}; !reflect.DeepEqual(gotConfigs, want) {
		t.Errorf("config refs: got %v, want %v", gotConfigs, want)
	}
}

// TestResolveServiceRefs_DeduplicatesAcrossSpecs: a reference both specs name must appear once.
func TestResolveServiceRefs_DeduplicatesAcrossSpecs(t *testing.T) {
	t.Parallel()

	svc := updatingService(swarm.UpdateStateUpdating)
	svc.PreviousSpec.TaskTemplate.ContainerSpec.Configs = []*swarm.ConfigReference{
		{ConfigID: "cfg-new", ConfigName: "new-conf"},
	}

	gotConfigs := refIDs(resolveServiceConfigRefs(svc))
	if want := []string{"cfg-new|new-conf|"}; !reflect.DeepEqual(gotConfigs, want) {
		t.Errorf("config refs: got %v, want %v", gotConfigs, want)
	}
}

// TestResolveServiceConfigAndSecretRefs_NilContainerSpec: a service whose task runtime is not a
// container (a plugin or network-attachment runtime) has no ContainerSpec at all.
func TestResolveServiceConfigAndSecretRefs_NilContainerSpec(t *testing.T) {
	t.Parallel()

	svc := &swarm.Service{}

	if got := resolveServiceConfigRefs(svc); got == nil || len(got) != 0 {
		t.Errorf("config refs: got %+v, want non-nil empty", got)
	}

	if got := resolveServiceSecretRefs(svc); got == nil || len(got) != 0 {
		t.Errorf("secret refs: got %+v, want non-nil empty", got)
	}
}
