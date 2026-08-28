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
	"bytes"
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

func TestInventorySnapshotPayload_GenerationAndCompleteness_RoundTrip(t *testing.T) {
	snap := buildTestSnapshot()
	snap.Generation = 42
	snap.Kinds = []wire.InventoryKind{wire.KindNode, wire.KindContainer}
	snap.Completeness = map[wire.InventoryKind]bool{
		wire.KindNode:      true,
		wire.KindContainer: false,
	}

	got := roundTrip(t, snap)

	if got.Generation != 42 {
		t.Errorf("generation = %d, want 42", got.Generation)
	}

	if !got.Completeness[wire.KindNode] {
		t.Error("completeness[node] = false, want true")
	}

	if got.Completeness[wire.KindContainer] {
		t.Error("completeness[container] = true, want false")
	}
}

func TestHelloPayload_SelfNodeID_RoundTrip(t *testing.T) {
	hello := wire.HelloPayload{
		Hostname:        "manager-1",
		DockerAvailable: true,
		SwarmRole:       "manager",
		SelfNodeID:      "node-abc",
	}

	got := roundTrip(t, hello)

	if got.SelfNodeID != "node-abc" {
		t.Errorf("selfNodeId = %q, want %q", got.SelfNodeID, "node-abc")
	}
}

func TestHeartbeatPayload_AgentReport_RoundTrip(t *testing.T) {
	hb := wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version:    wire.AgentReportVersion,
			SelfNodeID: "node-xyz",
		},
	}

	got := roundTrip(t, hb)

	if got.Report.Version != wire.AgentReportVersion {
		t.Errorf("report.version = %d, want %d", got.Report.Version, wire.AgentReportVersion)
	}

	if got.Report.SelfNodeID != "node-xyz" {
		t.Errorf("report.selfNodeId = %q, want %q", got.Report.SelfNodeID, "node-xyz")
	}
}

