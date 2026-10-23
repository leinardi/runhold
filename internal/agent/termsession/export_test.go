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

package termsession

import "time"

// SessionMarkerEnv is the variable every session exec carries, for tests that check it.
const SessionMarkerEnv = sessionMarkerEnv

// Timing is the waits a test may shorten, so a teardown it drives through every step still ends
// well inside the test's own wait.
type Timing struct {
	Teardown     time.Duration
	FinalInspect time.Duration
	EOTGrace     time.Duration
	HangupGrace  time.Duration
	ExitSettle   time.Duration
	Poll         time.Duration
}

// NewWithTiming is New with the given waits.
func NewWithTiming(runner execRunner, waits Timing) *Manager {
	return newWithTiming(runner, timing{
		teardown:     waits.Teardown,
		finalInspect: waits.FinalInspect,
		eotGrace:     waits.EOTGrace,
		hangupGrace:  waits.HangupGrace,
		exitSettle:   waits.ExitSettle,
		poll:         waits.Poll,
		negotiate:    defaultTiming.negotiate,
	})
}

// Has reports whether the manager still tracks sessionID: its goroutine has not finished.
func (mgr *Manager) Has(sessionID string) bool {
	return mgr.getSession(sessionID) != nil
}
