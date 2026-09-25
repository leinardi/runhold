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
	"fmt"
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
	refreshServiceFn   func(ctx context.Context, id, digest string) error
	removeServiceFn    func(ctx context.Context, id string) error
	removeNetworkFn    func(ctx context.Context, id string) error
	removeVolumeFn     func(ctx context.Context, name string) error
	removeConfigFn     func(ctx context.Context, id string) error
	removeSecretFn     func(ctx context.Context, id string) error
	inspectContainerFn func(ctx context.Context, id string) (json.RawMessage, error)
	inspectServiceFn   func(ctx context.Context, id string) (json.RawMessage, error)
	engineInspectFn    func(ctx context.Context) (json.RawMessage, error)
	pruneNodeFn        func(ctx context.Context, policy dockerclient.PrunePolicy) (*dockerclient.PruneResult, error)
	statsFn            func(ctx context.Context, ids []string) ([]dockerclient.ContainerStats, error)
	// "<kind>:<target>" per resource inspect the executor dispatched, in order.
	resourceInspects []string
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

func (m *mockOps) RemoveNetwork(ctx context.Context, id string) error {
	if m.removeNetworkFn != nil {
		return m.removeNetworkFn(ctx, id)
	}

	return nil
}

func (m *mockOps) RemoveVolume(ctx context.Context, name string) error {
	if m.removeVolumeFn != nil {
		return m.removeVolumeFn(ctx, name)
	}

	return nil
}

func (m *mockOps) RemoveConfig(ctx context.Context, id string) error {
	if m.removeConfigFn != nil {
		return m.removeConfigFn(ctx, id)
	}

	return nil
}

func (m *mockOps) RemoveSecret(ctx context.Context, id string) error {
	if m.removeSecretFn != nil {
		return m.removeSecretFn(ctx, id)
	}

	return nil
}

