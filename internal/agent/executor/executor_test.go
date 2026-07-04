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

package executor_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

var errDockerFail = errors.New("docker error")

// mockOps implements executor.Operations for testing.
type mockOps struct {
	restartContainerFn func(ctx context.Context, id string) error
	stopContainerFn    func(ctx context.Context, id string) error
	removeContainerFn  func(ctx context.Context, id string) error
	restartServiceFn   func(ctx context.Context, id string) error
	removeServiceFn    func(ctx context.Context, id string) error
	inspectContainerFn func(ctx context.Context, id string) (json.RawMessage, error)
	inspectServiceFn   func(ctx context.Context, id string) (json.RawMessage, error)
	inspectNodeFn      func(ctx context.Context, id string) (json.RawMessage, error)
	pruneNodeFn        func(ctx context.Context, policy dockerclient.PrunePolicy) (*dockerclient.PruneResult, error)
}

func (m *mockOps) RestartContainer(ctx context.Context, id string) error {
	if m.restartContainerFn != nil {
		return m.restartContainerFn(ctx, id)
	}

	return nil
}

func (m *mockOps) StopContainer(ctx context.Context, id string) error {
	if m.stopContainerFn != nil {
		return m.stopContainerFn(ctx, id)
	}

	return nil
}

func (m *mockOps) RemoveContainer(ctx context.Context, id string) error {
	if m.removeContainerFn != nil {
		return m.removeContainerFn(ctx, id)
	}

	return nil
}

func (m *mockOps) RestartService(ctx context.Context, id string) error {
	if m.restartServiceFn != nil {
		return m.restartServiceFn(ctx, id)
	}

	return nil
}

func (m *mockOps) RemoveService(ctx context.Context, id string) error {
	if m.removeServiceFn != nil {
		return m.removeServiceFn(ctx, id)
	}

	return nil
}

func (*mockOps) RefreshServiceImageDigest(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockOps) InspectContainerJSON(ctx context.Context, id string) (json.RawMessage, error) {
	if m.inspectContainerFn != nil {
		return m.inspectContainerFn(ctx, id)
	}

	return json.RawMessage(`{}`), nil
}

func (m *mockOps) InspectServiceJSON(ctx context.Context, id string) (json.RawMessage, error) {
	if m.inspectServiceFn != nil {
		return m.inspectServiceFn(ctx, id)
	}

	return json.RawMessage(`{}`), nil
}

func (m *mockOps) InspectNodeJSON(ctx context.Context, id string) (json.RawMessage, error) {
	if m.inspectNodeFn != nil {
		return m.inspectNodeFn(ctx, id)
	}

	return json.RawMessage(`{}`), nil
}

func (m *mockOps) PruneNode(
	ctx context.Context,
	policy dockerclient.PrunePolicy,
) (*dockerclient.PruneResult, error) {
	if m.pruneNodeFn != nil {
		return m.pruneNodeFn(ctx, policy)
	}

	return &dockerclient.PruneResult{}, nil
}

func makeReq(action wire.ActionType, targetID string) *wire.ActionRequestPayload {
	return &wire.ActionRequestPayload{
		OperationID: "op-1",
		Action:      action,
		TargetID:    targetID,
	}
}

func TestExecute_ContainerRestart_Success(t *testing.T) {
	t.Parallel()

	ops := &mockOps{}
	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionContainerRestart, "c1"))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}

	if result.OperationID != "op-1" {
		t.Errorf("operationID: got %q, want op-1", result.OperationID)
	}
}

func TestExecute_ContainerStop_Success(t *testing.T) {
	t.Parallel()

	ex := executor.New(&mockOps{}, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionContainerStop, "c1"))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

func TestExecute_ContainerRemove_Success(t *testing.T) {
	t.Parallel()

	ex := executor.New(&mockOps{}, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionContainerRemove, "c1"))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

func TestExecute_ServiceRestart_Success(t *testing.T) {
	t.Parallel()

	ex := executor.New(&mockOps{}, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionServiceRestart, "svc1"))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

func TestExecute_ServiceRemove_Success(t *testing.T) {
	t.Parallel()

	ex := executor.New(&mockOps{}, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionServiceRemove, "svc1"))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

func TestExecute_InventoryRefresh_CallsTrigger(t *testing.T) {
	t.Parallel()

	triggered := false
	ex := executor.New(&mockOps{}, func() { triggered = true })
	result := ex.Execute(context.Background(), makeReq(wire.ActionInventoryRefresh, ""))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}

	if !triggered {
		t.Error("refresh trigger not called")
	}
}

func TestExecute_DockerFailure_ReturnsFailure(t *testing.T) {
	t.Parallel()

	ops := &mockOps{
		restartContainerFn: func(_ context.Context, _ string) error {
			return errDockerFail
		},
	}
	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionContainerRestart, "c1"))

	if result.Status != wire.ActionStatusFailure {
		t.Errorf("status: got %q, want failure", result.Status)
	}

	if result.Error == nil {
		t.Fatal("expected error payload, got nil")
	}

	if result.Error.Code != wire.ErrorCodeInternal {
		t.Errorf("error code: got %q, want internal", result.Error.Code)
	}
}

