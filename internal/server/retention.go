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
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
)

// StartEventRetention starts the background sweep that prunes persisted Docker daemon events
// older than the configured retention window (roadmap §16.5). The docker_events table is
// append-only and fed by every daemon event on every node, so it must be bounded. The first
// sweep runs immediately: a controller restarted after a long downtime should not carry the
// whole backlog until the first tick.
func (srv *Server) StartEventRetention(ctx context.Context, cfg config.EventsConfig) {
	startSweep(ctx, cfg.PruneInterval, func(sweepCtx context.Context) {
		srv.pruneDockerEvents(sweepCtx, cfg.Retention)
	})
}

// StartTaskRetention starts the background sweep that prunes terminal (complete/failed/
// shutdown/rejected/orphaned/remove) Swarm task rows older than the configured retention window
// (data-model.md "tasks": default 7 days). The first sweep runs immediately for the same reason
// StartEventRetention's does.
func (srv *Server) StartTaskRetention(ctx context.Context, cfg config.TasksConfig) {
	startSweep(ctx, cfg.PruneInterval, func(sweepCtx context.Context) {
		srv.pruneTasks(sweepCtx, cfg.Retention)
	})
}

// StartServiceUpdateHistoryRetention starts the background sweep that prunes persisted Swarm
// rollout-state transitions (service_update_transitions) older than the configured retention
// window. The first sweep runs immediately for the same reason StartEventRetention's does.
func (srv *Server) StartServiceUpdateHistoryRetention(
	ctx context.Context,
	cfg config.ServiceUpdateHistoryConfig,
) {
	startSweep(ctx, cfg.PruneInterval, func(sweepCtx context.Context) {
		srv.pruneServiceUpdateTransitions(sweepCtx, cfg.Retention)
	})
}

// StartNotificationRetention starts the background sweep that prunes persisted notification
// dispatch records older than the configured retention window (roadmap §16.5). Like the Docker
// event history, notification_dispatches is append-only, so it must be bounded. The first sweep
// runs immediately for the same reason StartEventRetention's does.
func (srv *Server) StartNotificationRetention(
	ctx context.Context,
	cfg *config.NotificationsConfig,
) {
	startSweep(ctx, cfg.HistoryPruneInterval, func(sweepCtx context.Context) {
		srv.pruneNotificationDispatches(sweepCtx, cfg.HistoryRetention)
	})
}

// startSweep runs sweep in the background: once immediately, then every interval until ctx is done.
// The first sweep does not wait for the first tick, so a controller restarted after a long downtime
// does not carry the whole backlog until then.
func startSweep(ctx context.Context, interval time.Duration, sweep func(ctx context.Context)) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			sweep(ctx)

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (srv *Server) pruneNotificationDispatches(ctx context.Context, retention time.Duration) {
	err := srv.queries.DeleteStaleNotificationDispatches(ctx, time.Now().UTC().Add(-retention))
	if err != nil {
		logger.L().Warn("prune notification dispatches", slog.String("err", err.Error()))
	}
}

func (srv *Server) pruneDockerEvents(ctx context.Context, retention time.Duration) {
	err := srv.queries.DeleteStaleDockerEvents(ctx, time.Now().UTC().Add(-retention))
	if err != nil {
		logger.L().Warn("prune docker events", slog.String("err", err.Error()))
	}
}

func (srv *Server) pruneTasks(ctx context.Context, retention time.Duration) {
	before := time.Now().UTC().Add(-retention).Format(time.RFC3339)

	err := srv.queries.DeleteStaleTasks(ctx, before)
	if err != nil {
		logger.L().Warn("prune tasks", slog.String("err", err.Error()))
	}
}

func (srv *Server) pruneServiceUpdateTransitions(ctx context.Context, retention time.Duration) {
	err := srv.queries.DeleteStaleServiceUpdateTransitions(ctx, time.Now().UTC().Add(-retention))
	if err != nil {
		logger.L().Warn("prune service update transitions", slog.String("err", err.Error()))
	}
}
