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

package notify

import (
	"context"
	"errors"
	"time"
)

// Dispatch outcomes recorded for each external delivery attempt.
const (
	dispatchOutcomeSuccess = "success"
	dispatchOutcomeFailure = "failure"
)

// DispatchRecord is one external notification delivery attempt, handed to a DispatchRecorder so
// dispatched notifications become observable after the fact (roadmap §16.5). It carries only the
// already-sanitized Notification fields — never secret values, credentials, terminal or raw log
// content, which a Notification never holds in the first place (notifications.md "Security").
type DispatchRecord struct {
	Event      EventName
	Severity   Severity
	TargetType string
	TargetID   string
	Channel    string
	Outcome    string // dispatchOutcomeSuccess / dispatchOutcomeFailure
	ErrorClass string // bounded delivery-failure class; empty on success
	Summary    string
	At         time.Time
}

// DispatchRecorder persists a DispatchRecord. It is deliberately narrow so the Notifier stays
// DB-free: the controller wires an adapter over internal/db. Recording is best-effort — a
// failure here must never block the notification or the runtime operation that triggered it.
type DispatchRecorder interface {
	RecordDispatch(ctx context.Context, rec *DispatchRecord) error
}

// classifyDeliveryError maps a channel Send error onto a small, bounded set of error classes so
// the persisted history has a groupable failure reason without unbounded-cardinality free text.
func classifyDeliveryError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	case errors.Is(err, errChannelNonSuccess):
		return "rejected"
	default:
		return "error"
	}
}
