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

// Package scheduler drives configured maintenance jobs on their cron schedules, dispatching
// through the same execution engine (maintenance.Runner) manual API triggers use
// (maintenance.md §10.12).
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
)

// runner is the subset of *maintenance.Runner the scheduler depends on, narrowed for testability.
type runner interface {
	Run(
		ctx context.Context,
		jobName string,
		opts maintenance.RunOptions,
	) (maintenance.RunReport, error)
}

// Scheduler holds one cron entry per enabled job and triggers runs through runner. It never
// arbitrates overlap itself — maintenance.LockManager (inside Runner) is the single arbiter of
// both scheduled and manual runs, so a scheduled tick that loses the race is recorded as a
// skipped run rather than silently dropped or queued.
// jitterFunc returns a random duration in [0, maxDelay); overridable in tests for determinism.
type jitterFunc func(maxDelay time.Duration) time.Duration

type Scheduler struct {
	cron    *cron.Cron
	runner  runner
	entries map[string]cron.EntryID
	jitters map[string]time.Duration
	jitter  jitterFunc
	//nolint:containedctx // captured once at Start to seed each scheduled job closure's identity context
	baseCtx context.Context
}

// New returns a Scheduler that runs job closures in loc (maintenance.timezone) and dispatches
// them through rn. Panics inside a job closure are recovered and logged rather than crashing the
// controller.
func New(loc *time.Location, rn runner) *Scheduler {
	return &Scheduler{
		cron:    cron.New(cron.WithLocation(loc), cron.WithChain(cron.Recover(cronLogAdapter{}))),
		runner:  rn,
		entries: make(map[string]cron.EntryID),
		jitters: make(map[string]time.Duration),
		jitter:  rand.N[time.Duration],
	}
}

// Register adds a cron entry for every enabled job. Disabled jobs are intentionally left out of
// the cron entry set — Enabled only gates scheduling, the job definition itself is still returned
// by the runner/API for display (maintenance.md §10.13). Every job's Jitter is recorded regardless
// of Enabled, so a manual trigger on a normally-disabled job still gets its configured start delay.
func (sch *Scheduler) Register(jobs []maintenance.JobDefinition) error {
	for idx := range jobs {
		job := &jobs[idx]
		sch.jitters[job.Name] = job.Jitter

		if !job.Enabled {
			continue
		}

		jobName := job.Name

		id, err := sch.cron.AddFunc(job.Schedule, func() { sch.runJob(jobName) })
		if err != nil {
			return fmt.Errorf("register job %q with schedule %q: %w", jobName, job.Schedule, err)
		}

		sch.entries[jobName] = id
	}

	return nil
}

// Start begins dispatching registered jobs. ctx is captured as the base context for every
// scheduled run's identity — cancel it (or call Stop) to end scheduling.
func (sch *Scheduler) Start(ctx context.Context) {
	sch.baseCtx = ctx
	sch.cron.Start()
}

// Stop halts the cron dispatcher and waits for any in-flight run to finish, up to ctx's deadline.
func (sch *Scheduler) Stop(ctx context.Context) error {
	done := sch.cron.Stop()

	select {
	case <-done.Done():
		return nil
	case <-ctx.Done():
		return fmt.Errorf("stop scheduler: %w", ctx.Err())
	}
}

// NextRun returns jobName's next scheduled time. It reports false for a job with no active cron
// entry — unknown to the scheduler, or configured but disabled.
func (sch *Scheduler) NextRun(jobName string) (time.Time, bool) {
	id, ok := sch.entries[jobName]
	if !ok {
		return time.Time{}, false
	}

	return sch.cron.Entry(id).Next, true
}

// runJob is the cron closure body: it synthesizes a scheduler Identity so that any dispatched
// agent action is audited with trigger=schedule (dispatcher.triggerFromSource), waits out the
// job's configured jitter (maintenance.md §10.5 — spreads scheduled prune/refresh starts across a
// window instead of every node firing at once), then runs jobName through the shared engine.
// maintenance.ErrJobLocked is expected whenever a manual trigger won the race — the runner has
// already recorded the skip, so it is not logged as a failure.
func (sch *Scheduler) runJob(jobName string) {
	ctx := identity.NewContext(sch.baseCtx, identity.Identity{
		Actor:  identity.SourceScheduler,
		Role:   identity.RoleAdmin,
		Source: identity.SourceScheduler,
	})

	if maxDelay := sch.jitters[jobName]; maxDelay > 0 {
		timer := time.NewTimer(sch.jitter(maxDelay))

		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()

			return
		}
	}

	_, err := sch.runner.Run(ctx, jobName, maintenance.RunOptions{
		Trigger: audit.TriggerSchedule,
		Actor:   identity.SourceScheduler,
		Persist: true,
	})
	if err != nil && !errors.Is(err, maintenance.ErrJobLocked) {
		logger.L().Error("scheduled job run failed",
			slog.String("job", jobName), slog.String("err", err.Error()))
	}
}

// cronLogAdapter satisfies cron.Logger on top of the project's slog logger, so cron.Recover's
// panic-in-job logging goes through the same structured logging as everything else.
type cronLogAdapter struct{}

func (cronLogAdapter) Info(msg string, keysAndValues ...any) {
	logger.L().Debug(msg, keysAndValues...)
}

func (cronLogAdapter) Error(err error, msg string, keysAndValues ...any) {
	logger.L().Error(msg, append([]any{slog.String("err", err.Error())}, keysAndValues...)...)
}
