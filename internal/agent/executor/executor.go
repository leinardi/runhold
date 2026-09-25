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

// Package executor runs controller-dispatched actions against the local Docker engine.
package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const inspectSizeCap = 256 * 1024 // 256 KiB

// Operations abstracts the Docker actions the executor can perform.
// Implementations are *dockerclient.Client in production and mock structs in tests.
//
//nolint:interfacebloat // one method per dispatchable action; splitting it would only scatter the same surface
type Operations interface {
	RestartContainer(ctx context.Context, containerID string) error
	StopContainer(ctx context.Context, containerID string) error
	RemoveContainer(ctx context.Context, containerID string) error
	RestartService(ctx context.Context, serviceID string) error
	RemoveService(ctx context.Context, serviceID string) error
	RemoveNetwork(ctx context.Context, networkID string) error
	RemoveVolume(ctx context.Context, volumeName string) error
	RemoveConfig(ctx context.Context, configID string) error
	RemoveSecret(ctx context.Context, secretID string) error
	RefreshServiceImageDigest(ctx context.Context, serviceID, newDigest string) error
	InspectContainerJSON(ctx context.Context, containerID string) (json.RawMessage, error)
	InspectServiceJSON(ctx context.Context, serviceID string) (json.RawMessage, error)
	EngineInspect(ctx context.Context) (json.RawMessage, error)
	InspectNetworkJSON(ctx context.Context, networkID string) (json.RawMessage, error)
	InspectVolumeJSON(ctx context.Context, volumeName string) (json.RawMessage, error)
	InspectConfigJSON(ctx context.Context, configID string) (json.RawMessage, error)
	InspectSecretJSON(ctx context.Context, secretID string) (json.RawMessage, error)
	ContainerStats(
		ctx context.Context,
		containerIDs []string,
	) ([]dockerclient.ContainerStats, error)
	PruneNode(
		ctx context.Context,
		policy dockerclient.PrunePolicy,
	) (*dockerclient.PruneResult, error)
}

// RefreshTrigger is a function the executor calls to request an immediate inventory refresh.
type RefreshTrigger func()

// ComposeRefresher runs a dispatched Compose digest refresh.
//
// Nil is a valid state: an executor built without one refuses the action rather than pretending to
// have run it. Production wires it on every agent image, since whether Compose can actually run is
// the refresher's own answer — a plugin that is not installed is a refusal with that reason, which
// is more useful than an action the executor claims not to know.
//
// A function rather than an Operations method because it is not a Docker call: it runs a bounded
// child process with its own preflight, postcondition and terminal state, and the interface every
// other action shares has nowhere to put any of that.
type ComposeRefresher func(
	ctx context.Context,
	request *wire.ComposeRefreshRequest,
) (*wire.ComposeRefreshResult, error)

// Executor dispatches action.request payloads to the local Docker engine.
// A single mutex serializes all action executions so the Docker engine sees
// at most one concurrent action per agent.
type Executor struct {
	ops     Operations
	refresh RefreshTrigger
	compose ComposeRefresher
	mu      sync.Mutex
}

// New creates an Executor.
func New(ops Operations, refresh RefreshTrigger) *Executor {
	return &Executor{
		ops:     ops,
		refresh: refresh,
	}
}

// WithComposeRefresh wires the Compose digest refresh. An executor without one refuses the action,
// which is the honest answer for an agent image that ships no Compose plugin.
func (ex *Executor) WithComposeRefresh(refresher ComposeRefresher) *Executor {
	ex.compose = refresher

	return ex
}

// Execute runs the action described by req and returns a result payload.
// The returned result always has its OperationID populated from req.
func (ex *Executor) Execute(
	ctx context.Context,
	req *wire.ActionRequestPayload,
) wire.ActionResultPayload {
	if serializedAction(req.Action) {
		ex.mu.Lock()
		defer ex.mu.Unlock()
	}

	result, err := ex.dispatch(ctx, req)
	if err != nil {
		return wire.ActionResultPayload{
			OperationID: req.OperationID,
			Status:      wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: err.Error(),
			},
		}
	}

	result.OperationID = req.OperationID

	return result
}

