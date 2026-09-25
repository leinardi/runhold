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
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"
)

const leakedSecret = "p4ssw0rd"

func engineInfoFixture(t *testing.T) *system.Info {
	t.Helper()

	cidr, err := netip.ParsePrefix("10.0.0.0/8")
	if err != nil {
		t.Fatalf("parse cidr: %v", err)
	}

	return &system.Info{
		ID:              "ENGINE-ID",
		Name:            "castor",
		ServerVersion:   "28.5.2",
		OSType:          "linux",
		OperatingSystem: "Debian GNU/Linux 12",
		KernelVersion:   "6.1.0",
		Architecture:    "x86_64",
		NCPU:            8,
		MemTotal:        34359738368,
		Driver:          "overlay2",
		DriverStatus: [][2]string{
			{"Backing Filesystem", "extfs"},
			{"Remote", "tcp://u:" + leakedSecret + "@store:9000"},
		},
		SystemStatus:    [][2]string{{"Role", "primary"}},
		DockerRootDir:   "/var/lib/docker",
		Containers:      12,
		Images:          30,
		HTTPProxy:       "http://proxyuser:" + leakedSecret + "@proxy:3128",
		HTTPSProxy:      "http://proxyuser:" + leakedSecret + "@proxy:3128",
		NoProxy:         "localhost",
		SecurityOptions: []string{"name=seccomp,profile=builtin"},
		Labels:          []string{"env=prod", "remote=tcp://u:" + leakedSecret + "@host:2376"},
		Warnings: []string{
			"WARNING: API is accessible on tcp://u:" + leakedSecret + "@0.0.0.0:2375",
		},
		Runtimes: map[string]system.RuntimeWithStatus{
			"runc":                  {},
			"io.containerd.runc.v2": {},
		},
		DefaultRuntime: "runc",
		Swarm: swarm.Info{
			LocalNodeState:   swarm.LocalNodeStateActive,
			ControlAvailable: true,
			NodeID:           "node-1",
			NodeAddr:         "10.0.0.2",
			Managers:         1,
			Nodes:            3,
		},
		RegistryConfig: &registry.ServiceConfig{
			IndexConfigs: map[string]*registry.IndexInfo{"docker.io": {Name: "docker.io"}},
			Mirrors: []string{
				"https://mirroruser:" + leakedSecret + "@mirror.example",
			},
			// The zero prefix is what an unset entry decodes to, and must not be printed as
			// "invalid Prefix".
			InsecureRegistryCIDRs: []netip.Prefix{cidr, {}},
		},
	}
}

func TestSanitizeEngineInfo_NeverCarriesCredentials(t *testing.T) {
	t.Parallel()

	raw, err := sanitizeEngineInfo(engineInfoFixture(t))
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}

	if strings.Contains(string(raw), leakedSecret) {
		t.Fatalf("the document still carries a credential: %s", raw)
	}

	//nolint:tagliatelle // the Engine API's own field names, which the document keeps
	var doc struct {
		Labels         []string    `json:"Labels"`
		Warnings       []string    `json:"Warnings"`
		DriverStatus   [][2]string `json:"DriverStatus"`
		RegistryConfig struct {
			Mirrors []string `json:"Mirrors"`
		} `json:"RegistryConfig"`
	}

	err = json.Unmarshal(raw, &doc)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if !slices.Contains(doc.Labels, "remote=tcp://***@host:2376") {
		t.Errorf("label not redacted in place: %v", doc.Labels)
	}

	if !slices.Contains(doc.RegistryConfig.Mirrors, "https://***@mirror.example") {
		t.Errorf("mirror not redacted in place: %v", doc.RegistryConfig.Mirrors)
	}

	if !strings.Contains(doc.Warnings[0], "tcp://***@0.0.0.0:2375") {
		t.Errorf("warning not redacted in place: %v", doc.Warnings)
	}

	if doc.DriverStatus[1][1] != "tcp://***@store:9000" {
		t.Errorf("driver status not redacted in place: %v", doc.DriverStatus)
	}
}

func TestSanitizeEngineInfo_KeepsOnlyTheAllowList(t *testing.T) {
	t.Parallel()

	raw, err := sanitizeEngineInfo(engineInfoFixture(t))
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}

	var doc map[string]json.RawMessage

	err = json.Unmarshal(raw, &doc)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	for _, excluded := range []string{"HttpProxy", "HttpsProxy", "NoProxy", "SystemStatus", "SecurityOptions"} {
		if _, ok := doc[excluded]; ok {
			t.Errorf("%s must not be served", excluded)
		}
	}

	for _, kept := range []string{"ID", "Name", "ServerVersion", "NCPU", "MemTotal", "Swarm", "RegistryConfig", "Runtimes"} {
		if _, ok := doc[kept]; !ok {
			t.Errorf("%s missing from the document", kept)
		}
	}

	//nolint:tagliatelle // the Engine API's own field names, which the document keeps
	var shape struct {
		Runtimes       []string `json:"Runtimes"`
		RegistryConfig struct {
			IndexConfigs          []string `json:"IndexConfigs"`
			InsecureRegistryCIDRs []string `json:"InsecureRegistryCIDRs"`
		} `json:"RegistryConfig"`
		Swarm struct {
			LocalNodeState string `json:"LocalNodeState"`
			Nodes          int    `json:"Nodes"`
		} `json:"Swarm"`
	}

	err = json.Unmarshal(raw, &shape)
	if err != nil {
		t.Fatalf("decode shape: %v", err)
	}

	if !slices.Equal(shape.Runtimes, []string{"io.containerd.runc.v2", "runc"}) {
		t.Errorf("runtimes = %v, want the sorted names", shape.Runtimes)
	}

	if !slices.Equal(shape.RegistryConfig.IndexConfigs, []string{"docker.io"}) ||
		!slices.Equal(shape.RegistryConfig.InsecureRegistryCIDRs, []string{"10.0.0.0/8"}) {
		t.Errorf("registry config = %+v", shape.RegistryConfig)
	}

	if shape.Swarm.LocalNodeState != "active" || shape.Swarm.Nodes != 3 {
		t.Errorf("swarm = %+v", shape.Swarm)
	}
}

func TestSanitizeEngineInfo_EmptyListsAreNotNull(t *testing.T) {
	t.Parallel()

	raw, err := sanitizeEngineInfo(&system.Info{})
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}

	if strings.Contains(string(raw), "null") {
		t.Errorf("empty lists must serialize as []: %s", raw)
	}
}
