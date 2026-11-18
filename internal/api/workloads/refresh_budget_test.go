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

package workloads

import (
	"context"
	"testing"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/opctx"
)

// TestComposeRefreshOperationBudget_IsARungOfItsOwn pins where this budget sits on the ladder the
// dispatcher documents.
//
// The settle headroom is spoken for -- classifying the outcome, appending the audit event, writing
// any quarantine -- so the history write needs time on top of it rather than whatever settle
// happens to leave. A refresh that ran the full fourteen minutes and then timed out is both the
// case that quarantines a target and the case whose history row nothing retries, so a budget that
// only reached the end of settle would lose that row exactly when it matters.
//
// The other end is the intent expiry: an operation that outlived it could still be running while
// the sweep settled it.
func TestComposeRefreshOperationBudget_IsARungOfItsOwn(t *testing.T) {
	t.Parallel()

	settleHeadroom := dispatcher.OperationBudgetFor(dispatcher.ComposeRefreshTimeout) -
		dispatcher.ComposeRefreshTimeout

	want := dispatcher.ComposeRefreshTimeout + settleHeadroom + historyWriteTimeout
	if composeRefreshOperationBudget != want {
		t.Errorf("budget = %v, want %v: the history write is on top of the settle headroom, "+
			"not carved out of it", composeRefreshOperationBudget, want)
	}

	if composeRefreshOperationBudget >= dispatcher.IntentExpiry {
		t.Errorf("budget %v reaches the intent expiry %v: the sweep could settle an action that "+
			"is still running", composeRefreshOperationBudget, dispatcher.IntentExpiry)
	}
}

// TestComposeRefreshOperation_SurvivesTheDispatchersOwnDetach: the handler owns the operation, and
// the dispatcher cannot end it.
//
// Begin detaches again from whatever context it is handed. Against an already-detached one that
// reuses the existing operation and returns a no-op Cancel, which is what lets the history write
// run after Wait has returned. This reproduces that exact nesting, because if it ever stopped
// holding, the symptom would be a silently lost history row rather than a failure.
func TestComposeRefreshOperation_SurvivesTheDispatchersOwnDetach(t *testing.T) {
	t.Parallel()

	operation, detachErr := opctx.Detach(context.Background(), composeRefreshOperationBudget)
	if detachErr != nil {
		t.Fatalf("Detach: %v", detachErr)
	}

	defer operation.Cancel()

	deadline, ok := operation.Ctx.Deadline()
	if !ok {
		t.Fatal("the operation has no deadline: its budget was never applied")
	}

	// Exactly what Begin does with the context this handler hands it.
	nested, nestedErr := opctx.Detach(
		operation.Ctx,
		dispatcher.OperationBudgetFor(dispatcher.ComposeRefreshTimeout),
	)
	if nestedErr != nil {
		t.Fatalf("nested Detach: %v", nestedErr)
	}

	nested.Cancel()

	err := operation.Ctx.Err()
	if err != nil {
		t.Errorf("the dispatcher ended the handler's operation (%v): the history write would run "+
			"on a canceled context", err)
	}

	nestedDeadline, ok := nested.Ctx.Deadline()
	if !ok || !nestedDeadline.Equal(deadline) {
		t.Errorf("nested deadline = %v (set: %t), want the outer %v: a second, shorter budget "+
			"would cut the operation short of its history write", nestedDeadline, ok, deadline)
	}
}
