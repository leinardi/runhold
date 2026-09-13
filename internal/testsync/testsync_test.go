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

package testsync_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/testsync"
)

func TestWaitFor_ReturnsOnceTheConditionHolds(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	testsync.WaitFor(t, time.Second, "the third poll", func() bool {
		return calls.Add(1) >= 3
	})

	if calls.Load() != 3 {
		t.Errorf("polled %d times, want 3", calls.Load())
	}
}
