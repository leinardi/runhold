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

package wire_test

import (
	"encoding/json"
	"testing"

	"github.com/leinardi/runhold/internal/transport/wire"
)

//nolint:ireturn // generic helper with type param constraint 'any' is intentional
func roundTrip[T any](t *testing.T, v T) T {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var out T

	err = json.Unmarshal(data, &out)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	return out
}

func TestEnvelope_RoundTrip(t *testing.T) {
	env := wire.Envelope{
		Type:    wire.TypeHeartbeat,
		ID:      "abc-123",
		Payload: json.RawMessage(`{"key":"val"}`),
	}

	got := roundTrip(t, env)

	if got.Type != env.Type {
		t.Errorf("type: got %q, want %q", got.Type, env.Type)
	}

	if got.ID != env.ID {
		t.Errorf("id: got %q, want %q", got.ID, env.ID)
	}
}

func TestEnvelope_UnknownType_Tolerated(t *testing.T) {
	raw := `{"type":"future.type","id":"x","ts":"2026-01-01T00:00:00Z","payload":{}}`

	var env wire.Envelope

	err := json.Unmarshal([]byte(raw), &env)
	if err != nil {
		t.Fatalf("unmarshal unknown type: %v", err)
	}

	if env.Type != "future.type" {
		t.Errorf("type preserved: got %q", env.Type)
	}
}

func buildTestSnapshot() wire.InventorySnapshotPayload {
	return wire.InventorySnapshotPayload{
		Nodes:      []wire.NodeRecord{{NodeID: "n1", Hostname: "host1", Role: "manager"}},
		Containers: []wire.ContainerRecord{{ContainerID: "c1", Name: "web", Status: "running"}},
		Services:   []wire.ServiceRecord{{ServiceID: "s1", Name: "svc", Mode: "replicated"}},
		Tasks:      []wire.TaskRecord{{TaskID: "t1", ServiceID: "s1", CurrentState: "running"}},
		Networks:   []wire.NetworkRecord{{NetworkID: "net1", Name: "overlay", Driver: "overlay"}},
		Volumes:    []wire.VolumeRecord{{VolumeName: "vol1", Driver: "local"}},
		Configs:    []wire.ConfigRecord{{ConfigID: "cfg1", Name: "app.conf"}},
		Secrets:    []wire.SecretRecord{{SecretID: "sec1", Name: "db-pass"}},
	}
}

func TestInventorySnapshotPayload_RoundTrip(t *testing.T) {
	got := roundTrip(t, buildTestSnapshot())

	if len(got.Nodes) != 1 || got.Nodes[0].NodeID != "n1" {
		t.Errorf("nodes: %+v", got.Nodes)
	}

	if len(got.Containers) != 1 || got.Containers[0].ContainerID != "c1" {
		t.Errorf("containers: %+v", got.Containers)
	}

	if len(got.Services) != 1 || got.Services[0].ServiceID != "s1" {
		t.Errorf("services: %+v", got.Services)
	}

	if len(got.Tasks) != 1 || got.Tasks[0].TaskID != "t1" {
		t.Errorf("tasks: %+v", got.Tasks)
	}
}

func TestInventorySnapshotPayload_NetworksVolumesConfigsSecrets(t *testing.T) {
	got := roundTrip(t, buildTestSnapshot())

	if len(got.Networks) != 1 || got.Networks[0].NetworkID != "net1" {
		t.Errorf("networks: %+v", got.Networks)
	}

	if len(got.Volumes) != 1 || got.Volumes[0].VolumeName != "vol1" {
		t.Errorf("volumes: %+v", got.Volumes)
	}

	if len(got.Configs) != 1 || got.Configs[0].ConfigID != "cfg1" {
		t.Errorf("configs: %+v", got.Configs)
	}

	if len(got.Secrets) != 1 || got.Secrets[0].SecretID != "sec1" {
		t.Errorf("secrets: %+v", got.Secrets)
	}
}

func TestSecretRecord_NoValueField(t *testing.T) {
	rec := wire.SecretRecord{SecretID: "sec1", Name: "password"}

	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, forbidden := range []string{"value", "data", "spec"} {
		if _, ok := raw[forbidden]; ok {
			t.Errorf("SecretRecord must not contain field %q", forbidden)
		}
	}
}

func TestConfigRecord_NoValueField(t *testing.T) {
	rec := wire.ConfigRecord{ConfigID: "cfg1", Name: "app.conf"}

	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, forbidden := range []string{"value", "data", "spec"} {
		if _, ok := raw[forbidden]; ok {
			t.Errorf("ConfigRecord must not contain field %q", forbidden)
		}
	}
}