//nolint:cyclop,gocyclo,funlen // exhaustive action-type switch: size scales with the action list, not with logic
func (ex *Executor) dispatch(
	ctx context.Context,
	req *wire.ActionRequestPayload,
) (wire.ActionResultPayload, error) {
	switch req.Action {
	case wire.ActionContainerRestart:
		err := ex.ops.RestartContainer(ctx, req.TargetID)
		if err != nil {
			return wire.ActionResultPayload{}, fmt.Errorf("restart container: %w", err)
		}

		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil

	case wire.ActionContainerStop:
		err := ex.ops.StopContainer(ctx, req.TargetID)
		if err != nil {
			return wire.ActionResultPayload{}, fmt.Errorf("stop container: %w", err)
		}

		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil

	case wire.ActionContainerRemove:
		err := ex.ops.RemoveContainer(ctx, req.TargetID)
		if err != nil {
			return wire.ActionResultPayload{}, fmt.Errorf("remove container: %w", err)
		}

		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil

	case wire.ActionServiceRestart:
		return serviceUpdateResult(ex.ops.RestartService(ctx, req.TargetID), "restart service")

	case wire.ActionServiceRemove:
		err := ex.ops.RemoveService(ctx, req.TargetID)
		if err != nil {
			return wire.ActionResultPayload{}, fmt.Errorf("remove service: %w", err)
		}

		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil

	case wire.ActionServiceDigestRefresh:
		digest := req.Params["digest"]

		return serviceUpdateResult(
			ex.ops.RefreshServiceImageDigest(ctx, req.TargetID, digest),
			"refresh service image digest",
		)

	case wire.ActionComposeDigestRefresh:
		return ex.dispatchComposeRefresh(ctx, req)

	case wire.ActionNetworkRemove:
		return removalResult(ex.ops.RemoveNetwork(ctx, req.TargetID), "remove network")

	case wire.ActionVolumeRemove:
		return removalResult(ex.ops.RemoveVolume(ctx, req.TargetID), "remove volume")

	case wire.ActionConfigRemove:
		return removalResult(ex.ops.RemoveConfig(ctx, req.TargetID), "remove config")

	case wire.ActionSecretRemove:
		return removalResult(ex.ops.RemoveSecret(ctx, req.TargetID), "remove secret")

	case wire.ActionInventoryRefresh:
		ex.refresh()

		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil

	case wire.ActionNodePrune:
		return ex.dispatchPruneNode(ctx, req)

	case wire.ActionInspectContainer:
		return inspectJSON(ctx, req.TargetID, ex.ops.InspectContainerJSON)

	case wire.ActionInspectService:
		return inspectJSON(ctx, req.TargetID, ex.ops.InspectServiceJSON)

	case wire.ActionInspectNode:
		// The agent describes its own engine rather than asking Swarm about the node: node inspect is
		// manager-only, and a node's inspect is always dispatched to the agent on that node.
		return inspectJSON(
			ctx,
			req.TargetID,
			func(ctx context.Context, _ string) (json.RawMessage, error) {
				return ex.ops.EngineInspect(ctx)
			},
		)

	case wire.ActionInspectNetwork:
		return inspectJSON(ctx, req.TargetID, ex.ops.InspectNetworkJSON)

	case wire.ActionInspectVolume:
		return inspectJSON(ctx, req.TargetID, ex.ops.InspectVolumeJSON)

	case wire.ActionInspectConfig:
		return inspectJSON(ctx, req.TargetID, ex.ops.InspectConfigJSON)

	// The daemon never returns a secret's value on any read path, so this carries metadata only.
	case wire.ActionInspectSecret:
		return inspectJSON(ctx, req.TargetID, ex.ops.InspectSecretJSON)

	case wire.ActionStatsContainers:
		return ex.dispatchContainerStats(ctx, req)

	case wire.ActionLogsStart,
		wire.ActionLogsStop,
		wire.ActionAgentLogsStart,
		wire.ActionServiceLogsStart:
		// Log streams are intercepted in transport/agent before reaching the executor; this path is
		// unreachable in practice but kept exhaustive.
		return wire.ActionResultPayload{
			Status: wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: "log streaming not yet implemented",
			},
		}, nil

	case wire.ActionTerminalStart, wire.ActionTerminalStop:
		// Terminal sessions are intercepted in transport/agent before reaching the executor
		// (same as logs.start/stop); this path is unreachable in practice but kept exhaustive.
		return wire.ActionResultPayload{
			Status: wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: "terminal actions must not reach the executor",
			},
		}, nil

	default:
		return wire.ActionResultPayload{}, fmt.Errorf( //nolint:err113 // action name is runtime data, not a sentinel
			"unknown action %q",
			req.Action,
		)
	}
}

