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

// Package opctx builds the operation-owned context a mutating action runs under, once it has been
// handed to the agent.
//
// The problem it solves: every mutating action used to derive its wait, its audit write, and its
// history write from the *HTTP request* context. A browser disconnect therefore canceled the wait,
// unregistered the result waiter, and silently dropped the audit write — while the agent carried on
// mutating. That breaks AGENTS.md's "every mutating action must produce an audit event", and it
// affected every mutating action in the product, not only the ones v0.6 adds.
//
// Detachment is not just the dispatcher's concern: maintenance/refresh.go writes its image-update
// history on the *caller's* context after the dispatcher returns, so a disconnect would still lose
// that even with the dispatcher alone fixed. The operation context is therefore created above the
// dispatcher and owns the whole sequence — dispatch, audit, history, metrics, and event
// publication.
//
// What it carries forward is exactly the identity a request context supplied: the actor, the
// trigger, and the maintenance run ID. Those are captured *before* detaching, because after
// detachment the request's values are gone and the run↔audit linking v0.4a depends on would be
// silently lost.
package opctx

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
)

// DefaultBudget bounds an operation that has detached from its caller.
//
// It is not a deadline for the agent's work — the dispatcher's own action timeout is — but a
// backstop so a detached goroutine cannot outlive any plausible operation. It sits well inside the
// intent expiry the sweep uses, so an operation that hits this budget still settles itself rather
// than being settled by the sweep.
const DefaultBudget = 5 * time.Minute

// Op carries the identity of a detached operation alongside the context it runs under.
type Op struct {
	// Ctx is the operation-owned context: not canceled when the caller goes away.
	Ctx context.Context //nolint:containedctx // the whole point of this type is to carry it
	// Cancel releases Ctx. Callers must always call it, normally with defer.
	Cancel context.CancelFunc

	// Actor and Trigger are the audited identity, captured before detachment.
	Actor   string
	Trigger audit.Trigger
	// RunID links this operation to the maintenance run that started it, empty for manual work.
	RunID string

	// root is the operation a nested Detach reused, nil on the operation that owns the
	// registration. Labels always land on the owner, which is what the tracker lists.
	root *Op

	labelMu      sync.Mutex
	operationIDs []string
}

// Label records an operation ID this operation settles, so a shutdown that times out can name it.
// A nested operation labels the one it reused.
func (op *Op) Label(operationID string) {
	owner := op
	if op.root != nil {
		owner = op.root
	}

	owner.labelMu.Lock()
	defer owner.labelMu.Unlock()

	owner.operationIDs = append(owner.operationIDs, operationID)
}

func (op *Op) label() string {
	op.labelMu.Lock()
	defer op.labelMu.Unlock()

	if len(op.operationIDs) == 0 {
		return "unlabeled"
	}

	label := op.operationIDs[0]

	var labelSb102 strings.Builder
	for _, id := range op.operationIDs[1:] {
		labelSb102.WriteString("+" + id)
	}

	label += labelSb102.String()

	return label
}

// opKey marks a context as already operation-owned.
type opKey struct{}

// From reports the operation a context already belongs to, if any.
func From(ctx context.Context) (*Op, bool) {
	op, ok := ctx.Value(opKey{}).(*Op)

	return op, ok
}

// Detach builds an operation context from a request (or scheduler) context.
//
// The returned context deliberately does NOT inherit cancellation from parent: once the action has
// been handed to the agent, the caller going away says nothing about whether the mutation is still
// running, and canceling here would abandon the audit write for work that is still happening. It
// does inherit the audited identity, which is the part that would otherwise be lost.
//
// Detaching an already-detached context does not detach again: callers above the dispatcher (an API
// handler, the maintenance runner) create the operation so that history and event writes are covered
// too, and the dispatcher then calls Detach on what it is handed. Re-detaching there would drop the
// outer budget and start a second, longer one — so the existing operation is reused instead, and its
// Cancel is a no-op because the operation is not this caller's to end.
//
// When parent carries a Tracker (WithTracker), the operation is registered with it before
// anything is detached, and Cancel releases it exactly once. Once the tracker has closed admission,
// Detach returns ErrShuttingDown and starts nothing; every caller detaches before it records an
// intent, so a refusal leaves no intent behind. A nested Detach neither registers nor releases: its
// parent already holds the slot, so it succeeds even after admission has closed.
//
// budget of 0 uses DefaultBudget.
func Detach(parent context.Context, budget time.Duration) (*Op, error) {
	if existing, ok := From(parent); ok {
		root := existing
		if existing.root != nil {
			root = existing.root
		}

		return &Op{
			Ctx:     parent,
			Cancel:  func() {},
			Actor:   existing.Actor,
			Trigger: existing.Trigger,
			RunID:   existing.RunID,
			root:    root,
		}, nil
	}

	if budget <= 0 {
		budget = DefaultBudget
	}

	ident, _ := identity.FromContext(parent)
	runID, _ := audit.RunIDFromContext(parent)

	// context.WithoutCancel keeps parent's values — the identity and run ID below are re-attached
	// explicitly anyway, but any other value a caller layered on stays reachable too — while
	// dropping its cancellation and deadline, which is the whole point.
	detached := context.WithoutCancel(parent)
	detached = audit.ContextWithRunID(detached, runID)
	detached = identity.NewContext(detached, ident)

	// which every call site defers.
	ctx, cancel := context.WithTimeout(detached, budget)

	operation := &Op{
		Actor:   ident.Actor,
		Trigger: TriggerFromSource(ident.Source),
		RunID:   runID,
	}
	operation.Ctx = context.WithValue(ctx, opKey{}, operation)

	tracker := trackerFrom(parent)
	if tracker == nil {
		operation.Cancel = cancel

		return operation, nil
	}

	err := tracker.admit(operation)
	if err != nil {
		cancel()

		return nil, err
	}

	var once sync.Once

	operation.Cancel = func() {
		once.Do(func() {
			cancel()
			tracker.release(operation)
		})
	}

	return operation, nil
}

// TriggerFromSource maps an auth source onto the audited trigger vocabulary.
func TriggerFromSource(source string) audit.Trigger {
	switch source {
	case "api_token":
		return audit.TriggerAPIToken
	case identity.SourceScheduler:
		return audit.TriggerSchedule
	default:
		return audit.TriggerManual
	}
}
