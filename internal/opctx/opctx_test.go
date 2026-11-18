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

package opctx_test

import (
	"context"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/opctx"
)

func TestDetach_SurvivesCallerCancellation(t *testing.T) {
	t.Parallel()

	parent, cancelParent := context.WithCancel(context.Background())

	op := mustDetach(t, parent, 0)
	defer op.Cancel()

	cancelParent()

	err := op.Ctx.Err()
	if err != nil {
		t.Fatalf("operation context ended with the caller: %v", err)
	}
}

func TestDetach_CarriesIdentityAndRunID(t *testing.T) {
	t.Parallel()

	parent := identity.NewContext(context.Background(), identity.Identity{
		Actor:  "alice",
		Source: identity.SourceScheduler,
	})
	parent = audit.ContextWithRunID(parent, "run-42")

	op := mustDetach(t, parent, 0)
	defer op.Cancel()

	if op.Actor != "alice" {
		t.Errorf("Actor = %q, want alice", op.Actor)
	}

	if op.Trigger != audit.TriggerSchedule {
		t.Errorf("Trigger = %q, want %q", op.Trigger, audit.TriggerSchedule)
	}

	// The run ID is what links scheduled work to its run report, and it only exists on the
	// caller's context — losing it here would silently unlink every scheduled mutation.
	if op.RunID != "run-42" {
		t.Errorf("RunID = %q, want run-42", op.RunID)
	}

	if runID, ok := audit.RunIDFromContext(op.Ctx); !ok || runID != "run-42" {
		t.Errorf("run ID on detached context = %q (ok=%t), want run-42", runID, ok)
	}
}

// A handler detaches so its own post-dispatch writes are covered, and then the dispatcher detaches
// again on what it was handed. The second call must not start a fresh, longer budget: the
// operation belongs to the outer caller, deadline included.
func TestDetach_NestedReusesTheSameOperation(t *testing.T) {
	t.Parallel()

	outer := mustDetach(t, context.Background(), time.Minute)
	defer outer.Cancel()

	inner := mustDetach(t, outer.Ctx, time.Hour)

	outerDeadline, ok := outer.Ctx.Deadline()
	if !ok {
		t.Fatal("outer operation has no deadline")
	}

	innerDeadline, ok := inner.Ctx.Deadline()
	if !ok {
		t.Fatal("inner operation has no deadline")
	}

	if !innerDeadline.Equal(outerDeadline) {
		t.Errorf("inner deadline = %v, want the outer operation's %v", innerDeadline, outerDeadline)
	}

	// And ending the inner one must not end the operation the outer caller still owns.
	inner.Cancel()

	err := outer.Ctx.Err()
	if err != nil {
		t.Fatalf("outer operation ended when the nested caller finished: %v", err)
	}
}

func TestTriggerFromSource(t *testing.T) {
	t.Parallel()

	cases := map[string]audit.Trigger{
		"api_token":               audit.TriggerAPIToken,
		identity.SourceScheduler:  audit.TriggerSchedule,
		"local_admin":             audit.TriggerManual,
		"":                        audit.TriggerManual,
		"something-not-yet-known": audit.TriggerManual,
	}

	for source, want := range cases {
		if got := opctx.TriggerFromSource(source); got != want {
			t.Errorf("TriggerFromSource(%q) = %q, want %q", source, got, want)
		}
	}
}

// mustDetach is Detach for a context with no tracker, which cannot refuse.
func mustDetach(t *testing.T, parent context.Context, budget time.Duration) *opctx.Op {
	t.Helper()

	op, err := opctx.Detach(parent, budget)
	if err != nil {
		t.Fatalf("Detach: %v", err)
	}

	return op
}
