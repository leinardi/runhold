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

package terminal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
)

// RecordEndRequest writes terminal.end_requested on the caller's goroutine and fails closed.
//
// The REST end path calls it twice: once with a success outcome before submitting End, so a
// session is never stopped without the request being recorded against the caller who asked for it
// — a different actor from the owner the terminal.end record names — and once with a failure
// outcome if the end is then refused, so the trail does not show a request that appears to have
// been granted.
//
// The failure call needs the session to still exist, since that is where the record's target comes
// from. When the session vanished entirely, there is nothing left to record against and the
// session's own terminal.end is the account of what happened to it.
func (mgr *Manager) RecordEndRequest(
	ctx context.Context,
	ident identity.Identity,
	sessionID string,
	outcome audit.Result,
	cause error,
) error {
	sess, err := mgr.lookup(sessionID)
	if err != nil {
		return err
	}

	type endRequestedDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Owner     string `json:"owner"`
	}

	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    triggerFromSource(ident.Source),
		Actor:      ident.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   sess.containerID,
		NodeID:     sess.nodeID,
		Action:     "terminal.end_requested",
		PrevState: marshalDetails(endRequestedDetails{
			SessionID: sess.id,
			AgentID:   sess.agentID,
			Owner:     sess.owner.Actor,
		}),
		Result:    outcome,
		StartedAt: now,
		EndedAt:   now,
	}

	if cause != nil {
		evt.ErrorDetails = cause.Error()
	}

	return mgr.recordSync(ctx, evt)
}

// recordSync writes an event the caller is waiting on, bounded by the audit context so it cannot
// outlive shutdown.
func (mgr *Manager) recordSync(ctx context.Context, evt *audit.Event) error {
	writeCtx, cancel := context.WithTimeout(mgr.auditCtx, syncAuditTimeout)
	defer cancel()

	// The caller's context is honored too: a browser that gave up should not hold a write.
	if ctx.Err() != nil {
		return fmt.Errorf("record %s audit: %w", evt.Action, ctx.Err())
	}

	//nolint:contextcheck // deliberate: the write is bounded by the manager's audit context so a
	// record survives the request that produced it, and the caller's context is checked above
	err := mgr.auditor.Record(writeCtx, evt)
	if err != nil {
		return fmt.Errorf("record %s audit: %w", evt.Action, err)
	}

	return nil
}

// queueDetachAudit records an attachment going away. It goes through the queue: no user is waiting
// on it and the actor must not block, but it must not be lost either.
func (mgr *Manager) queueDetachAudit(sess *session, reason string) {
	type detachDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Reason    string `json:"reason"`
	}

	now := time.Now().UTC()

	mgr.auditQueue.Submit(&audit.Event{
		Trigger:    sess.trigger,
		Actor:      sess.owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   sess.containerID,
		NodeID:     sess.nodeID,
		Action:     "terminal.detach",
		PrevState: marshalDetails(detachDetails{
			SessionID: sess.id,
			AgentID:   sess.agentID,
			Reason:    reason,
		}),
		Result:    audit.ResultSuccess,
		StartedAt: now,
		EndedAt:   now,
	})
}