func TestExecute_InspectContainer_Success(t *testing.T) {
	t.Parallel()

	raw := json.RawMessage(`{"id":"c1","name":"mycontainer"}`)
	ops := &mockOps{
		inspectContainerFn: func(_ context.Context, _ string) (json.RawMessage, error) {
			return raw, nil
		},
	}
	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionInspectContainer, "c1"))

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}

	if result.OutputRef == nil {
		t.Fatal("expected output ref, got nil")
	}

	if string(result.OutputRef.Inline) != string(raw) {
		t.Errorf("inline: got %s, want %s", result.OutputRef.Inline, raw)
	}
}

func TestExecute_InspectService_TooLarge(t *testing.T) {
	t.Parallel()

	// Build a payload larger than 256 KiB.
	huge := json.RawMessage(`{"data":"` + strings.Repeat("x", 256*1024+1) + `"}`)
	ops := &mockOps{
		inspectServiceFn: func(_ context.Context, _ string) (json.RawMessage, error) {
			return huge, nil
		},
	}
	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionInspectService, "svc1"))

	if result.Status != wire.ActionStatusFailure {
		t.Errorf("status: got %q, want failure", result.Status)
	}

	if result.Error == nil || result.Error.Code != wire.ErrorCodeTooLarge {
		t.Errorf("error code: got %v, want too_large", result.Error)
	}
}

func TestExecute_UnknownAction_ReturnsFailure(t *testing.T) {
	t.Parallel()

	ex := executor.New(&mockOps{}, func() {})
	result := ex.Execute(context.Background(), makeReq("unknown.action", "x"))

	if result.Status != wire.ActionStatusFailure {
		t.Errorf("status: got %q, want failure", result.Status)
	}
}

func TestExecute_NodePrune_Success(t *testing.T) {
	t.Parallel()

	var gotPolicy dockerclient.PrunePolicy

	ops := &mockOps{
		pruneNodeFn: func(_ context.Context, policy dockerclient.PrunePolicy) (*dockerclient.PruneResult, error) {
			gotPolicy = policy

			return &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{Count: 2, SpaceReclaimed: 1024},
			}, nil
		},
	}

	req := makeReq(wire.ActionNodePrune, "")
	req.Params = map[string]string{
		"until":      "168h",
		"containers": "true",
		"images":     "true",
		"all_images": "true",
		"dry_run":    "false",
	}

	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), req)

	if result.Status != wire.ActionStatusSuccess {
		t.Fatalf("status: got %q, want success", result.Status)
	}

	if gotPolicy.Until != 168*time.Hour {
		t.Errorf("until: got %v, want 168h", gotPolicy.Until)
	}

	if !gotPolicy.Containers || !gotPolicy.Images || !gotPolicy.AllImages {
		t.Errorf("policy flags not parsed: %+v", gotPolicy)
	}

	if gotPolicy.Networks || gotPolicy.BuildCache || gotPolicy.Volumes || gotPolicy.DryRun {
		t.Errorf("unset policy flags should stay false: %+v", gotPolicy)
	}

	if result.OutputRef == nil {
		t.Fatal("expected output ref, got nil")
	}

	var decoded dockerclient.PruneResult

	err := json.Unmarshal(result.OutputRef.Inline, &decoded)
	if err != nil {
		t.Fatalf("unmarshal output ref: %v", err)
	}

	if decoded.Containers == nil || decoded.Containers.Count != 2 ||
		decoded.Containers.SpaceReclaimed != 1024 {
		t.Errorf("decoded result: got %+v", decoded)
	}
}

func TestExecute_NodePrune_InvalidParam_ReturnsFailure(t *testing.T) {
	t.Parallel()

	req := makeReq(wire.ActionNodePrune, "")
	req.Params = map[string]string{"until": "not-a-duration"}

	ex := executor.New(&mockOps{}, func() {})
	result := ex.Execute(context.Background(), req)

	if result.Status != wire.ActionStatusFailure {
		t.Errorf("status: got %q, want failure", result.Status)
	}
}

func TestExecute_NodePrune_DockerFailure_ReturnsFailure(t *testing.T) {
	t.Parallel()

	ops := &mockOps{
		pruneNodeFn: func(_ context.Context, _ dockerclient.PrunePolicy) (*dockerclient.PruneResult, error) {
			return nil, errDockerFail
		},
	}

	req := makeReq(wire.ActionNodePrune, "")
	req.Params = map[string]string{"containers": "true"}

	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), req)

	if result.Status != wire.ActionStatusFailure {
		t.Errorf("status: got %q, want failure", result.Status)
	}
}
