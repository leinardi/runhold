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

import (
	"time"

	"github.com/leinardi/runhold/internal/config"
)

// sessionTimers owns every timer the actor selects on. Keeping them together is what lets the
// actor's select read as a list of events rather than a list of nil checks.
type sessionTimers struct {
	maxIdle     time.Duration
	maxLifetime time.Duration
	startupFor  time.Duration
	endingFor   time.Duration

	startupT  *time.Timer
	lifetimeT *time.Timer
	idleT     *time.Timer
	endingT   *time.Timer
	forcedT   *time.Timer
	graceT    *time.Timer
	graceAtt  *attachment
}

//nolint:gocritic // hugeParam: by-value config is the wiring convention, see terminal.New
func newSessionTimers(
	cfg config.TerminalConfig,
	startupFor, endingFor time.Duration,
) *sessionTimers {
	return &sessionTimers{
		maxIdle:     cfg.MaxIdle,
		maxLifetime: cfg.MaxSessionLifetime,
		startupFor:  startupFor,
		endingFor:   endingFor,
	}
}

func (timers *sessionTimers) startStartup() {
	timers.startupT = time.NewTimer(timers.startupFor)
}

func (timers *sessionTimers) stopStartup() {
	if timers.startupT != nil {
		timers.startupT.Stop()
		timers.startupT = nil
	}
}

func (timers *sessionTimers) startLifetime() {
	if timers.maxLifetime > 0 {
		timers.lifetimeT = time.NewTimer(timers.maxLifetime)
	}
}

func (timers *sessionTimers) resetIdle() {
	timers.resetIdleTo(timers.maxIdle)
}

func (timers *sessionTimers) resetIdleTo(after time.Duration) {
	if timers.maxIdle <= 0 {
		return
	}

	if timers.idleT == nil {
		timers.idleT = time.NewTimer(after)

		return
	}

	timers.idleT.Stop()
	timers.idleT.Reset(after)
}

func (timers *sessionTimers) stopIdle() {
	if timers.idleT != nil {
		timers.idleT.Stop()
		timers.idleT = nil
	}
}

func (timers *sessionTimers) startEnding() {
	timers.endingT = time.NewTimer(timers.endingFor)
}

func (timers *sessionTimers) stopEnding() {
	if timers.endingT != nil {
		timers.endingT.Stop()
		timers.endingT = nil
	}
}

// startForcedWait bounds how long the actor waits for an aborted writer to return before it
// records the end anyway.
func (timers *sessionTimers) startForcedWait() {
	timers.forcedT = time.NewTimer(forcedCloseWait)
}

// startGrace remembers which attachment the grace applies to. By the time it fires, the session's
// current attachment is usually the replacement — aborting that one would close the socket of the
// client that just successfully took over.
//
// Only one grace is tracked at a time. A second retirement inside the window closes the first
// attachment's Abort immediately rather than forgetting it: cutting a best-effort grace short
// costs a nicer farewell message, while dropping it would leave a writer without its backstop.
func (timers *sessionTimers) startGrace(att *attachment) {
	if timers.graceAtt != nil && timers.graceAtt != att {
		timers.graceAtt.abortNow()
	}

	timers.stopGrace()

	timers.graceAtt = att
	timers.graceT = time.NewTimer(abortGrace)
}

func (timers *sessionTimers) stopGrace() {
	if timers.graceT != nil {
		timers.graceT.Stop()
		timers.graceT = nil
	}

	timers.graceAtt = nil
}

func (timers *sessionTimers) startup() <-chan time.Time  { return timerChan(timers.startupT) }
func (timers *sessionTimers) lifetime() <-chan time.Time { return timerChan(timers.lifetimeT) }
func (timers *sessionTimers) idle() <-chan time.Time     { return timerChan(timers.idleT) }
func (timers *sessionTimers) ending() <-chan time.Time   { return timerChan(timers.endingT) }
func (timers *sessionTimers) forcedWait() <-chan time.Time {
	return timerChan(timers.forcedT)
}
func (timers *sessionTimers) grace() <-chan time.Time { return timerChan(timers.graceT) }

// timerChan returns nil for an unset timer, which a select case treats as never ready.
func timerChan(timer *time.Timer) <-chan time.Time {
	if timer == nil {
		return nil
	}

	return timer.C
}

func (timers *sessionTimers) stop() {
	timers.stopStartup()
	timers.stopIdle()
	timers.stopGrace()

	if timers.lifetimeT != nil {
		timers.lifetimeT.Stop()
	}

	timers.stopEnding()

	if timers.forcedT != nil {
		timers.forcedT.Stop()
	}
}
