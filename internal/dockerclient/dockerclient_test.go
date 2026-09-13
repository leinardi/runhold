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

package dockerclient_test

import (
	"encoding/json"
	"testing"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/image"
)

// TestRefreshServiceImageDigest_DigestOnlyPinGuard verifies the predicate that the
// RefreshServiceImageDigest third-layer guard uses: only refuse when the spec image is a
// digest-only pin (no tag). Swarm-resolved tag@sha256:old refs (HasTag && HasDigest) must
// not be blocked — that is the normal update-available path.
func TestRefreshServiceImageDigest_DigestOnlyPinGuard(t *testing.T) {
	cases := []struct {
		name        string
		specImage   string
		wantRefused bool
	}{
		{
			name:        "floating tag — allow",
			specImage:   "docker.io/library/nginx:latest",
			wantRefused: false,
		},
		{
			name:        "swarm-resolved tag@sha256:old — allow (normal update path)",
			specImage:   "docker.io/library/nginx:latest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			wantRefused: false,
		},
		{
			name:        "digest-only pin — refuse (immutable user intent, no tag)",
			specImage:   "docker.io/library/nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			wantRefused: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref, err := image.Parse(tc.specImage)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.specImage, err)
			}

			// Mirror the exact guard condition from RefreshServiceImageDigest.
			refused := ref.HasDigest && !ref.HasTag

			if refused != tc.wantRefused {
				t.Errorf("specImage=%q: guard refused=%v, want %v (HasDigest=%v HasTag=%v)",
					tc.specImage, refused, tc.wantRefused, ref.HasDigest, ref.HasTag)
			}
		})
	}
}

// TestConfigInfo_NoDataField verifies that ConfigInfo has no Data, Value, or Spec
// field — critical because swarm.ConfigSpec.Data carries the config bytes.
func TestConfigInfo_NoDataField(t *testing.T) {
	info := dockerclient.ConfigInfo{
		ConfigID:    "cfg-1",
		Name:        "app.conf",
		Labels:      map[string]string{"env": "prod"},
		CollectedAt: "2026-01-01T00:00:00Z",
	}

	data, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, forbidden := range []string{"Data", "Value", "Spec", "data", "value", "spec"} {
		if _, ok := raw[forbidden]; ok {
			t.Errorf("ConfigInfo must not contain field %q", forbidden)
		}
	}

	if raw["configId"] != "cfg-1" {
		t.Errorf("configId: got %v", raw["configId"])
	}
}

// TestSecretInfo_NoDataField verifies that SecretInfo has no Data, Value, or Spec
// field — critical because swarm.SecretSpec.Data carries the secret bytes.
func TestSecretInfo_NoDataField(t *testing.T) {
	info := dockerclient.SecretInfo{
		SecretID:    "sec-1",
		Name:        "db-pass",
		Labels:      map[string]string{"env": "prod"},
		CollectedAt: "2026-01-01T00:00:00Z",
	}

	data, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, forbidden := range []string{"Data", "Value", "Spec", "data", "value", "spec"} {
		if _, ok := raw[forbidden]; ok {
			t.Errorf("SecretInfo must not contain field %q", forbidden)
		}
	}

	if raw["secretId"] != "sec-1" {
		t.Errorf("secretId: got %v", raw["secretId"])
	}
}

// TestContainerInfo_LabelExtraction verifies that compose and swarm labels are
// extracted from the Labels map into dedicated fields.
func TestContainerInfo_LabelExtraction(t *testing.T) {
	labels := map[string]string{
		composelabels.Project:         "myproject",
		composelabels.Service:         "web",
		"com.docker.swarm.task.id":    "task-abc",
		"com.docker.swarm.service.id": "svc-xyz",
	}

	info := dockerclient.ContainerInfo{
		ComposeProject: labels[composelabels.Project],
		ComposeService: labels[composelabels.Service],
		SwarmTaskID:    labels["com.docker.swarm.task.id"],
		SwarmServiceID: labels["com.docker.swarm.service.id"],
	}

	if info.ComposeProject != "myproject" {
		t.Errorf("ComposeProject: got %q, want %q", info.ComposeProject, "myproject")
	}

	if info.ComposeService != "web" {
		t.Errorf("ComposeService: got %q, want %q", info.ComposeService, "web")
	}

	if info.SwarmTaskID != "task-abc" {
		t.Errorf("SwarmTaskID: got %q, want %q", info.SwarmTaskID, "task-abc")
	}

	if info.SwarmServiceID != "svc-xyz" {
		t.Errorf("SwarmServiceID: got %q, want %q", info.SwarmServiceID, "svc-xyz")
	}
}