// TestHeartbeatPayload_PreV06_ReportDecodesToZeroValue locks in the compatibility contract
// documented on AgentReport: a pre-v0.6 agent's heartbeat JSON omits "report" entirely, and that
// must decode as the zero value (Version 0), not as an unmarshal error or a populated struct.
func TestHeartbeatPayload_PreV06_ReportDecodesToZeroValue(t *testing.T) {
	var hb wire.HeartbeatPayload

	err := json.Unmarshal([]byte(`{"dockerAvailable":true}`), &hb)
	if err != nil {
		t.Fatalf("unmarshal pre-v0.6 heartbeat: %v", err)
	}

	if hb.Report.Version != 0 || hb.Report.SelfNodeID != "" {
		t.Errorf("report = %+v, want zero value for an omitted report field", hb.Report)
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

func TestTerminalStartParams_RoundTrip(t *testing.T) {
	params := wire.TerminalStartParams{
		Candidates: []string{"/bin/bash", "/bin/sh"},
		Cols:       80,
		Rows:       24,
	}

	got := roundTrip(t, params)

	if len(got.Candidates) != 2 || got.Candidates[0] != "/bin/bash" {
		t.Errorf("candidates: got %v", got.Candidates)
	}

	if got.Cols != 80 || got.Rows != 24 {
		t.Errorf("cols/rows: got %d/%d, want 80/24", got.Cols, got.Rows)
	}

	if got.Cmd != "" {
		t.Errorf("cmd: got %q, want empty", got.Cmd)
	}
}

func TestTerminalOutputPayload_RoundTrip_Base64Bytes(t *testing.T) {
	payload := wire.TerminalOutputPayload{
		SessionID: "sess-1",
		Data:      []byte{0x00, 0xff, 'h', 'i'},
	}

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// encoding/json base64-encodes []byte fields automatically; a raw string round trip
	// confirms the wire payload never carries unescaped binary.
	dataField, ok := raw["data"].(string)
	if !ok {
		t.Fatalf("data field is not a JSON string: %T", raw["data"])
	}

	if dataField == "" {
		t.Error("data field must not be empty")
	}

	got := roundTrip(t, payload)

	if !bytes.Equal(got.Data, payload.Data) {
		t.Errorf("data: got %v, want %v", got.Data, payload.Data)
	}

	if got.SessionID != payload.SessionID {
		t.Errorf("session_id: got %q, want %q", got.SessionID, payload.SessionID)
	}
}

func TestTerminalInputPayload_RoundTrip(t *testing.T) {
	payload := wire.TerminalInputPayload{
		SessionID: "sess-1",
		Data:      []byte("ls -la\n"),
	}

	got := roundTrip(t, payload)

	if !bytes.Equal(got.Data, payload.Data) {
		t.Errorf("data: got %v, want %v", got.Data, payload.Data)
	}
}

func TestTerminalResizePayload_RoundTrip(t *testing.T) {
	payload := wire.TerminalResizePayload{
		SessionID: "sess-1",
		Cols:      120,
		Rows:      40,
	}

	got := roundTrip(t, payload)

	if got.Cols != 120 || got.Rows != 40 {
		t.Errorf("cols/rows: got %d/%d, want 120/40", got.Cols, got.Rows)
	}
}

func TestTerminalStartedPayload_RoundTrip(t *testing.T) {
	payload := wire.TerminalStartedPayload{
		SessionID: "sess-1",
		Shell:     "/bin/bash",
	}

	got := roundTrip(t, payload)

	if got.Shell != payload.Shell {
		t.Errorf("shell: got %q, want %q", got.Shell, payload.Shell)
	}
}

func TestTerminalEndPayload_RoundTrip_WithExitCode(t *testing.T) {
	exitCode := 127
	payload := wire.TerminalEndPayload{
		SessionID: "sess-1",
		Reason:    "eof",
		ExitCode:  &exitCode,
	}

	got := roundTrip(t, payload)

	if got.ExitCode == nil || *got.ExitCode != 127 {
		t.Errorf("exit_code: got %v, want 127", got.ExitCode)
	}
}

func TestTerminalEndPayload_RoundTrip_ShellNotFound(t *testing.T) {
	payload := wire.TerminalEndPayload{
		SessionID: "sess-1",
		Reason:    "shell_not_found",
		Code:      wire.ErrorCodeShellNotFound,
		Message:   "tried /bin/bash, /bin/sh: no shell found",
	}

	got := roundTrip(t, payload)

	if got.Code != wire.ErrorCodeShellNotFound {
		t.Errorf("code: got %q, want %q", got.Code, wire.ErrorCodeShellNotFound)
	}

	if got.ExitCode != nil {
		t.Errorf("exit_code: got %v, want nil", got.ExitCode)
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

// TestContainerRecord_RoundTrip_NilVersusEmptyRefs locks in the distinction the whole
// consumer-evidence design rests on: an absent list means "this agent does not report the field"
// (a pre-v0.6-Phase-2.1 agent) and an empty list means "reported, attached to nothing". The
// receiver preserves the stored value for the first and overwrites for the second, so `omitempty`
// on these fields would silently turn a real detachment into silence.
func TestContainerRecord_RoundTrip_NilVersusEmptyRefs(t *testing.T) {
	t.Parallel()

	empty := roundTrip(t, wire.ContainerRecord{
		ContainerID: "c1",
		Networks:    []wire.ObjectRef{},
		Mounts:      []wire.MountRef{},
	})

	if empty.Networks == nil {
		t.Error("an empty Networks list must survive as empty, not decode back as nil")
	}

	if empty.Mounts == nil {
		t.Error("an empty Mounts list must survive as empty, not decode back as nil")
	}

	absent := roundTrip(t, wire.ContainerRecord{ContainerID: "c2"})

	if absent.Networks != nil {
		t.Errorf("an unreported Networks list must stay nil, got %+v", absent.Networks)
	}

	if absent.Mounts != nil {
		t.Errorf("an unreported Mounts list must stay nil, got %+v", absent.Mounts)
	}
}

func TestContainerRecord_RoundTrip_AttachmentsAndPlatform(t *testing.T) {
	t.Parallel()

	got := roundTrip(t, wire.ContainerRecord{
		ContainerID: "c1",
		Networks: []wire.ObjectRef{
			{ID: "net-1", Name: "frontend"},
			{Target: "undecidable-target"},
		},
		Mounts: []wire.MountRef{
			{Type: "volume", Name: "data", Destination: "/d", Driver: "local"},
		},
		PlatformOS:   "linux",
		PlatformArch: "arm64",
	})

	if len(got.Networks) != 2 || got.Networks[0].ID != "net-1" {
		t.Errorf("networks: got %+v", got.Networks)
	}

	// An undecidable declared target must survive as a Target, never be promoted to an ID or a
	// name — the receiver resolves it against the networks table, matching either column.
	if got.Networks[1].Target != "undecidable-target" ||
		got.Networks[1].ID != "" || got.Networks[1].Name != "" {
		t.Errorf("unresolved target: got %+v", got.Networks[1])
	}

	if len(got.Mounts) != 1 || got.Mounts[0].Name != "data" || got.Mounts[0].Driver != "local" {
		t.Errorf("mounts: got %+v", got.Mounts)
	}

	if got.PlatformOS != "linux" || got.PlatformArch != "arm64" {
		t.Errorf("platform: got %q/%q", got.PlatformOS, got.PlatformArch)
	}
}

// TestMountRef_CarriesNoHostSource is the disclosure guard at the wire boundary: MountRef must have
// no field capable of carrying a host filesystem path, so no future edit can reintroduce one
// without this failing.
func TestMountRef_CarriesNoHostSource(t *testing.T) {
	t.Parallel()

	data, err := json.Marshal(wire.MountRef{
		Type:        "bind",
		Destination: "/run/secrets",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if bytes.Contains(bytes.ToLower(data), []byte("source")) {
		t.Errorf("MountRef must never carry a host source path, got %s", data)
	}
}

func TestServiceRecord_RoundTrip_SanitizedRefs(t *testing.T) {
	t.Parallel()

	got := roundTrip(t, wire.ServiceRecord{
		ServiceID:   "s1",
		NetworkRefs: []wire.ObjectRef{{ID: "net-1"}},
		ConfigRefs:  []wire.ObjectRef{{ID: "cfg-1", Name: "nginx-conf"}},
		SecretRefs:  []wire.ObjectRef{{ID: "sec-1", Name: "db-password"}},
	})

	if len(got.NetworkRefs) != 1 || got.NetworkRefs[0].ID != "net-1" {
		t.Errorf("network refs: got %+v", got.NetworkRefs)
	}

	if len(got.ConfigRefs) != 1 || got.ConfigRefs[0].Name != "nginx-conf" {
		t.Errorf("config refs: got %+v", got.ConfigRefs)
	}

	if len(got.SecretRefs) != 1 || got.SecretRefs[0].Name != "db-password" {
		t.Errorf("secret refs: got %+v", got.SecretRefs)
	}

	absent := roundTrip(t, wire.ServiceRecord{ServiceID: "s2"})
	if absent.ConfigRefs != nil || absent.SecretRefs != nil || absent.NetworkRefs != nil {
		t.Error("unreported service reference lists must stay nil, not become empty")
	}
}