func TestActionRequestPayload_RoundTrip(t *testing.T) {
	payload := wire.ActionRequestPayload{
		OperationID: "op-001",
		Action:      wire.ActionContainerRestart,
		TargetID:    "ctr-abc",
		Params:      map[string]string{"timeout": "30"},
	}

	got := roundTrip(t, payload)

	if got.OperationID != payload.OperationID {
		t.Errorf("operation_id: got %q, want %q", got.OperationID, payload.OperationID)
	}

	if got.Action != payload.Action {
		t.Errorf("action: got %q, want %q", got.Action, payload.Action)
	}

	if got.Params["timeout"] != "30" {
		t.Errorf("params.timeout: got %q", got.Params["timeout"])
	}
}

func TestActionResultPayload_RoundTrip(t *testing.T) {
	payload := wire.ActionResultPayload{
		OperationID: "op-001",
		Status:      wire.ActionStatusSuccess,
		OutputRef:   &wire.OutputRef{Inline: []byte(`{"id":"svc-1"}`)},
	}

	got := roundTrip(t, payload)

	if got.Status != payload.Status {
		t.Errorf("status: got %q, want %q", got.Status, payload.Status)
	}

	if got.Error != nil {
		t.Errorf("error should be nil on success")
	}

	if got.OutputRef == nil {
		t.Fatal("output_ref should not be nil")
	}
}

func TestActionResultPayload_Failure_RoundTrip(t *testing.T) {
	payload := wire.ActionResultPayload{
		OperationID: "op-002",
		Status:      wire.ActionStatusFailure,
		Error: &wire.ErrorPayload{
			Code:    wire.ErrorCodeTimeout,
			Message: "action timed out after 30s",
		},
	}

	got := roundTrip(t, payload)

	if got.Error == nil {
		t.Fatal("error should not be nil on failure")
	}

	if got.Error.Code != wire.ErrorCodeTimeout {
		t.Errorf("error.code: got %q, want %q", got.Error.Code, wire.ErrorCodeTimeout)
	}
}

func TestLogsChunkPayload_RoundTrip(t *testing.T) {
	payload := wire.LogsChunkPayload{
		StreamID: "stream-001",
		Lines: []wire.LogLine{
			{TS: "2026-01-01T00:00:00Z", Stream: "stdout", Line: "hello"},
			{TS: "2026-01-01T00:00:01Z", Stream: "stderr", Line: "error"},
		},
	}

	got := roundTrip(t, payload)

	if got.StreamID != payload.StreamID {
		t.Errorf("stream_id: got %q, want %q", got.StreamID, payload.StreamID)
	}

	if len(got.Lines) != 2 {
		t.Fatalf("lines count: got %d, want 2", len(got.Lines))
	}

	if got.Lines[0].Stream != "stdout" {
		t.Errorf("line[0].stream: got %q", got.Lines[0].Stream)
	}
}

func TestLogsEndPayload_RoundTrip(t *testing.T) {
	payload := wire.LogsEndPayload{
		StreamID: "stream-001",
		Reason:   "eof",
	}

	got := roundTrip(t, payload)

	if got.StreamID != payload.StreamID {
		t.Errorf("stream_id: got %q, want %q", got.StreamID, payload.StreamID)
	}

	if got.Reason != "eof" {
		t.Errorf("reason: got %q", got.Reason)
	}
}

func TestLogsEndPayload_RoundTrip_WithCodeAndMessage(t *testing.T) {
	payload := wire.LogsEndPayload{
		StreamID: "stream-002",
		Reason:   "unsupported",
		Code:     wire.ErrorCodeLogDriverUnsupported,
		Message:  `logging driver "none" does not support reading logs back`,
	}

	got := roundTrip(t, payload)

	if got.Reason != payload.Reason {
		t.Errorf("reason: got %q, want %q", got.Reason, payload.Reason)
	}

	if got.Code != payload.Code {
		t.Errorf("code: got %q, want %q", got.Code, payload.Code)
	}

	if got.Message != payload.Message {
		t.Errorf("message: got %q, want %q", got.Message, payload.Message)
	}
}

func TestErrorPayload_RoundTrip(t *testing.T) {
	payload := wire.ErrorPayload{
		Code:    wire.ErrorCodeDockerUnavailable,
		Message: "Docker daemon unreachable",
	}

	got := roundTrip(t, payload)

	if got.Code != payload.Code {
		t.Errorf("code: got %q, want %q", got.Code, payload.Code)
	}
}
