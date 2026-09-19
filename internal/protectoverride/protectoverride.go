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

// Package protectoverride records the audit event a manual removal must produce when it overrides
// runhold.prune.protect.
//
// labels.md is explicit that the label is not an absolute block: an admin may override it for a
// manual action, and "the override produces a prune.protect_override audit event". The event is the
// whole point of allowing the override at all — without it, the label's only observable effect is
// that it can be ignored silently, which is indistinguishable from not honoring it.
//
// Scheduled work never overrides. Nothing here is reachable from the scheduler: it is called from
// admin-gated HTTP handlers, on a request that carried an explicit override.
package protectoverride

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
)

const (
	// Action is the audited action name, shared with the maintenance runner's prune override so
	// one audit filter finds every override however it was triggered.
	Action = "prune.protect_override"

	headerOverride = "X-Runhold-Override"
	queryOverride  = "override"
	overrideTrue   = "true"
)

// Requested reports whether a request asks to override the protect label.
//
// Two spellings because both already exist in the product: the header is what the console sends,
// the query parameter is what the maintenance job trigger has always accepted. Neither grants
// anything on its own — every caller of this is behind the admin-only route group.
func Requested(req *http.Request) bool {
	return req.Header.Get(headerOverride) == overrideTrue ||
		req.URL.Query().Get(queryOverride) == overrideTrue
}

// Target identifies what the override applies to.
type Target struct {
	Type audit.TargetType
	ID   string
	Name string
	// NodeID is the node the resource lives on, where that is meaningful.
	NodeID string
}

// ErrNoAuditor reports a caller that would drop a protect label with nowhere to record it.
var ErrNoAuditor = errors.New("no auditor configured to record the protect override")

// Record appends the prune.protect_override event, and fails closed.
//
// Called immediately before the action it authorizes and never earlier: a removal refused by a
// later gate did not override anything, and a success-marked override event for a removal that
// never happened is worse than none — it is the answer an operator gets when they ask whether a
// protected resource was ever removed under override.
//
// An error here means the removal must not proceed. This milestone already settled that trade for
// the action lifecycle ("an unrecordable mutation must not happen"), and it applies with more
// force here: the whole reason overriding the label is permitted at all is that the override
// leaves a record. Without the record, honoring the label and quietly ignoring it are the same
// thing.
//
// The context must be the operation's, not the request's: the removal that follows survives a
// client disconnect, so its authorization must too.
func Record(ctx context.Context, auditor audit.Auditor, target Target) error {
	if auditor == nil {
		return ErrNoAuditor
	}

	ident, _ := identity.FromContext(ctx)
	now := time.Now().UTC()

	err := auditor.Record(ctx, &audit.Event{
		Trigger:    opctx.TriggerFromSource(ident.Source),
		Actor:      ident.Actor,
		TargetType: target.Type,
		TargetID:   target.ID,
		TargetName: target.Name,
		NodeID:     target.NodeID,
		Action:     Action,
		Result:     audit.ResultSuccess,
		Outcome: &audit.Outcome{
			Kind: audit.KindReason,
			Reason: &audit.ReasonOutcome{
				Phase:  audit.PhaseCleared,
				Reason: audit.ReasonProtectOverridden,
			},
		},
		StartedAt: now,
		EndedAt:   now,
	})
	if err != nil {
		logger.L().Error("record prune protect override audit",
			slog.String("target_type", string(target.Type)),
			slog.String("target_id", target.ID),
			slog.String("err", err.Error()))

		return fmt.Errorf("record protect override: %w", err)
	}

	return nil
}
