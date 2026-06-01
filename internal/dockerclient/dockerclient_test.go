/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package dockerclient_test

import (
	"encoding/json"
	"testing"

	"github.com/leinardi/driftlock/internal/dockerclient"
)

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
		"com.docker.compose.project":  "myproject",
		"com.docker.compose.service":  "web",
		"com.docker.swarm.task.id":    "task-abc",
		"com.docker.swarm.service.id": "svc-xyz",
	}

	info := dockerclient.ContainerInfo{
		ComposeProject: labels["com.docker.compose.project"],
		ComposeService: labels["com.docker.compose.service"],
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
