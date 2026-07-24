--  This file is part of Runhold.
--
--  Copyright (c) 2026 Roberto Leinardi
--
--  Runhold is free software: you can redistribute it and/or modify
--  it under the terms of the GNU General Public License as published by
--  the Free Software Foundation, either version 3 of the License, or
--  (at your option) any later version.
--
--  Runhold is distributed in the hope that it will be useful,
--  but WITHOUT ANY WARRANTY; without even the implied warranty of
--  MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
--  GNU General Public License for more details.
--
--  You should have received a copy of the GNU General Public License
--  along with Runhold.  If not, see <http://www.gnu.org/licenses/>.

-- +goose Up

-- notification_dispatches records one row per external delivery attempt made by the notification
-- engine (roadmap §16.5, observability/services.md "notification sent"). internal/notify
-- dispatches notifications but otherwise persists nothing, so dispatched notifications are
-- invisible after the fact — this table makes them observable (delivery debugging) and feeds the
-- fifth service-timeline lane.
--
-- Like docker_events, this is append-only history and is pruned after a configurable retention
-- window (notifications.history_retention). Only the already-sanitized Notification summary is
-- stored; rendered secret values, registry credentials, terminal content and raw log data never
-- reach a Notification and so are never stored here (notifications.md "Security").
CREATE TABLE IF NOT EXISTS notification_dispatches (
    id            INTEGER PRIMARY KEY,
    event         TEXT NOT NULL,               -- canonical event name, e.g. service.rolled_back
    severity      TEXT NOT NULL,               -- info | warning | critical
    target_type   TEXT NOT NULL DEFAULT '',    -- service | node | agent | ...
    target_id     TEXT NOT NULL DEFAULT '',    -- correlation only; no FK (history outlives inventory)
    channel       TEXT NOT NULL,               -- send_to channel name
    outcome       TEXT NOT NULL,               -- success | failure
    error_class   TEXT NOT NULL DEFAULT '',    -- bounded delivery-failure class; empty on success
    summary       TEXT NOT NULL DEFAULT '',    -- sanitized Notification summary
    -- Fixed-width RFC3339 UTC with a full 9-digit fraction, for the same byte-wise ordering and
    -- retention-cutoff reasons documented on docker_events.occurred_at.
    dispatched_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_notification_dispatches_dispatched_at
    ON notification_dispatches(dispatched_at);
-- target_id alone is not enough: target_id values come from different ID spaces (service IDs,
-- agent IDs, node IDs, ...) that are not guaranteed disjoint, so a lookup must always scope by
-- target_type too or it can pull in another resource's notifications.
CREATE INDEX IF NOT EXISTS idx_notification_dispatches_target
    ON notification_dispatches(target_type, target_id, dispatched_at DESC);

-- +goose Down

DROP INDEX IF EXISTS idx_notification_dispatches_target;
DROP INDEX IF EXISTS idx_notification_dispatches_dispatched_at;
DROP TABLE IF EXISTS notification_dispatches;