// removalResult maps a resource removal's error onto the action result.
//
// A resource Runhold does not support removing is reported with its own error code rather than as
// an internal error: nothing malfunctioned and nothing was attempted, the answer is a policy
// decision the operator should read verbatim, and no amount of retrying will change it. Everything
// else — including the daemon refusing to remove something still in use — is returned as an error
// so Execute wraps it the same way every other action's failure is wrapped.
func removalResult(err error, action string) (wire.ActionResultPayload, error) {
	switch {
	case errors.Is(err, dockerclient.ErrRemovalUnsupported):
		return wire.ActionResultPayload{
			Status: wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeRemovalUnsupported,
				Message: err.Error(),
			},
		}, nil

	case err != nil:
		return wire.ActionResultPayload{}, fmt.Errorf("%s: %w", action, err)

	default:
		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil
	}
}

// serviceUpdateResult maps a service restart's or digest refresh's error onto the action result.
//
// A service Runhold refused to update is reported with its own code, for the reasons removalResult
// gives: nothing was sent to the daemon, the message names the remedy, and retrying cannot help
// until the service is redeployed. Every other error is wrapped like any other action's failure.
func serviceUpdateResult(err error, action string) (wire.ActionResultPayload, error) {
	switch {
	case errors.Is(err, dockerclient.ErrServiceUpdateUnsupported):
		return wire.ActionResultPayload{
			Status: wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeServiceUpdateUnsupported,
				Message: err.Error(),
			},
		}, nil

	case err != nil:
		return wire.ActionResultPayload{}, fmt.Errorf("%s: %w", action, err)

	default:
		return wire.ActionResultPayload{Status: wire.ActionStatusSuccess}, nil
	}
}

// serializedAction reports whether the action must hold the executor mutex.
//
// Everything that touches engine state does, so the Docker engine sees at most one action per
// agent at a time. Container stats sampling is the exception: it is read-only and deliberately
// slow (the Docker stats endpoint returns the second of two collection cycles, ~1 s), so holding
// the mutex for it would park restarts and removals behind a detail page's polling.
// serializedAction says which actions take the executor's single mutex.
//
// Two do not. Stats is a read. A Compose refresh is excluded for the opposite reason: it can run
// for minutes, and holding the mutex for that long would block every restart, stop and removal on
// the node behind one image pull. Its own duplicate protection is stronger than the mutex anyway --
// a second refresh of the same target is refused outright rather than queued, because waiting would
// start it at the worst possible instant.
func serializedAction(action wire.ActionType) bool {
	return action != wire.ActionStatsContainers && action != wire.ActionComposeDigestRefresh
}

// dispatchComposeRefresh runs a Compose digest refresh and reports its terminal state.
//
// The result carries its own verdict, which is why the status here is read from it rather than
// decided here: `partial` on the wire is both "some instances refreshed and some did not" and "the
// agent could not tell", and only the result can say which.
func (ex *Executor) dispatchComposeRefresh(
	ctx context.Context,
	req *wire.ActionRequestPayload,
) (wire.ActionResultPayload, error) {
	if ex.compose == nil {
		return wire.ActionResultPayload{
			Status: wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: "this agent cannot run Compose refreshes",
			},
		}, nil
	}

	result, err := ex.compose(ctx, req.ComposeRefresh)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("compose digest refresh: %w", err)
	}

	return wire.ActionResultPayload{
		Status:         composeStatus(result),
		ComposeRefresh: result,
	}, nil
}

// composeStatus is the wire status the agent's own terminal state calls for.
func composeStatus(result *wire.ComposeRefreshResult) wire.ActionStatus {
	state, known := composecli.TerminalStateOfResult(result)
	if !known {
		// A determination this build cannot resolve is not a success. The controller reads the
		// determination itself and records `indeterminate`; `partial` is the status that does not
		// claim more than that.
		return wire.ActionStatusPartial
	}

	return state.Status
}

// statsParamContainerIDs is the stats.containers wire action's Params key: a comma-separated
// container ID list. The action carries a list rather than reusing TargetID so a service
// aggregate costs one round trip per agent instead of one per replica.
const statsParamContainerIDs = "container_ids"

