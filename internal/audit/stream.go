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

package audit

import (
	"time"

	"github.com/leinardi/runhold/internal/redact"
)

// StreamEvent is the non-secret projection of an audit Event published on the event bus and
// marshaled verbatim onto every browser's WebSocket by internal/api/stream.
//
// It exists because Event itself must never be published: Event carries PrevState, which holds the
// before-state of the target and, for terminal.*, the command a person asked to run — auditable
// intent that belongs in the record but not in an export (security.md §5.7). PrevState is therefore
// absent from this struct by construction rather than blanked at publish time, so a future field
// cannot reintroduce it by accident. The field set is otherwise the one sinkPayload already
// documents itself as.
type StreamEvent struct {
	OperationID  string    `json:"operationId"`
	RunID        string    `json:"runId,omitempty"`
	Trigger      string    `json:"trigger"`
	Actor        string    `json:"actor"`
	TargetType   string    `json:"targetType"`
	TargetID     string    `json:"targetId"`
	TargetName   string    `json:"targetName,omitempty"`
	NodeID       string    `json:"nodeId,omitempty"`
	Action       string    `json:"action"`
	Result       string    `json:"result"`
	ErrorDetails string    `json:"errorDetails,omitempty"`
	Outcome      *Outcome  `json:"outcome,omitempty"`
	StartedAt    time.Time `json:"startedAt"`
	EndedAt      time.Time `json:"endedAt,omitzero"`
}

// NewStreamEvent projects evt for the browser event stream. ErrorDetails is redacted here because
// the publisher holds the in-memory Event, not the stored row, so the insert-site redaction never
// ran on this copy.
func NewStreamEvent(evt *Event) StreamEvent {
	return StreamEvent{
		OperationID:  evt.OperationID,
		RunID:        evt.RunID,
		Trigger:      string(evt.Trigger),
		Actor:        evt.Actor,
		TargetType:   string(evt.TargetType),
		TargetID:     evt.TargetID,
		TargetName:   evt.TargetName,
		NodeID:       evt.NodeID,
		Action:       evt.Action,
		Result:       string(evt.Result),
		ErrorDetails: redact.Credentials(evt.ErrorDetails),
		// Validated here for the same reason ErrorDetails is redacted here: the publisher holds the
		// in-memory Event, which nothing has checked. An invalid outcome is dropped.
		//
		// It is carried for terminal.* too, unlike on the sink path: it holds a custom-command flag
		// and never the command itself, and the console renders every Activity row from it.
		Outcome:   validOutcomeOrNil(evt.Outcome),
		StartedAt: evt.StartedAt,
		EndedAt:   evt.EndedAt,
	}
}
