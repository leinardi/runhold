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

// Package dispatcher routes controller→agent action requests over the hub.
package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	defaultActionTimeout = 30 * time.Second
	resultChanSize       = 1
)

// ErrAgentTimeout is returned when the agent does not reply within the action timeout.
var ErrAgentTimeout = errors.New("agent action timed out")

// Options carries the parameters for a single dispatched action.
type Options struct {
	AgentID    string
	Action     wire.ActionType
	TargetID   string
	TargetType audit.TargetType
	TargetName string
	NodeID     string
	PrevState  string
	Params     map[string]string
	Timeout    time.Duration // 0 uses defaultActionTimeout
}

// Dispatcher sends action.request envelopes to agents via the hub and waits for results.
type Dispatcher struct {
	hub     *hub.Hub
	auditor audit.Auditor
}

// New creates a Dispatcher.
func New(agentHub *hub.Hub, auditor audit.Auditor) *Dispatcher {
	return &Dispatcher{
		hub:     agentHub,
		auditor: auditor,
	}
}

// Run dispatches an action to the target agent, writes audit events, and returns the result.
func (disp *Dispatcher) Run(ctx context.Context, opts *Options) (wire.ActionResultPayload, error) {
	operationID := uuid.New().String()
	startedAt := time.Now().UTC()

	ident, _ := identity.FromContext(ctx)

	params := &auditParams{
		operationID: operationID,
		trigger:     triggerFromSource(ident.Source),
		actor:       ident.Actor,
		targetType:  opts.TargetType,
		targetID:    opts.TargetID,
		targetName:  opts.TargetName,
		nodeID:      opts.NodeID,
		action:      string(opts.Action),
		prevState:   opts.PrevState,
		startedAt:   startedAt,
	}

	result, err := disp.exchange(ctx, &exchangeRequest{
		operationID: operationID,
		startedAt:   startedAt,
		agentID:     opts.AgentID,
		action:      opts.Action,
		targetID:    opts.TargetID,
		params:      opts.Params,
		timeout:     opts.Timeout,
	})

	switch {
	case errors.Is(err, ErrAgentTimeout):
		params.result = audit.ResultFailure
		params.errorDetails = string(wire.ErrorCodeTimeout)
	case err != nil:
		params.result = audit.ResultFailure
		params.errorDetails = "send to agent: " + err.Error()
	default:
		params.result, params.errorDetails = auditOutcome(result)
	}

	_ = disp.recordAudit(ctx, params)
	recordActionMetric(opts.Action, params.result)

	if err != nil {
		return wire.ActionResultPayload{}, wrapExchangeErr(opts.AgentID, err)
	}

	return result, nil
}

// recordActionMetric counts the dispatched actions that have a canonical metric
// (metrics.md §7.8). Only successful dispatches are counted — a failed restart did not restart
// anything, and the audit event already carries the failure.
func recordActionMetric(action wire.ActionType, result audit.Result) {
	if result != audit.ResultSuccess {
		return
	}

	switch action { //nolint:exhaustive // only the actions with a canonical metric are counted
	case wire.ActionServiceRestart:
		metrics.RecordServiceRestart()
	case wire.ActionServiceRemove:
		metrics.RecordServiceRemoval()
	}
}

// CallOptions carries the parameters for a read-only agent RPC.
//
// It has no audit fields on purpose: reads are not audited (data-model.md §audit_events), so a
// caller that needs an audit trail is describing a mutation and belongs on Run instead.
type CallOptions struct {
	AgentID  string
	Action   wire.ActionType
	TargetID string
	Params   map[string]string
	Timeout  time.Duration // 0 uses defaultActionTimeout
}

// Call dispatches a read-only action to the target agent and returns the result without
// recording an audit event. Use it only for actions that cannot change engine state; anything
// that mutates must go through Run so the operation lands in the audit log.
func (disp *Dispatcher) Call(
	ctx context.Context,
	opts *CallOptions,
) (wire.ActionResultPayload, error) {
	result, err := disp.exchange(ctx, &exchangeRequest{
		operationID: uuid.New().String(),
		startedAt:   time.Now().UTC(),
		agentID:     opts.AgentID,
		action:      opts.Action,
		targetID:    opts.TargetID,
		params:      opts.Params,
		timeout:     opts.Timeout,
	})
	if err != nil {
		return wire.ActionResultPayload{}, wrapExchangeErr(opts.AgentID, err)
	}

	return result, nil
}

