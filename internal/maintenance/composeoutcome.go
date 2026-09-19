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

package maintenance

import (
	"errors"
	"fmt"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// ErrUnreadableRefresh reports a Compose refresh answer this build cannot name: a determination
// outside composecli's vocabulary. The dispatcher turns it into a malformed-payload record, which
// is the honest one — an answer nobody can read says nothing about whether the refresh landed.
var ErrUnreadableRefresh = errors.New("compose refresh result cannot be read")

// ComposeOutcomeOf builds the audited outcome of a Compose digest refresh from the agent's own
// answer. It is the dispatcher.Options.OutcomeFn every Compose refresh supplies.
//
// It lives here rather than beside composecli.TerminalStateOfResult, which is where the plan put
// it, for one measured reason: internal/audit reaches internal/db and therefore SQLite, and
// composecli is linked into the agent. Importing audit from it takes the agent binary from 9.4 MB
// to 19.5 MB to carry a persistence layer the agent never uses. The verdict still comes from
// composecli's single terminal table through TerminalStateOfResult below, so the phrase cannot
// disagree with the result it is recorded beside; only the translation into the audit vocabulary
// is here.
//
// wire.ComposeRefreshResult.Detail is never copied: it is prose the agent assembled, and this
// column carries none.
func ComposeOutcomeOf(result *wire.ActionResultPayload) (*audit.Outcome, error) {
	if result == nil || result.ComposeRefresh == nil {
		// Nothing to build from. The dispatcher falls through to what the answer itself says.
		return nil, nil //nolint:nilnil // no outcome and no error: there is no payload to read
	}

	refresh := result.ComposeRefresh

	state, known := composecli.TerminalStateOfResult(refresh)
	if !known {
		return nil, fmt.Errorf("%w: determination %q", ErrUnreadableRefresh, refresh.Determination)
	}

	switch state.Audit {
	case composecli.AuditIndeterminate:
		// Nothing is known: the postcondition could not be established, the command was killed, or
		// something changed that this operation never asked for. The dispatcher records an
		// indeterminate result, and an outcome beside it would be claiming what that result exists
		// to say is unknown.
		return nil, nil //nolint:nilnil // no outcome and no error: nothing is known, honestly

	case composecli.AuditFailure:
		// Includes "unchanged after a non-zero exit", which the terminal table alone reclassifies
		// as a failure. Falling through leaves the dispatcher to record the agent's own error code
		// rather than a digest phrase that would contradict it.
		return refusalOutcome(refresh), nil

	case composecli.AuditSuccess, composecli.AuditPartial:
		return digestOutcome(refresh), nil

	default:
		return nil, fmt.Errorf("%w: audit result %q", ErrUnreadableRefresh, state.Audit)
	}
}

// refusalOutcome describes a refresh the preflight refused, and nothing else.
//
// A refusal is the one failure that carries more than an error code: the agent named which gate
// stopped it, in a closed vocabulary this package can render. Every other failure falls through to
// the error code the dispatcher already records. An outcome that does not validate — a refusal slug
// from a newer agent, say — falls through the same way rather than being stored as NULL.
func refusalOutcome(refresh *wire.ComposeRefreshResult) *audit.Outcome {
	if refresh.Refusal == "" {
		return nil
	}

	outcome := &audit.Outcome{
		Kind: audit.KindReason,
		Reason: &audit.ReasonOutcome{
			Phase:  audit.PhasePreflight,
			Reason: audit.ReasonSlug(refresh.Refusal),
		},
	}

	if !outcome.Valid() {
		return nil
	}

	return outcome
}

// digestOutcome describes a refresh that ran and was observed.
//
// The digest recorded is the one the agent saw afterwards, never the one the controller expected:
// `--pull always` can land something newer than the checked digest, and the record has to say what
// is running.
func digestOutcome(refresh *wire.ComposeRefreshResult) *audit.Outcome {
	change := audit.DigestUnknown

	switch composecli.Determination(refresh.Determination) {
	case composecli.DeterminationRefreshed:
		change = audit.DigestRefreshed
	case composecli.DeterminationUnchanged:
		change = audit.DigestUnchanged
	case composecli.DeterminationMixed:
		change = audit.DigestMixed
	case composecli.DeterminationUnevaluated,
		composecli.DeterminationUnauthorized,
		composecli.DeterminationUnknown,
		composecli.DeterminationRefused:
		// Not reachable: each of these resolves to indeterminate or failure above. Answered as
		// unknown rather than assumed away, so a future table change cannot make this silently
		// claim a refresh happened.
		change = audit.DigestUnknown
	}

	return audit.DigestRefresh(change, "", refresh.Digest, instanceCounts(refresh.Instances))
}

// instanceCounts is the per-instance tally a mixed outcome is rendered from, and nil when the
// agent reported no instances: zero of zero is not a fact worth a phrase.
func instanceCounts(instances []wire.ComposeInstanceResult) *audit.DigestInstances {
	if len(instances) == 0 {
		return nil
	}

	counts := &audit.DigestInstances{Total: int64(len(instances))}

	for idx := range instances {
		if instances[idx].Refreshed {
			counts.Refreshed++
		}

		if instances[idx].Settled {
			counts.Settled++
		}
	}

	return counts
}