// recordEndAudit records the end of a session. Its details say exactly what the controller knows:
// the reason it ended, whether the agent confirmed it stopped, and whether the agent was still
// connected — never that the container process exited, which the controller cannot observe.
func (mgr *Manager) recordEndAudit(sess *session) {
	type endDetails struct {
		DurationMs           int64  `json:"durationMs"`
		ExitCode             *int   `json:"exitCode,omitempty"`
		Reason               string `json:"reason"`
		EndRequested         string `json:"endRequested,omitempty"`
		EndedBy              string `json:"endedBy,omitempty"`
		AgentReportedStopped bool   `json:"agentReportedStopped,omitempty"`
		AgentDisconnected    bool   `json:"agentDisconnected,omitempty"`
		AttachCount          int    `json:"attachCount"`
	}

	endedAt := time.Now().UTC()

	details := endDetails{
		DurationMs:           endedAt.Sub(sess.startedAt).Milliseconds(),
		ExitCode:             sess.exitCode,
		Reason:               sess.endReason,
		EndedBy:              sess.endedBy,
		AgentReportedStopped: sess.agentReportedStopped,
		AgentDisconnected:    sess.agentDisconnected,
		AttachCount:          sess.attachCount,
	}

	// When the agent's own account won over the reason the controller asked for, the request is
	// still recorded — otherwise the trail would show a session that ended for its own reasons
	// with no sign anyone asked.
	if sess.endCause != "" && sess.endCause != sess.endReason {
		details.EndRequested = sess.endCause
	}

	mgr.auditQueue.Submit(&audit.Event{
		Trigger:    sess.trigger,
		Actor:      sess.owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   sess.containerID,
		NodeID:     sess.nodeID,
		Action:     "terminal.end",
		PrevState:  marshalDetails(details),
		Result:     audit.ResultSuccess,
		StartedAt:  endedAt,
		EndedAt:    endedAt,
	})
}

func marshalDetails(details any) string {
	data, err := json.Marshal(details)
	if err != nil {
		logger.L().Warn("terminal: marshal audit details", slog.String("err", err.Error()))

		return ""
	}

	return string(data)
}

func triggerFromSource(source string) audit.Trigger {
	switch source {
	case "api_token":
		return audit.TriggerAPIToken
	default:
		return audit.TriggerManual
	}
}

// recordStartAuditSync writes terminal.start on the caller's goroutine and fails the start when it
// cannot be written. The record means the controller accepted the session, not that a shell was
// resolved: it is written before anything is dispatched, so an accepted session is never invisible.
func (mgr *Manager) recordStartAuditSync(
	ctx context.Context,
	owner Owner,
	params StartParams,
	sessionID, agentID, nodeID string,
) error {
	type startDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Shell     string `json:"shell,omitempty"`
		Cmd       string `json:"cmd,omitempty"`
	}

	details := startDetails{SessionID: sessionID, AgentID: agentID}
	if params.Cmd != "" {
		details.Cmd = params.Cmd
	} else {
		details.Shell = strings.Join(mgr.cfg.DefaultShells, ",")
	}

	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    triggerFromSource(owner.Source),
		Actor:      owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   params.ContainerID,
		NodeID:     nodeID,
		Action:     "terminal.start",
		PrevState:  marshalDetails(details),
		Result:     audit.ResultSuccess,
		StartedAt:  now,
		EndedAt:    now,
	}

	return mgr.recordSync(ctx, evt)
}

// recordAttachAuditSync writes terminal.attach before the replacement becomes final.
func (mgr *Manager) recordAttachAuditSync(
	ctx context.Context,
	sess *session,
	owner Owner,
	decision *attachDecision,
) error {
	type attachDetails struct {
		SessionID       string `json:"sessionId"`
		AgentID         string `json:"agentId"`
		Superseded      bool   `json:"superseded"`
		SameClient      bool   `json:"sameClient"`
		Takeover        bool   `json:"takeover"`
		ReplayTruncated bool   `json:"replayTruncated"`
	}

	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    triggerFromSource(owner.Source),
		Actor:      owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   decision.containerID,
		NodeID:     decision.nodeID,
		Action:     "terminal.attach",
		PrevState: marshalDetails(attachDetails{
			SessionID:       sess.id,
			AgentID:         decision.agentID,
			Superseded:      decision.superseded,
			SameClient:      decision.sameClient,
			Takeover:        decision.takeover,
			ReplayTruncated: decision.replayTruncated,
		}),
		Result:    audit.ResultSuccess,
		StartedAt: now,
		EndedAt:   now,
	}

	return mgr.recordSync(ctx, evt)
}
