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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The spec round trip is the IaC-safety half of the SDK migration: a restart or a digest refresh
// sends back the spec the daemon just returned, so every field the SDK's types cannot carry is a
// field the update silently deletes. These fixtures are what a Docker 29 daemon (API 1.56)
// returned for real services, and the pins compare the whole spec sent back against the whole spec
// read, as canonical JSON.
//
// testdata/service-container-kitchen-sink.json is the inspect of a container-runtime service
// created on DinD 29 with every field the v1.56 swagger's ServiceSpec lists set to a non-zero
// value, except:
//   - the deprecated top-level Networks, which RestartService refuses outright
//     (legacynetworks_internal_test.go);
//   - an image mount (ImageOptions): Swarm refuses to create one ("invalid MountType");
//   - Mount.Consistency and BindOptions.CreateMountpoint, ReadOnlyNonRecursive and
//     ReadOnlyForceRecursive: Swarm accepts them on create and does not store them, so a daemon
//     never returns them and an update cannot drop them;
//   - the other runtimes' specs and the other service modes, which exclude the ones set.
//
// testdata/service-plugin-runtime.json is a plugin-runtime service from an experimental DinD 29,
// the only daemon that accepts one. A plugin spec carries no image, so it is pinned for restart
// only; its keys are the lowercase ones the daemon's own type marshals, not the swagger's.
//
// There is no attachment-runtime fixture because no service can have that runtime: the v1.56
// swagger describes NetworkAttachmentSpec as the read-only spec of a non-swarm container attached
// to an overlay network, which is a task the daemon makes for that container, never a service
// anyone can restart or refresh.

const (
	kitchenSinkServiceID = "svc1"
	pluginServiceID      = "svc2"
	// fixtureAPIVersion is the API version the fixtures were captured at.
	fixtureAPIVersion = "1.56"
)

func TestServiceSpecRoundTrip_ContainerRestart(t *testing.T) {
	t.Parallel()

	inspect := readFixture(t, "service-container-kitchen-sink.json")
	cli, engine := startRecordingEngine(t, specRoundTripEngine(kitchenSinkServiceID, inspect))

	err := cli.RestartService(t.Context(), kitchenSinkServiceID)
	if err != nil {
		t.Fatalf("restart service: %v", err)
	}

	body := fixtureSpecBody(t, inspect, func(spec map[string]any) {
		taskTemplate(spec)["ForceUpdate"] = 1
	})

	assertWire(t, engine,
		"GET /services/"+kitchenSinkServiceID+"?insertDefaults=false",
		"POST /services/"+kitchenSinkServiceID+"/update?version=22 "+body,
	)
}

func TestServiceSpecRoundTrip_ContainerRefresh(t *testing.T) {
	t.Parallel()

	inspect := readFixture(t, "service-container-kitchen-sink.json")
	cli, engine := startRecordingEngine(t, specRoundTripEngine(kitchenSinkServiceID, inspect))

	err := cli.RefreshServiceImageDigest(t.Context(), kitchenSinkServiceID, pinDigestNew)
	if err != nil {
		t.Fatalf("refresh service: %v", err)
	}

	body := fixtureSpecBody(t, inspect, func(spec map[string]any) {
		containerSpec, _ := taskTemplate(spec)["ContainerSpec"].(map[string]any)
		containerSpec["Image"] = "registry.example/kitchen/sink:1.0@" + pinDigestNew
	})

	assertWire(t, engine,
		"GET /services/"+kitchenSinkServiceID+"?insertDefaults=false",
		"POST /services/"+kitchenSinkServiceID+"/update?version=22 "+body,
	)
}

func TestServiceSpecRoundTrip_PluginRestart(t *testing.T) {
	t.Parallel()

	inspect := readFixture(t, "service-plugin-runtime.json")
	cli, engine := startRecordingEngine(t, specRoundTripEngine(pluginServiceID, inspect))

	err := cli.RestartService(t.Context(), pluginServiceID)
	if err != nil {
		t.Fatalf("restart service: %v", err)
	}

	body := fixtureSpecBody(t, inspect, func(spec map[string]any) {
		taskTemplate(spec)["ForceUpdate"] = 3
	})

	assertWire(t, engine,
		"GET /services/"+pluginServiceID+"?insertDefaults=false",
		"POST /services/"+pluginServiceID+"/update?version=11 "+body,
	)
}

// TestServiceSpecRoundTrip_KitchenSinkSetsEveryField keeps the fixture honest: each field the
// v1.56 swagger lists for a container-runtime service, bar the exclusions documented at the top of
// this file, is present and non-zero. A fixture that lost one would let the round trip above pass
// while the SDK dropped that very field.
func TestServiceSpecRoundTrip_KitchenSinkSetsEveryField(t *testing.T) {
	t.Parallel()

	var service map[string]any

	err := json.Unmarshal([]byte(readFixture(t, "service-container-kitchen-sink.json")), &service)
	if err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	for _, path := range kitchenSinkFields {
		if !fieldIsSet(service["Spec"], strings.Split(path, ".")) {
			t.Errorf("Spec.%s is not set in the kitchen-sink fixture", path)
		}
	}
}

