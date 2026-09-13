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

// Package audittest records audit events for tests that assert on what an action audited.
package audittest

import (
	"context"
	"sync"

	"github.com/leinardi/runhold/internal/audit"
)

// Recorder is an audit.Auditor, and a publisher of announced audit events (PublishAudit), that
// keeps every event it is handed. Safe for concurrent use.
//
// Each event is kept twice: as the pointer the caller passed, for tests that look at the event the
// code under test built (Pointers), and as a copy taken when it was recorded, for tests that want
// what was audited at that moment (Events).
type Recorder struct {
	// FailWith, when set, is returned by Record, which then keeps nothing -- an audit store that is
	// down. PublishAudit has no error to return and always keeps the event.
	FailWith error

	mu       sync.Mutex
	events   []audit.Event
	pointers []*audit.Event
}

// Record keeps evt, or returns FailWith when it is set.
func (rec *Recorder) Record(_ context.Context, evt *audit.Event) error {
	if rec.FailWith != nil {
		return rec.FailWith
	}

	rec.keep(evt)

	return nil
}

// PublishAudit keeps evt.
func (rec *Recorder) PublishAudit(evt *audit.Event) {
	rec.keep(evt)
}

// Events returns a copy of every event kept so far, as it was when it was kept.
func (rec *Recorder) Events() []audit.Event {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	return append([]audit.Event(nil), rec.events...)
}

// Pointers returns the events kept so far, as the pointers they were handed over as.
func (rec *Recorder) Pointers() []*audit.Event {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	return append([]*audit.Event(nil), rec.pointers...)
}

func (rec *Recorder) keep(evt *audit.Event) {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	rec.events = append(rec.events, *evt)
	rec.pointers = append(rec.pointers, evt)
}
