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

package terminal

import "time"

// SetEndingTimeoutForTest shortens the wait for the agent's terminal.end, for a test of an end
// the agent never answers. Call it before the first session starts.
func (mgr *Manager) SetEndingTimeoutForTest(timeout time.Duration) {
	mgr.endingTimeout = timeout
}

// EndingTimeoutForTest is the shipped wait for the agent's terminal.end.
const EndingTimeoutForTest = endingTimeout

// IsClosingForTest reports whether Close has begun, so a test can order an action after that
// moment instead of sleeping and hoping it has passed.
func (mgr *Manager) IsClosingForTest() bool {
	return mgr.isClosing()
}