// kitchenSinkFields are the v1.56 swagger's ServiceSpec leaves for a container-runtime service. A
// path segment ending in [] means "in some element of that array".
var kitchenSinkFields = []string{
	"Name", "Labels",
	"TaskTemplate.ContainerSpec.Image", "TaskTemplate.ContainerSpec.Labels",
	"TaskTemplate.ContainerSpec.Command", "TaskTemplate.ContainerSpec.Args",
	"TaskTemplate.ContainerSpec.Hostname", "TaskTemplate.ContainerSpec.Env",
	"TaskTemplate.ContainerSpec.Dir", "TaskTemplate.ContainerSpec.User",
	"TaskTemplate.ContainerSpec.Groups",
	"TaskTemplate.ContainerSpec.Privileges.CredentialSpec.Config",
	"TaskTemplate.ContainerSpec.Privileges.SELinuxContext.User",
	"TaskTemplate.ContainerSpec.Privileges.SELinuxContext.Role",
	"TaskTemplate.ContainerSpec.Privileges.SELinuxContext.Type",
	"TaskTemplate.ContainerSpec.Privileges.SELinuxContext.Level",
	"TaskTemplate.ContainerSpec.Privileges.Seccomp.Mode",
	"TaskTemplate.ContainerSpec.Privileges.Seccomp.Profile",
	"TaskTemplate.ContainerSpec.Privileges.AppArmor.Mode",
	"TaskTemplate.ContainerSpec.Privileges.NoNewPrivileges",
	"TaskTemplate.ContainerSpec.TTY", "TaskTemplate.ContainerSpec.OpenStdin",
	"TaskTemplate.ContainerSpec.ReadOnly",
	"TaskTemplate.ContainerSpec.Mounts[].Target", "TaskTemplate.ContainerSpec.Mounts[].Source",
	"TaskTemplate.ContainerSpec.Mounts[].Type", "TaskTemplate.ContainerSpec.Mounts[].ReadOnly",
	"TaskTemplate.ContainerSpec.Mounts[].BindOptions.Propagation",
	"TaskTemplate.ContainerSpec.Mounts[].BindOptions.NonRecursive",
	"TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.NoCopy",
	"TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.Labels",
	"TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.DriverConfig.Name",
	"TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.DriverConfig.Options",
	"TaskTemplate.ContainerSpec.Mounts[].VolumeOptions.Subpath",
	"TaskTemplate.ContainerSpec.Mounts[].TmpfsOptions.SizeBytes",
	"TaskTemplate.ContainerSpec.Mounts[].TmpfsOptions.Mode",
	"TaskTemplate.ContainerSpec.Mounts[].TmpfsOptions.Options",
	"TaskTemplate.ContainerSpec.StopSignal", "TaskTemplate.ContainerSpec.StopGracePeriod",
	"TaskTemplate.ContainerSpec.Healthcheck.Test",
	"TaskTemplate.ContainerSpec.Healthcheck.Interval",
	"TaskTemplate.ContainerSpec.Healthcheck.Timeout",
	"TaskTemplate.ContainerSpec.Healthcheck.Retries",
	"TaskTemplate.ContainerSpec.Healthcheck.StartPeriod",
	"TaskTemplate.ContainerSpec.Healthcheck.StartInterval",
	"TaskTemplate.ContainerSpec.Hosts",
	"TaskTemplate.ContainerSpec.DNSConfig.Nameservers",
	"TaskTemplate.ContainerSpec.DNSConfig.Search",
	"TaskTemplate.ContainerSpec.DNSConfig.Options",
	"TaskTemplate.ContainerSpec.Secrets[].File.Name",
	"TaskTemplate.ContainerSpec.Secrets[].File.UID",
	"TaskTemplate.ContainerSpec.Secrets[].File.GID",
	"TaskTemplate.ContainerSpec.Secrets[].File.Mode",
	"TaskTemplate.ContainerSpec.Secrets[].SecretID",
	"TaskTemplate.ContainerSpec.Secrets[].SecretName",
	"TaskTemplate.ContainerSpec.OomScoreAdj",
	"TaskTemplate.ContainerSpec.Configs[].File.Name",
	"TaskTemplate.ContainerSpec.Configs[].File.UID",
	"TaskTemplate.ContainerSpec.Configs[].File.GID",
	"TaskTemplate.ContainerSpec.Configs[].File.Mode",
	"TaskTemplate.ContainerSpec.Configs[].Runtime",
	"TaskTemplate.ContainerSpec.Configs[].ConfigID",
	"TaskTemplate.ContainerSpec.Configs[].ConfigName",
	"TaskTemplate.ContainerSpec.Isolation", "TaskTemplate.ContainerSpec.Init",
	"TaskTemplate.ContainerSpec.Sysctls", "TaskTemplate.ContainerSpec.CapabilityAdd",
	"TaskTemplate.ContainerSpec.CapabilityDrop",
	"TaskTemplate.ContainerSpec.Ulimits[].Name", "TaskTemplate.ContainerSpec.Ulimits[].Soft",
	"TaskTemplate.ContainerSpec.Ulimits[].Hard",
	"TaskTemplate.Resources.Limits.NanoCPUs", "TaskTemplate.Resources.Limits.MemoryBytes",
	"TaskTemplate.Resources.Limits.Pids",
	"TaskTemplate.Resources.Reservations.NanoCPUs",
	"TaskTemplate.Resources.Reservations.MemoryBytes",
	"TaskTemplate.Resources.Reservations.GenericResources[].NamedResourceSpec.Kind",
	"TaskTemplate.Resources.Reservations.GenericResources[].NamedResourceSpec.Value",
	"TaskTemplate.Resources.Reservations.GenericResources[].DiscreteResourceSpec.Kind",
	"TaskTemplate.Resources.Reservations.GenericResources[].DiscreteResourceSpec.Value",
	"TaskTemplate.Resources.SwapBytes", "TaskTemplate.Resources.MemorySwappiness",
	"TaskTemplate.RestartPolicy.Condition", "TaskTemplate.RestartPolicy.Delay",
	"TaskTemplate.RestartPolicy.MaxAttempts", "TaskTemplate.RestartPolicy.Window",
	"TaskTemplate.Placement.Constraints",
	"TaskTemplate.Placement.Preferences[].Spread.SpreadDescriptor",
	"TaskTemplate.Placement.MaxReplicas",
	"TaskTemplate.Placement.Platforms[].Architecture", "TaskTemplate.Placement.Platforms[].OS",
	"TaskTemplate.Runtime",
	"TaskTemplate.Networks[].Target", "TaskTemplate.Networks[].Aliases",
	"TaskTemplate.Networks[].DriverOpts",
	"TaskTemplate.LogDriver.Name", "TaskTemplate.LogDriver.Options",
	"Mode.Replicated.Replicas",
	"UpdateConfig.Parallelism", "UpdateConfig.Delay", "UpdateConfig.FailureAction",
	"UpdateConfig.Monitor", "UpdateConfig.MaxFailureRatio", "UpdateConfig.Order",
	"RollbackConfig.Parallelism", "RollbackConfig.Delay", "RollbackConfig.FailureAction",
	"RollbackConfig.Monitor", "RollbackConfig.MaxFailureRatio", "RollbackConfig.Order",
	"EndpointSpec.Mode", "EndpointSpec.Ports[].Name", "EndpointSpec.Ports[].Protocol",
	"EndpointSpec.Ports[].TargetPort", "EndpointSpec.Ports[].PublishedPort",
	"EndpointSpec.Ports[].PublishMode",
}

