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

package dispatcher_test

import (
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/dispatcher"
)

// TestComposeRefreshDeadlinesAreOrdered asserts the whole ladder in one place, across the two
// packages that own its halves.
//
// The ordering is the architecture. The dispatcher sends no cancellation — it stops waiting — so a
// controller deadline that fired before the agent's own would record a timeout while `compose up`
// was still pulling and recreating: a failure reported over a mutation in flight, which is the
// worst outcome this operation has. Each package asserts its own rungs at compile time; this is the
// rung neither can see on its own.
func TestComposeRefreshDeadlinesAreOrdered(t *testing.T) {
	t.Parallel()

	// The agent's inner budget must cover the command, the kill escalation and the wait that
	// follows, or the agent would give up on work it was about to be able to describe.
	inner := composecli.CLIBudget + composecli.TerminateGrace +
		composecli.ReapWait + composecli.PostconditionWait

	type rung struct {
		name  string
		below time.Duration
		above time.Duration
	}

	// The rung underneath all the documented ones: the operation context the wait and the settle
	// both run on. The default backstop is five minutes, so an operation that took its budget from
	// that would stop waiting a third of the way into a cold pull, record a refresh that succeeded
	// as indeterminate, quarantine its target, and then fail to write even that — the settle would
	// run on the same expired context.
	operation := dispatcher.OperationBudgetFor(dispatcher.ComposeRefreshTimeout)

	rungs := []rung{
		{
			name:  "the agent's budget covers the command and the postcondition wait",
			below: inner,
			above: composecli.AgentBudget,
		},
		{
			// So the agent — which can look at the node afterwards and say what happened — is what
			// decides the operation is over, not the controller, which cannot.
			name:  "the dispatcher waits longer than the agent takes",
			below: composecli.AgentBudget,
			above: dispatcher.ComposeRefreshTimeout,
		},
		{
			// So the sweep never settles an action that is still live.
			name:  "an intent outlives the dispatch it leases",
			below: dispatcher.ComposeRefreshTimeout,
			above: dispatcher.IntentExpiry,
		},
		{
			name:  "the operation outlives the wait it contains",
			below: dispatcher.ComposeRefreshTimeout,
			above: operation,
		},
		{
			// So an operation that does hit its own budget still settles itself rather than being
			// settled by the sweep.
			name:  "and is still settled before the sweep would settle it",
			below: operation,
			above: dispatcher.IntentExpiry,
		},
	}

	for _, rung := range rungs {
		if rung.below >= rung.above {
			t.Errorf("%s: %s is not below %s", rung.name, rung.below, rung.above)
		}
	}

	// The default action timeout is what this operation must not be squeezed under: a cold
	// multi-layer pull is minutes, and 30 seconds of it would be reported as a timeout every time.
	if dispatcher.ComposeRefreshTimeout <= time.Minute {
		t.Errorf("compose refresh timeout = %s, which is the default-timeout order of magnitude "+
			"this action exists above", dispatcher.ComposeRefreshTimeout)
	}
}