// exchangeRequest describes one request/response round trip with an agent.
type exchangeRequest struct {
	operationID string
	startedAt   time.Time
	agentID     string
	action      wire.ActionType
	targetID    string
	params      map[string]string
	timeout     time.Duration
}

// exchange sends the action envelope and waits for the correlated result. It records nothing:
// auditing is the caller's decision, since reads and mutations differ there.
//
// The returned error is either ErrAgentTimeout or the raw hub send error, left unwrapped so
// callers can attribute the failure before wrapping it for their own return.
func (disp *Dispatcher) exchange(
	ctx context.Context,
	exc *exchangeRequest,
) (wire.ActionResultPayload, error) {
	timeout := exc.timeout
	if timeout <= 0 {
		timeout = defaultActionTimeout
	}

	req := &wire.ActionRequestPayload{
		OperationID: exc.operationID,
		Action:      exc.action,
		TargetID:    exc.targetID,
		Params:      exc.params,
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("marshal action request: %w", err)
	}

	// The envelope ID doubles as the correlation key for the pending-result channel.
	envelopeID := exc.operationID
	env := &wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      envelopeID,
		TS:      exc.startedAt,
		Payload: payload,
	}

	resultCh := make(chan wire.ActionResultPayload, resultChanSize)
	disp.hub.RegisterPending(envelopeID, resultCh)

	defer disp.hub.UnregisterPending(envelopeID)

	logger.L().Debug("dispatcher: sending action",
		slog.String("operation_id", exc.operationID),
		slog.String("agent_id", exc.agentID),
		slog.String("action", string(exc.action)),
		slog.String("target_id", exc.targetID),
	)

	err = disp.hub.Send(exc.agentID, env)
	if err != nil {
		return wire.ActionResultPayload{}, err //nolint:wrapcheck // Run needs the bare error to build its audit detail; both callers wrap
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	select {
	case result := <-resultCh:
		logger.L().Debug("dispatcher: received result",
			slog.String("operation_id", exc.operationID),
			slog.String("status", string(result.Status)),
		)

		return result, nil

	case <-timeoutCtx.Done():
		return wire.ActionResultPayload{}, ErrAgentTimeout
	}
}

// wrapExchangeErr gives exchange's bare errors the caller-facing message, leaving
// ErrAgentTimeout unwrapped so handlers can keep matching it with errors.Is.
func wrapExchangeErr(agentID string, err error) error {
	if errors.Is(err, ErrAgentTimeout) {
		return err
	}

	return fmt.Errorf("send action to agent %q: %w", agentID, err)
}

// auditOutcome maps an agent's action status onto the audit result and error detail.
func auditOutcome(result wire.ActionResultPayload) (outcome audit.Result, errorDetails string) {
	switch result.Status {
	case wire.ActionStatusFailure:
		if result.Error != nil {
			return audit.ResultFailure, result.Error.Message
		}

		return audit.ResultFailure, ""
	case wire.ActionStatusPartial:
		return audit.ResultPartial, ""
	case wire.ActionStatusSuccess:
		return audit.ResultSuccess, ""
	}

	return audit.ResultSuccess, ""
}

type auditParams struct {
	operationID  string
	trigger      audit.Trigger
	actor        string
	targetType   audit.TargetType
	targetID     string
	targetName   string
	nodeID       string
	action       string
	prevState    string
	result       audit.Result
	errorDetails string
	startedAt    time.Time
}

func triggerFromSource(source string) audit.Trigger {
	switch source {
	case "api_token":
		return audit.TriggerAPIToken
	case identity.SourceScheduler:
		return audit.TriggerSchedule
	default:
		return audit.TriggerManual
	}
}

func (disp *Dispatcher) recordAudit(ctx context.Context, params *auditParams) error {
	runID, _ := audit.RunIDFromContext(ctx)

	evt := &audit.Event{
		OperationID:  params.operationID,
		RunID:        runID,
		Trigger:      params.trigger,
		Actor:        params.actor,
		TargetType:   params.targetType,
		TargetID:     params.targetID,
		TargetName:   params.targetName,
		NodeID:       params.nodeID,
		Action:       params.action,
		PrevState:    params.prevState,
		Result:       params.result,
		ErrorDetails: params.errorDetails,
		StartedAt:    params.startedAt,
		EndedAt:      time.Now().UTC(),
	}

	err := disp.auditor.Record(ctx, evt)
	if err != nil {
		return fmt.Errorf("record audit: %w", err)
	}

	return nil
}
