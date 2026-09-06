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

package dispatcher

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The budget expiring and the caller going away can both be true when the wait wakes up, and the
// select that saw them cannot say which came first. What this pins is that the answer does not
// depend on which case that select happened to pick: an expired budget decides the outcome, and a
// cancellation only decides it while the agent still had time left.
func TestUnansweredErr(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		budgetExpired bool
		ctxErr        error
		wantIs        error
		wantWrapped   error
		wantNotIs     error
	}{
		{
			name:          "budget expired and caller canceled",
			budgetExpired: true,
			ctxErr:        context.Canceled,
			wantIs:        ErrAgentTimeout,
			wantNotIs:     ErrDispatchCanceled,
		},
		{
			name:          "budget expired and caller deadline passed",
			budgetExpired: true,
			ctxErr:        context.DeadlineExceeded,
			wantIs:        ErrAgentTimeout,
			wantNotIs:     ErrDispatchCanceled,
		},
		{
			name:        "caller canceled with budget left",
			ctxErr:      context.Canceled,
			wantIs:      ErrDispatchCanceled,
			wantWrapped: context.Canceled,
			wantNotIs:   ErrAgentTimeout,
		},
		{
			name:        "caller deadline passed with budget left",
			ctxErr:      context.DeadlineExceeded,
			wantIs:      ErrDispatchCanceled,
			wantWrapped: context.DeadlineExceeded,
			wantNotIs:   ErrAgentTimeout,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := unansweredErr(tc.budgetExpired, tc.ctxErr)

			if !errors.Is(err, tc.wantIs) {
				t.Errorf("error: got %v, want %v", err, tc.wantIs)
			}

			if errors.Is(err, tc.wantNotIs) {
				t.Errorf("error: got %v, want it not to report %v", err, tc.wantNotIs)
			}

			if tc.wantWrapped != nil && !errors.Is(err, tc.wantWrapped) {
				t.Errorf("error: got %v, want it to wrap %v", err, tc.wantWrapped)
			}
		})
	}
}

func TestTimerFired(t *testing.T) {
	t.Parallel()

	running := time.NewTimer(time.Hour)
	defer running.Stop()

	if timerFired(running) {
		t.Error("a timer with an hour to run reported as fired")
	}

	// Left unread on purpose: timerFired is what the exchange asks instead of waiting, so it has to
	// see an expiry nobody has consumed yet.
	expired := time.NewTimer(time.Millisecond)
	defer expired.Stop()

	time.Sleep(50 * time.Millisecond)

	if !timerFired(expired) {
		t.Error("an expired timer reported as still running")
	}
}