// fieldIsSet reports whether path names a non-zero value under node. An array segment is set
// when any element has the rest of the path set. Configs[].Runtime is an empty object by design --
// its presence is what marks a runtime config -- so an empty object counts as set.
func fieldIsSet(node any, path []string) bool {
	if len(path) == 0 {
		return isNonZero(node)
	}

	object, ok := node.(map[string]any)
	if !ok {
		return false
	}

	key, isArray := strings.CutSuffix(path[0], "[]")

	child, present := object[key]
	if !present {
		return false
	}

	if !isArray {
		return fieldIsSet(child, path[1:])
	}

	elements, _ := child.([]any)

	for _, element := range elements {
		if fieldIsSet(element, path[1:]) {
			return true
		}
	}

	return false
}

func isNonZero(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case float64:
		return typed != 0
	case string:
		return typed != ""
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

// specRoundTripEngine answers the inspect with the fixture and accepts the update.
func specRoundTripEngine(serviceID, inspect string) *recordingEngine {
	return &recordingEngine{
		apiVersion: fixtureAPIVersion,
		routes: map[string]cannedResponse{
			"GET /services/" + serviceID:              jsonResponse(inspect),
			"POST /services/" + serviceID + "/update": jsonResponse(`{"Warnings":null}`),
		},
	}
}

// fixtureSpecBody is the fixture's Spec after change, as the canonical JSON a pin compares.
func fixtureSpecBody(t *testing.T, inspect string, change func(spec map[string]any)) string {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(inspect))
	decoder.UseNumber()

	var service map[string]any

	err := decoder.Decode(&service)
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

func readFixture(t *testing.T, name string) string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	return string(raw)
}
