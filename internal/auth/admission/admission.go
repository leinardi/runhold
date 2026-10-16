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

// Package admission is the contract between a credential check and the throttle in front of it. A
// check asks for admission before any comparison it would pay for, then says how the comparison
// went: a success gives the reservation back, a failure keeps it spent and is logged.
package admission

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
)

// Reason says why an authentication did not succeed. It is the only detail a failure log carries
// about the credential: never the username, the password or the token.
type Reason string

// The reasons a failure is logged with.
const (
	// ReasonBadPassword is a Basic credential whose password did not match.
	ReasonBadPassword Reason = "bad_password"
	// ReasonUnknownToken is a bearer token that matched no configured token.
	ReasonUnknownToken Reason = "unknown_token"
	// ReasonThrottled is a request refused because its client spent its failure budget.
	ReasonThrottled Reason = "throttled"
	// ReasonBusy is a request refused because the process-wide comparison bound was full.
	ReasonBusy Reason = "busy"
)

// Cost says what the comparison an attempt admits costs the process.
type Cost int

const (
	// Expensive is a comparison that burns CPU on purpose (bcrypt): it takes a slot in the
	// process-wide bound on concurrent comparisons as well as its client's reservation.
	Expensive Cost = iota
	// Cheap is a constant-time byte comparison: only its client's reservation is taken.
	Cheap
)

// Gate admits credential comparisons. Admit returns either an Attempt, which the caller must end
// with exactly one of Succeeded or Failed, or a Refusal, in which case nothing may be compared.
type Gate interface {
	Admit(req *http.Request, mode string, cost Cost) (*Attempt, *Refusal)
	// Client is the key the gate counts req under, for a check that remembers which clients
	// proved a credential.
	Client(req *http.Request) string
}

// Attempt is one admitted comparison. It ends once: whichever of Succeeded or Failed comes first
// counts, and anything after it does nothing.
type Attempt struct {
	succeeded func()
	failed    func(reason Reason)
	once      sync.Once
}

// NewAttempt returns an Attempt that calls succeeded or failed when it ends.
func NewAttempt(succeeded func(), failed func(reason Reason)) *Attempt {
	return &Attempt{succeeded: succeeded, failed: failed}
}

// Succeeded gives the reservation back: a client that authenticates was never guessing.
func (att *Attempt) Succeeded() {
	att.once.Do(att.succeeded)
}

// Failed keeps the reservation spent and records the failure.
func (att *Attempt) Failed(reason Reason) {
	att.once.Do(func() { att.failed(reason) })
}

// Refusal is why a request was not admitted, and how long the client should wait.
type Refusal struct {
	Reason     Reason
	RetryAfter time.Duration
}

// WriteRefusal answers a refused request with 429 rate_limited and a Retry-After in whole seconds,
// at least one. The body says nothing about the credential, which was never looked at.
func WriteRefusal(resp http.ResponseWriter, refusal *Refusal) {
	seconds := max(1, int(math.Ceil(refusal.RetryAfter.Seconds())))

	resp.Header().Set("Retry-After", strconv.Itoa(seconds))
	apierr.WriteError(resp, http.StatusTooManyRequests, "rate_limited",
		"too many authentication attempts; retry later")
}

// ClosedGate admits nothing. A check built without a gate uses it, so a construction path that
// forgot the throttle refuses every comparison instead of running them unthrottled.
type ClosedGate struct{}

// Admit implements Gate: every request is refused as busy.
func (ClosedGate) Admit(*http.Request, string, Cost) (*Attempt, *Refusal) {
	return nil, &Refusal{Reason: ReasonBusy, RetryAfter: time.Second}
}

// Client implements Gate.
func (ClosedGate) Client(*http.Request) string { return "" }
