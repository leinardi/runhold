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
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultActionTimeout
	}

	operationID := uuid.New().String()
	startedAt := time.Now().UTC()

	ident, _ := identity.FromContext(ctx)

	trigger := triggerFromSource(ident.Source)

	req := &wire.ActionRequestPayload{
		OperationID: operationID,
		Action:      opts.Action,
		TargetID:    opts.TargetID,
		Params:      opts.Params,
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return wire.ActionResultPayload{}, fmt.Errorf("marshal action request: %w", err)
	}

	envelopeID := operationID
	env := &wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      envelopeID,
		TS:      startedAt,
		Payload: payload,
	}

	resultCh := make(chan wire.ActionResultPayload, resultChanSize)
	disp.hub.RegisterPending(envelopeID, resultCh)

	defer disp.hub.UnregisterPending(envelopeID)

	logger.L().Debug("dispatcher: sending action",
		slog.String("operation_id", operationID),
		slog.String("agent_id", opts.AgentID),
		slog.String("action", string(opts.Action)),
		slog.String("target_id", opts.TargetID),
	)

	err = disp.hub.Send(opts.AgentID, env)
	if err != nil {
		_ = disp.recordAudit(ctx, &auditParams{
			operationID:  operationID,
			trigger:      trigger,
			actor:        ident.Actor,
			targetType:   opts.TargetType,
			targetID:     opts.TargetID,
			targetName:   opts.TargetName,
			nodeID:       opts.NodeID,
			action:       string(opts.Action),
			prevState:    opts.PrevState,
			result:       audit.ResultFailure,
			errorDetails: "send to agent: " + err.Error(),
			startedAt:    startedAt,
		})

		return wire.ActionResultPayload{}, fmt.Errorf(
			"send action to agent %q: %w",
			opts.AgentID,
			err,
		)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	select {
	case result := <-resultCh:
		logger.L().Debug("dispatcher: received result",
			slog.String("operation_id", operationID),
			slog.String("status", string(result.Status)),
		)

		auditResult := audit.ResultSuccess
		errorDetails := ""

		switch result.Status {
		case wire.ActionStatusSuccess:
			// auditResult already set to ResultSuccess
		case wire.ActionStatusFailure:
			auditResult = audit.ResultFailure

			if result.Error != nil {
				errorDetails = result.Error.Message
			}
		case wire.ActionStatusPartial:
			auditResult = audit.ResultPartial
		}

		_ = disp.recordAudit(ctx, &auditParams{
			operationID:  operationID,
			trigger:      trigger,
			actor:        ident.Actor,
			targetType:   opts.TargetType,
			targetID:     opts.TargetID,
			targetName:   opts.TargetName,
			nodeID:       opts.NodeID,
			action:       string(opts.Action),
			prevState:    opts.PrevState,
			result:       auditResult,
			errorDetails: errorDetails,
			startedAt:    startedAt,
		})

		return result, nil

	case <-timeoutCtx.Done():
		_ = disp.recordAudit(ctx, &auditParams{
			operationID:  operationID,
			trigger:      trigger,
			actor:        ident.Actor,
			targetType:   opts.TargetType,
			targetID:     opts.TargetID,
			targetName:   opts.TargetName,
			nodeID:       opts.NodeID,
			action:       string(opts.Action),
			prevState:    opts.PrevState,
			result:       audit.ResultFailure,
			errorDetails: string(wire.ErrorCodeTimeout),
			startedAt:    startedAt,
		})

		return wire.ActionResultPayload{}, ErrAgentTimeout
	}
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