func (ex *Executor) dispatchContainerStats(
	ctx context.Context,
	req *wire.ActionRequestPayload,
) (wire.ActionResultPayload, error) {
	raw := req.Params[statsParamContainerIDs]

	containerIDs := []string{}
	if raw != "" {
		containerIDs = strings.Split(raw, ",")
	}

	samples, err := ex.ops.ContainerStats(ctx, containerIDs)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("container stats: %w", err)
	}

	encoded, err := json.Marshal(samples)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("marshal container stats: %w", err)
	}

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: encoded},
	}, nil
}

// prunePolicyParams enumerates the node.prune wire action's Params keys.
const (
	pruneParamUntil           = "until"
	pruneParamContainers      = "containers"
	pruneParamNetworks        = "networks"
	pruneParamImages          = "images"
	pruneParamBuildCache      = "build_cache"
	pruneParamAllImages       = "all_images"
	pruneParamVolumes         = "volumes"
	pruneParamDryRun          = "dry_run"
	pruneParamProtectOverride = "protect_override"
)

// prunePlanEnvelope is the node.prune wire action's OutputRef payload shape. For a real
// (non-dry-run) dispatch, Plan is the preview computed immediately before execution and Result is
// the actual outcome (maintenance.md §10.6: "A real prune run should reference the preview or
// regenerate one immediately before execution"). For a dry-run dispatch, Plan is omitted since
// Result already *is* the preview. Mirrored (for decoding) by maintenance.pruneDispatchEnvelope.
type prunePlanEnvelope struct {
	Plan   *dockerclient.PruneResult `json:"plan,omitempty"`
	Result *dockerclient.PruneResult `json:"result"`
}

func (ex *Executor) dispatchPruneNode(
	ctx context.Context,
	req *wire.ActionRequestPayload,
) (wire.ActionResultPayload, error) {
	policy, err := parsePrunePolicy(req.Params)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("parse prune policy: %w", err)
	}

	envelope := prunePlanEnvelope{}

	if !policy.DryRun {
		planPolicy := policy
		planPolicy.DryRun = true

		plan, planErr := ex.ops.PruneNode(ctx, planPolicy)
		if planErr != nil {
			return wire.ActionResultPayload{}, fmt.Errorf("compute prune plan: %w", planErr)
		}

		envelope.Plan = plan
	}

	result, err := ex.ops.PruneNode(ctx, policy)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("prune node: %w", err)
	}

	envelope.Result = result

	raw, err := json.Marshal(envelope)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("marshal prune result: %w", err)
	}

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: raw},
	}, nil
}

func parsePrunePolicy(params map[string]string) (dockerclient.PrunePolicy, error) {
	policy := dockerclient.PrunePolicy{}

	if raw, ok := params[pruneParamUntil]; ok && raw != "" {
		until, err := time.ParseDuration(raw)
		if err != nil {
			return policy, fmt.Errorf("parse %q duration %q: %w", pruneParamUntil, raw, err)
		}

		policy.Until = until
	}

	boolFields := []struct {
		key string
		dst *bool
	}{
		{pruneParamContainers, &policy.Containers},
		{pruneParamNetworks, &policy.Networks},
		{pruneParamImages, &policy.Images},
		{pruneParamBuildCache, &policy.BuildCache},
		{pruneParamAllImages, &policy.AllImages},
		{pruneParamVolumes, &policy.Volumes},
		{pruneParamDryRun, &policy.DryRun},
		{pruneParamProtectOverride, &policy.ProtectOverride},
	}

	for _, field := range boolFields {
		raw, ok := params[field.key]
		if !ok || raw == "" {
			continue
		}

		val, err := strconv.ParseBool(raw)
		if err != nil {
			return policy, fmt.Errorf("parse %q bool %q: %w", field.key, raw, err)
		}

		*field.dst = val
	}

	return policy, nil
}

func inspectJSON(
	ctx context.Context,
	targetID string,
	inspectFn func(context.Context, string) (json.RawMessage, error),
) (wire.ActionResultPayload, error) {
	raw, err := inspectFn(ctx, targetID)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("inspect: %w", err)
	}

	if len(raw) > inspectSizeCap {
		return wire.ActionResultPayload{
			Status: wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code: wire.ErrorCodeTooLarge,
				Message: fmt.Sprintf(
					"inspect payload %d bytes exceeds %d byte cap",
					len(raw),
					inspectSizeCap,
				),
			},
		}, nil
	}

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: raw},
	}, nil
}