func (m *mockOps) RefreshServiceImageDigest(ctx context.Context, id, digest string) error {
	if m.refreshServiceFn != nil {
		return m.refreshServiceFn(ctx, id, digest)
	}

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

func (m *mockOps) EngineInspect(ctx context.Context) (json.RawMessage, error) {
	if m.engineInspectFn != nil {
		return m.engineInspectFn(ctx)
	}

	return json.RawMessage(`{}`), nil
}

// The four resource inspects share one recorded call, because what each test needs to know is
// which action reached the executor and with what target, not which of four identical readers ran.
func (m *mockOps) InspectNetworkJSON(_ context.Context, id string) (json.RawMessage, error) {
	m.resourceInspects = append(m.resourceInspects, "network:"+id)

	return json.RawMessage(`{"Name":"net"}`), nil
}

func (m *mockOps) InspectVolumeJSON(_ context.Context, name string) (json.RawMessage, error) {
	m.resourceInspects = append(m.resourceInspects, "volume:"+name)

	return json.RawMessage(`{"Name":"vol"}`), nil
}

func (m *mockOps) InspectConfigJSON(_ context.Context, id string) (json.RawMessage, error) {
	m.resourceInspects = append(m.resourceInspects, "config:"+id)

	return json.RawMessage(`{"ID":"cfg"}`), nil
}

func (m *mockOps) InspectSecretJSON(_ context.Context, id string) (json.RawMessage, error) {
	m.resourceInspects = append(m.resourceInspects, "secret:"+id)

	return json.RawMessage(`{"ID":"sec"}`), nil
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

func (m *mockOps) ContainerStats(
	ctx context.Context,
	ids []string,
) ([]dockerclient.ContainerStats, error) {
	if m.statsFn != nil {
		return m.statsFn(ctx, ids)
	}

	return nil, nil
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

func TestExecute(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   wire.ActionType
		targetID string
	}{
		{name: "ContainerStop_Success", action: wire.ActionContainerStop, targetID: "c1"},
		{name: "ContainerRemove_Success", action: wire.ActionContainerRemove, targetID: "c1"},
		{name: "ServiceRestart_Success", action: wire.ActionServiceRestart, targetID: "svc1"},
		{name: "ServiceRemove_Success", action: wire.ActionServiceRemove, targetID: "svc1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ex := executor.New(&mockOps{}, func() {})
			result := ex.Execute(context.Background(), makeReq(tc.action, tc.targetID))

			if result.Status != wire.ActionStatusSuccess {
				t.Errorf("status: got %q, want success", result.Status)
			}
		})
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

// A node's inspect is the agent's own engine, whatever node id the controller addressed it with.
func TestExecute_InspectNode_AnswersWithTheEngine(t *testing.T) {
	t.Parallel()

	raw := json.RawMessage(`{"ID":"ENGINE","Name":"castor"}`)
	calls := 0
	ops := &mockOps{
		engineInspectFn: func(_ context.Context) (json.RawMessage, error) {
			calls++

			return raw, nil
		},
	}
	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), makeReq(wire.ActionInspectNode, "node-1"))

	if result.Status != wire.ActionStatusSuccess || result.OutputRef == nil {
		t.Fatalf("result: %+v", result)
	}

	if calls != 1 || string(result.OutputRef.Inline) != string(raw) {
		t.Errorf("calls=%d inline=%s", calls, result.OutputRef.Inline)
	}
}

func TestExecute_InspectNode_TooLarge(t *testing.T) {
	t.Parallel()

	huge := json.RawMessage(`{"data":"` + strings.Repeat("x", 256*1024+1) + `"}`)
	ops := &mockOps{
		engineInspectFn: func(_ context.Context) (json.RawMessage, error) { return huge, nil },
	}
	result := executor.New(ops, func() {}).
		Execute(context.Background(), makeReq(wire.ActionInspectNode, "node-1"))

	if result.Error == nil || result.Error.Code != wire.ErrorCodeTooLarge {
		t.Errorf("error: got %v, want too_large", result.Error)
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

// The Resources view can open four more kinds of object, and each one has to reach the reader for
// its own kind: a network inspect answered by the volume reader would describe a different object
// under the requested name.
func TestExecute_ResourceInspects_ReachTheirOwnReader(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action wire.ActionType
		target string
		want   string
	}{
		{wire.ActionInspectNetwork, "net-1", "network:net-1"},
		{wire.ActionInspectVolume, "data", "volume:data"},
		{wire.ActionInspectConfig, "cfg-1", "config:cfg-1"},
		{wire.ActionInspectSecret, "sec-1", "secret:sec-1"},
	}

	for _, tc := range cases {
		t.Run(string(tc.action), func(t *testing.T) {
			t.Parallel()

			ops := &mockOps{}
			result := executor.New(ops, func() {}).
				Execute(context.Background(), makeReq(tc.action, tc.target))

			if result.Status != wire.ActionStatusSuccess {
				t.Fatalf("status: got %q, want success", result.Status)
			}

			if len(ops.resourceInspects) != 1 || ops.resourceInspects[0] != tc.want {
				t.Errorf("inspects: got %v, want [%s]", ops.resourceInspects, tc.want)
			}

			if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
				t.Error("expected the daemon document inline, got nothing")
			}
		})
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

// prunePlanEnvelope mirrors executor.prunePlanEnvelope's JSON shape (that type is unexported, so
// tests decode into an identical local struct instead of reaching into the package internals).
type prunePlanEnvelope struct {
	Plan   *dockerclient.PruneResult `json:"plan,omitempty"`
	Result *dockerclient.PruneResult `json:"result"`
}

// TestExecute_NodePrune_Success_RealRun_ComputesPlanFirst locks in maintenance.md §10.6: a real
// (non-dry-run) prune dispatch must compute a preview immediately before executing and embed it
// in the result — here asserted via two PruneNode calls (plan then real) and the envelope's Plan.
func TestExecute_NodePrune_Success_RealRun_ComputesPlanFirst(t *testing.T) {
	t.Parallel()

	var gotPolicies []dockerclient.PrunePolicy

	ops := &mockOps{
		pruneNodeFn: func(_ context.Context, policy dockerclient.PrunePolicy) (*dockerclient.PruneResult, error) {
			gotPolicies = append(gotPolicies, policy)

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

	if len(gotPolicies) != 2 {
		t.Fatalf("PruneNode calls = %d, want 2 (plan then real)", len(gotPolicies))
	}

	if !gotPolicies[0].DryRun {
		t.Errorf("first call policy.DryRun = false, want true (plan computed before execution)")
	}

	if gotPolicies[1].DryRun {
		t.Errorf("second call policy.DryRun = true, want false (the real execution)")
	}

	for i, policy := range gotPolicies {
		if policy.Until != 168*time.Hour || !policy.Containers || !policy.Images ||
			!policy.AllImages {
			t.Errorf("call %d: policy flags not parsed: %+v", i, policy)
		}
	}

	if result.OutputRef == nil {
		t.Fatal("expected output ref, got nil")
	}

	var decoded prunePlanEnvelope

	err := json.Unmarshal(result.OutputRef.Inline, &decoded)
	if err != nil {
		t.Fatalf("unmarshal output ref: %v", err)
	}

	if decoded.Plan == nil || decoded.Plan.Containers == nil || decoded.Plan.Containers.Count != 2 {
		t.Errorf("decoded plan: got %+v", decoded.Plan)
	}

	if decoded.Result == nil || decoded.Result.Containers == nil ||
		decoded.Result.Containers.Count != 2 || decoded.Result.Containers.SpaceReclaimed != 1024 {
		t.Errorf("decoded result: got %+v", decoded.Result)
	}
}

// TestExecute_NodePrune_DryRun_NeverComputesASeparatePlan asserts the dry-run path calls PruneNode
// exactly once and never embeds a Plan — Result already is the preview in that case.
func TestExecute_NodePrune_DryRun_NeverComputesASeparatePlan(t *testing.T) {
	t.Parallel()

	calls := 0

	ops := &mockOps{
		pruneNodeFn: func(_ context.Context, policy dockerclient.PrunePolicy) (*dockerclient.PruneResult, error) {
			calls++

			if !policy.DryRun {
				t.Errorf("call %d: policy.DryRun = false, want true", calls)
			}

			return &dockerclient.PruneResult{
				Containers: &dockerclient.PruneCategoryResult{Count: 5},
			}, nil
		},
	}

	req := makeReq(wire.ActionNodePrune, "")
	req.Params = map[string]string{"containers": "true", "dry_run": "true"}

	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), req)

	if result.Status != wire.ActionStatusSuccess {
		t.Fatalf("status: got %q, want success", result.Status)
	}

	if calls != 1 {
		t.Errorf(
			"PruneNode calls = %d, want 1 (no separate plan for an already-dry-run dispatch)",
			calls,
		)
	}

	var decoded prunePlanEnvelope

	err := json.Unmarshal(result.OutputRef.Inline, &decoded)
	if err != nil {
		t.Fatalf("unmarshal output ref: %v", err)
	}

	if decoded.Plan != nil {
		t.Errorf("decoded plan = %+v, want nil for a dry-run dispatch", decoded.Plan)
	}

	if decoded.Result == nil || decoded.Result.Containers == nil ||
		decoded.Result.Containers.Count != 5 {
		t.Errorf("decoded result: got %+v", decoded.Result)
	}
}

// TestExecute_NodePrune_RealRun_PlanFailure_ReturnsFailureBeforeExecuting asserts that if
// computing the pre-execution plan fails, the real deletion is never attempted.
func TestExecute_NodePrune_RealRun_PlanFailure_ReturnsFailureBeforeExecuting(t *testing.T) {
	t.Parallel()

	calls := 0

	ops := &mockOps{
		pruneNodeFn: func(_ context.Context, policy dockerclient.PrunePolicy) (*dockerclient.PruneResult, error) {
			calls++

			if !policy.DryRun {
				t.Error("real execution must not run when the plan computation failed")
			}

			return nil, errDockerFail
		},
	}

	req := makeReq(wire.ActionNodePrune, "")
	req.Params = map[string]string{"containers": "true", "dry_run": "false"}

	ex := executor.New(ops, func() {})
	result := ex.Execute(context.Background(), req)

	if result.Status != wire.ActionStatusFailure {
		t.Errorf("status: got %q, want failure", result.Status)
	}

	if calls != 1 {
		t.Errorf("PruneNode calls = %d, want 1 (only the plan attempt)", calls)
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

func TestExecute_ContainerStats_ParsesIDListAndReturnsSamples(t *testing.T) {
	t.Parallel()

	var got []string

	ops := &mockOps{
		statsFn: func(_ context.Context, ids []string) ([]dockerclient.ContainerStats, error) {
			got = ids

			return []dockerclient.ContainerStats{
				{ContainerID: "c1", CPUPercent: 12.5, MemoryBytes: 100},
				{ContainerID: "c2", Err: "no such container"},
			}, nil
		},
	}
	ex := executor.New(ops, func() {})

	req := makeReq(wire.ActionStatsContainers, "svc1")
	req.Params = map[string]string{"container_ids": "c1,c2"}

	result := ex.Execute(context.Background(), req)

	if result.Status != wire.ActionStatusSuccess {
		t.Fatalf("status: got %q, want success", result.Status)
	}

	if len(got) != 2 || got[0] != "c1" || got[1] != "c2" {
		t.Errorf("container IDs: got %v, want [c1 c2]", got)
	}

	if result.OutputRef == nil {
		t.Fatal("expected output ref, got nil")
	}

	var samples []dockerclient.ContainerStats

	err := json.Unmarshal(result.OutputRef.Inline, &samples)
	if err != nil {
		t.Fatalf("unmarshal samples: %v", err)
	}

	if len(samples) != 2 {
		t.Fatalf("samples: got %d, want 2", len(samples))
	}

	// A per-container failure must survive the round trip rather than being dropped, so the
	// controller can report a partial aggregate instead of a silently low one.
	if samples[1].Err != "no such container" {
		t.Errorf("second sample err: got %q, want %q", samples[1].Err, "no such container")
	}
}

// Stats sampling holds a Docker request open for a full collection cycle, so it must not take the
// executor's action mutex — otherwise a polling detail page parks every restart behind it.
func TestExecute_ContainerStats_DoesNotBlockOtherActions(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	sampling := make(chan struct{})
	restarted := make(chan struct{})

	ops := &mockOps{
		statsFn: func(_ context.Context, _ []string) ([]dockerclient.ContainerStats, error) {
			close(sampling)
			<-release

			return nil, nil
		},
		restartContainerFn: func(_ context.Context, _ string) error {
			close(restarted)

			return nil
		},
	}
	ex := executor.New(ops, func() {})

	statsReq := makeReq(wire.ActionStatsContainers, "svc1")
	statsReq.Params = map[string]string{"container_ids": "c1"}

	go ex.Execute(context.Background(), statsReq)

	<-sampling

	go ex.Execute(context.Background(), makeReq(wire.ActionContainerRestart, "c1"))

	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("restart blocked behind an in-flight stats sample")
	}

	close(release)
}

// TestExecutor_ResourceRemovals_DispatchToTheMatchingOperation pins each removal action to its own
// operation and target. A switch that sent volume.remove to RemoveNetwork would still "work" for
// every test that only asserts success, and would delete the wrong object in production.
func TestExecutor_ResourceRemovals_DispatchToTheMatchingOperation(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name     string
		action   wire.ActionType
		targetID string
		called   func(ops *mockOps, got *string)
	}{
		{
			name:     "network",
			action:   wire.ActionNetworkRemove,
			targetID: "net-1",
			called: func(ops *mockOps, got *string) {
				ops.removeNetworkFn = func(_ context.Context, id string) error {
					*got = id

					return nil
				}
			},
		},
		{
			name:     "volume",
			action:   wire.ActionVolumeRemove,
			targetID: "vol-1",
			called: func(ops *mockOps, got *string) {
				ops.removeVolumeFn = func(_ context.Context, name string) error {
					*got = name

					return nil
				}
			},
		},
		{
			name:     "config",
			action:   wire.ActionConfigRemove,
			targetID: "cfg-1",
			called: func(ops *mockOps, got *string) {
				ops.removeConfigFn = func(_ context.Context, id string) error {
					*got = id

					return nil
				}
			},
		},
		{
			name:     "secret",
			action:   wire.ActionSecretRemove,
			targetID: "sec-1",
			called: func(ops *mockOps, got *string) {
				ops.removeSecretFn = func(_ context.Context, id string) error {
					*got = id

					return nil
				}
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var got string

			ops := &mockOps{}
			testCase.called(ops, &got)

			exec := executor.New(ops, func() {})

			result := exec.Execute(context.Background(), &wire.ActionRequestPayload{
				OperationID: "op-1",
				Action:      testCase.action,
				TargetID:    testCase.targetID,
			})

			if result.Status != wire.ActionStatusSuccess {
				t.Fatalf("status = %q (%+v), want success", result.Status, result.Error)
			}

			if got != testCase.targetID {
				t.Errorf("operation received target %q, want %q", got, testCase.targetID)
			}
		})
	}
}

// TestExecutor_ResourceRemoval_UnsupportedIsItsOwnErrorCode: a resource Runhold does not support
// removing is a policy answer, not a malfunction. Reporting it as internal would tell an operator
// something went wrong and invite a retry that can never succeed.
func TestExecutor_ResourceRemoval_UnsupportedIsItsOwnErrorCode(t *testing.T) {
	t.Parallel()

	ops := &mockOps{
		removeVolumeFn: func(_ context.Context, _ string) error {
			return fmt.Errorf("%w: volume driver %q is not one Runhold supports removing",
				dockerclient.ErrRemovalUnsupported, "some-plugin")
		},
	}

	exec := executor.New(ops, func() {})

	result := exec.Execute(context.Background(), &wire.ActionRequestPayload{
		OperationID: "op-1",
		Action:      wire.ActionVolumeRemove,
		TargetID:    "vol-plugin",
	})

	if result.Status != wire.ActionStatusFailure {
		t.Fatalf("status = %q, want failure", result.Status)
	}

	if result.Error == nil || result.Error.Code != wire.ErrorCodeRemovalUnsupported {
		t.Fatalf("error = %+v, want code %q", result.Error, wire.ErrorCodeRemovalUnsupported)
	}

	// The reason travels with it: the UI renders it verbatim, so it must not be swallowed.
	if !strings.Contains(result.Error.Message, "some-plugin") {
		t.Errorf("message = %q, want it to carry the blocked reason", result.Error.Message)
	}
}

// TestExecutor_ServiceUpdate_UnsupportedIsItsOwnErrorCode: a service update refused before it
// reached the engine is a policy answer, for a restart and a digest refresh alike. Any other error
// from the same calls stays an ordinary failure.
func TestExecutor_ServiceUpdate_UnsupportedIsItsOwnErrorCode(t *testing.T) {
	t.Parallel()

	refused := fmt.Errorf("restart service %q: %w: redeploy the service",
		"svc-1", dockerclient.ErrServiceUpdateUnsupported)

	cases := []struct {
		name     string
		action   wire.ActionType
		err      error
		wantCode wire.ErrorCode
	}{
		{
			"restart refused",
			wire.ActionServiceRestart,
			refused,
			wire.ErrorCodeServiceUpdateUnsupported,
		},
		{
			"refresh refused",
			wire.ActionServiceDigestRefresh,
			refused,
			wire.ErrorCodeServiceUpdateUnsupported,
		},
		{"restart failed", wire.ActionServiceRestart, errDockerFail, wire.ErrorCodeInternal},
		{"refresh failed", wire.ActionServiceDigestRefresh, errDockerFail, wire.ErrorCodeInternal},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ops := &mockOps{
				restartServiceFn: func(context.Context, string) error { return tc.err },
				refreshServiceFn: func(context.Context, string, string) error { return tc.err },
			}

			result := executor.New(ops, func() {}).Execute(context.Background(),
				&wire.ActionRequestPayload{
					OperationID: "op-1",
					Action:      tc.action,
					TargetID:    "svc-1",
					Params:      map[string]string{"digest": "sha256:abc"},
				})

			if result.Status != wire.ActionStatusFailure {
				t.Fatalf("status = %q, want failure", result.Status)
			}

			if result.Error == nil || result.Error.Code != tc.wantCode {
				t.Fatalf("error = %+v, want code %q", result.Error, tc.wantCode)
			}

			if tc.wantCode == wire.ErrorCodeServiceUpdateUnsupported &&
				!strings.Contains(result.Error.Message, "redeploy") {
				t.Errorf("message = %q, want it to carry the remedy", result.Error.Message)
			}
		})
	}
}

// TestExecutor_ResourceRemoval_DaemonRefusalIsAFailure: a resource that is still in use is refused
// by the daemon, and that is an ordinary failure — the removal is supported, it just did not
// happen. It must not be reported as unsupported, which would mean "never try this again".
func TestExecutor_ResourceRemoval_DaemonRefusalIsAFailure(t *testing.T) {
	t.Parallel()

	ops := &mockOps{
		removeNetworkFn: func(_ context.Context, _ string) error {
			return errDockerFail
		},
	}

	exec := executor.New(ops, func() {})

	result := exec.Execute(context.Background(), &wire.ActionRequestPayload{
		OperationID: "op-1",
		Action:      wire.ActionNetworkRemove,
		TargetID:    "net-inuse",
	})

	if result.Status != wire.ActionStatusFailure {
		t.Fatalf("status = %q, want failure", result.Status)
	}

	if result.Error == nil || result.Error.Code != wire.ErrorCodeInternal {
		t.Fatalf("error = %+v, want code %q", result.Error, wire.ErrorCodeInternal)
	}
}
