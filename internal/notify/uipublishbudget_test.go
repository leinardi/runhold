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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestUIPublishBudget_ChargesOnlyWhatPublishingSpends is the property that makes the batch ceiling
// safe: only the time handed to spend() shortens it. A slow external channel calls nothing here, so
// its send cannot exhaust the toast budget and turn later releases in the payload into failed
// deliveries that never advance their watermark.
func TestUIPublishBudget_ChargesOnlyWhatPublishingSpends(t *testing.T) {
	t.Parallel()

	budget := newBatchUIPublishBudget()

	assert.Equal(t, uiPublishTimeout, budget.next(),
		"a fresh batch budget still caps one publish at the per-subscriber timeout")

	// Two publishes that returned almost immediately: a batch of a hundred of those must not run
	// the ceiling down.
	budget.spend(time.Millisecond)
	budget.spend(time.Millisecond)

	assert.Equal(t, uiPublishTimeout, budget.next())
	assert.Equal(t, uiPublishBatchDeadline-2*time.Millisecond, budget.remaining)
}

// TestUIPublishBudget_ShrinksToWhatIsLeft: the last publishes of a batch spent by wedged
// subscribers get the remainder, not a fresh timeout, so the payload as a whole stays bounded.
func TestUIPublishBudget_ShrinksToWhatIsLeft(t *testing.T) {
	t.Parallel()

	budget := newBatchUIPublishBudget()

	budget.spend(uiPublishBatchDeadline - uiPublishTimeout/2)

	assert.Equal(t, uiPublishTimeout/2, budget.next())
}

// TestUIPublishBudget_ExhaustedIsZeroNotNegative: a spent batch publishes with a zero timeout,
// which fails the toast rather than extending the stall — and never with a negative one, which
// context.WithTimeout would treat the same way but which would also make next() nonsense.
func TestUIPublishBudget_ExhaustedIsZeroNotNegative(t *testing.T) {
	t.Parallel()

	budget := newBatchUIPublishBudget()

	budget.spend(2 * uiPublishBatchDeadline)

	assert.Equal(t, time.Duration(0), budget.next())
	assert.Equal(t, time.Duration(0), budget.remaining)
}

// TestUIPublishBudget_SingleIsTheOldPerPublishTimeout: a notification that is not part of a batch
// behaves exactly as it did before batching existed.
func TestUIPublishBudget_SingleIsTheOldPerPublishTimeout(t *testing.T) {
	t.Parallel()

	assert.Equal(t, uiPublishTimeout, newSingleUIPublishBudget().next())
}
