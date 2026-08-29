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

// Package consumerview is the JSON shape the networks, volumes, configs and secrets handlers all
// share for the v0.6 consumer-inventory answer.
//
// It exists so the four handlers cannot drift: the block is identical across them, and four
// hand-copied versions would eventually disagree about a field name or, worse, about what an empty
// list means. Each handler embeds Fields in its own `<thing>JSON` struct, so the fields flatten
// into the same response object the resource already returned.
package consumerview

import (
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/removal"
)

// Consumer mirrors the OpenAPI ResourceConsumer schema.
type Consumer struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Fields carries the two independent answers a resource now reports, plus their reasons.
//
// safeToRemove and removalEligible are deliberately separate. The first is about whether anything
// is using the resource; the second about whether Runhold supports removing that kind of resource
// at all. An unused plugin-driver volume is `safe` and not eligible, and collapsing them into one
// enum would have to lie about one or the other.
type Fields struct {
	// UsedBy is never null in JSON — an empty list means "nothing is using this", which is a real
	// answer a client acts on, while null would read as "no information". Populated even when
	// SafeToRemove is unknown, where it is the best available context rather than a verdict.
	UsedBy []Consumer `json:"usedBy"`

	SafeToRemove string `json:"safeToRemove"`
	// UnknownReason is non-nil only when SafeToRemove is "unknown".
	UnknownReason *string `json:"unknownReason"`

	RemovalEligible bool `json:"removalEligible"`
	// RemovalBlockedReason is non-nil only when RemovalEligible is false.
	RemovalBlockedReason *string `json:"removalBlockedReason"`
}

// From maps a consumer verdict and a removal verdict onto the shared response fields.
func From(verdict consumers.Verdict, rem removal.Verdict) Fields {
	fields := Fields{
		UsedBy:          make([]Consumer, 0, len(verdict.UsedBy)),
		SafeToRemove:    string(verdict.SafeToRemove),
		RemovalEligible: rem.Eligible,
	}

	for _, consumer := range verdict.UsedBy {
		fields.UsedBy = append(fields.UsedBy, Consumer{
			Type: string(consumer.Type),
			ID:   consumer.ID,
			Name: consumer.Name,
		})
	}

	if verdict.UnknownReason != "" {
		reason := verdict.UnknownReason
		fields.UnknownReason = &reason
	}

	if rem.BlockedReason != "" {
		reason := rem.BlockedReason
		fields.RemovalBlockedReason = &reason
	}

	return fields
}

// Missing is the answer for a resource the projection did not return a verdict for.
//
// That should not happen — the projection covers every row it read — but it can if a resource was
// created between the projection's read transaction and the handler's own listing. Reporting
// `unknown` is the only honest response, and it is the fail-closed one: never `safe` on the basis
// of an answer that was never computed.
func Missing(rem removal.Verdict) Fields {
	return From(MissingVerdict(), rem)
}

// MissingVerdict is Missing's underlying consumer verdict, for the one caller that needs to build a
// richer answer around it: volumes wrap it in a consumers.VolumeVerdict so the reclaim fields come
// along. Exported so that wording lives here rather than being restated at the call site, which is
// exactly the drift this package exists to prevent.
func MissingVerdict() consumers.Verdict {
	return consumers.Verdict{
		SafeToRemove:  consumers.SafetyUnknown,
		UnknownReason: "no consumer information has been computed for this resource yet",
	}
}
