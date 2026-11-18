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

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/terminal"
)

// ShutdownGracePeriod is the drain budget: everything from the terminals to the auditor close
// runs inside it. The database close after it is local and outside it.
const ShutdownGracePeriod = 30 * time.Second

// terminalShutdownBudget is the terminal manager's share of the grace period: the budget it needs
// to wait out an agent's late terminal.end and still record it. Capping it keeps a stuck agent
// from consuming the whole grace period and leaving nothing for what follows.
const terminalShutdownBudget = terminal.CloseBudget

// shutdownReserve is what the HTTP shutdown always leaves for the steps after it: draining the
// agent sessions, waiting for the operations they wake, and closing the auditor. A hung HTTP
// shutdown is cut at grace minus this, so it can never use them up.
const shutdownReserve = 5 * time.Second

// ShutdownTarget is what RunShutdown needs from the server: a seam, so the order and the budgets
// can be tested on a fake, or on the real server with each step recorded.
type ShutdownTarget interface {
	StopTerminal(ctx context.Context)
	StopMaintenance(ctx context.Context)
	StopNotifications(ctx context.Context)
	Shutdown(ctx context.Context) error
	CloseAdmission()
	DrainAgentSessions(ctx context.Context) error
	WaitOperations(ctx context.Context) error
}

// ShutdownBudgets are the three durations RunShutdown runs on; tests shorten them.
type ShutdownBudgets struct {
	// Grace is the whole drain budget.
	Grace time.Duration
	// Terminal is the terminals' share of it.
	Terminal time.Duration
	// Reserve is what the HTTP shutdown always leaves for the steps after it.
	Reserve time.Duration
}

// DefaultShutdownBudgets are the production budgets.
var DefaultShutdownBudgets = ShutdownBudgets{
	Grace:    ShutdownGracePeriod,
	Terminal: terminalShutdownBudget,
	Reserve:  shutdownReserve,
}

// RunShutdown settles the controller before the database closes, running on budgets in this
// order:
//
//  1. the terminals, on their own sub-budget. Ending one means asking its agent over the agent
//     WebSocket, so it must run before the sessions are drained;
//  2. the maintenance scheduler and the notifier;
//  3. the HTTP shutdown, on a sub-context that ends budgets.Reserve before the drain deadline;
//  4. CloseAdmission, which does not wait. It comes before the drain, so a handler still running
//     after an HTTP shutdown timeout cannot start a new operation;
//  5. always, even after an HTTP shutdown error, the agent-session drain. Each session's teardown
//     finishes the actions still waiting on it as disconnected;
//  6. the wait for the operations the drain woke, so each settles its intent;
//  7. the auditor close, on what remains of the budget.
//
// Every error is kept, joined and logged. An operation still open at the deadline is named in its
// error; its intent stays for the startup intent sweep.
func RunShutdown(
	srv ShutdownTarget,
	closeAuditor func(context.Context) error,
	budgets ShutdownBudgets,
) error {
	log := logger.L()

	ctx, cancel := context.WithTimeout(context.Background(), budgets.Grace)
	defer cancel()

	terminalCtx, terminalCancel := context.WithTimeout(ctx, budgets.Terminal)
	srv.StopTerminal(terminalCtx)
	terminalCancel()

	srv.StopMaintenance(ctx)
	srv.StopNotifications(ctx)

	deadline, _ := ctx.Deadline()

	httpCtx, httpCancel := context.WithDeadline(ctx, deadline.Add(-budgets.Reserve))
	httpErr := srv.Shutdown(httpCtx)

	httpCancel()

	srv.CloseAdmission()

	errs := []error{}

	if httpErr != nil {
		errs = append(errs, fmt.Errorf("server shutdown: %w", httpErr))
	}

	errs = append(errs, srv.DrainAgentSessions(ctx), srv.WaitOperations(ctx))

	auditErr := closeAuditor(ctx)
	if auditErr != nil {
		errs = append(errs, fmt.Errorf("close auditor: %w", auditErr))
	}

	for _, err := range errs {
		if err != nil {
			log.Error("shutdown", slog.String("err", err.Error()))
		}
	}

	return errors.Join(errs...)
}
