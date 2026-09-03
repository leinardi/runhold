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

-- image_tag_lists caches one repository's tag list, keyed by repository rather than by image
-- reference: every reference into the same repository asks the registry the same question, and one
-- answer serves all of them.
--
-- tags_json holds the complete list the paginated lister returned, up to the configured hard
-- limit. It is deliberately not truncated below that limit: release candidates are filtered by
-- prefix, flavor and component count, so dropping "old" tags could remove the running tag's own
-- partition and report "nothing newer" about a repository that has newer releases. A repository
-- past the limit is recorded as a failure instead, which says "unknown" rather than "none".
--
-- tags_json is NULL until a fetch succeeds, which is a different fact from an empty list: one
-- means Runhold has never seen this repository's tags, the other that the repository has none.
CREATE TABLE IF NOT EXISTS image_tag_lists (
    repository      TEXT    NOT NULL PRIMARY KEY,  -- registry host + path, no tag
    tags_json       TEXT,                          -- JSON array of tags; NULL until first success
    fetched_at      INTEGER NOT NULL,              -- Unix seconds; when the last attempt ran
    last_success_at INTEGER,                       -- Unix seconds; NULL if never succeeded
    failure_class   TEXT,                          -- §9.9 vocabulary; NULL on success
    failure_detail  TEXT,
    next_attempt_at INTEGER                        -- Unix seconds; NULL when nothing is deferred
);

-- image_release_checks holds what release detection found for one running reference.
--
-- Two column groups, two writers, never conflated (D6):
--
--   * latest_patch / latest_minor / latest_major and everything beside them are *detection*
--     state. The engine rewrites them on every pass; they describe what the registry publishes.
--   * notified_major / notified_minor_patch are the *delivery watermark*. Only the notifier
--     writes them, and only after a route matched and every resolved channel accepted the
--     notification. Advancing a watermark because detection ran would silently drop a
--     notification that was never delivered.
--
-- `disabled` is not a status here and there is no policy column: policy is per target, and one
-- reference can be used by a service whose label turns release checks off, a Compose service
-- inheriting the config default, and a container on the built-in default. Whether a target sees
-- this row as `disabled`, and which source its policy came from, is derived when the row is
-- projected for that target — storing it would mean storing one target's answer for all of them.
CREATE TABLE IF NOT EXISTS image_release_checks (
    image_ref            TEXT    NOT NULL PRIMARY KEY,
    repository           TEXT    NOT NULL,          -- joins to image_tag_lists.repository
    running_tag          TEXT    NOT NULL,
    status               TEXT    NOT NULL CHECK (status IN (
        'none',
        'patch-available',
        'minor-available',
        'major-available',
        'scheme-not-understood',
        'check-failed',
        'digest-pinned'
    )),
    latest_patch         TEXT,                      -- highest candidate of each kind, if any
    latest_minor         TEXT,
    latest_major         TEXT,
    candidates_json      TEXT    NOT NULL DEFAULT '[]',  -- [{"tag":…,"kind":…}], newest first
    checked_at           INTEGER NOT NULL,          -- Unix seconds
    last_success_at      INTEGER,                   -- Unix seconds; NULL if never succeeded
    failure_class        TEXT,
    failure_detail       TEXT,
    notified_major       TEXT,                      -- delivery watermark; notifier-owned
    notified_minor_patch TEXT
);

-- The engine groups work by repository, and the projection reads every reference sharing one.
CREATE INDEX IF NOT EXISTS idx_image_release_checks_repository
    ON image_release_checks(repository);

-- registry_host_backoff persists what a registry said about being asked too often.
--
-- The key is (host, class), not host alone: a registry that rate-limits Runhold for listing tags
-- has said nothing about resolving digests, and digest resolution is the path a same-reference
-- refresh runs immediately before applying it. Release detection must never be able to refuse an
-- operator action.
--
-- Timestamps here are Unix *nanoseconds*, unlike the second-resolution timestamps elsewhere in
-- this schema. The ordering rule they exist for — a success only clears a backoff recorded before
-- that request started — is decided precisely when two requests overlap inside the same second,
-- which is the case second resolution cannot represent.
CREATE TABLE IF NOT EXISTS registry_host_backoff (
    host            TEXT    NOT NULL,               -- canonical registry host
    class           TEXT    NOT NULL CHECK (class IN ('manifests', 'tags')),
    attempt         INTEGER NOT NULL DEFAULT 0,     -- consecutive 429s; drives the doubling
    next_attempt_at INTEGER NOT NULL,               -- Unix nanoseconds
    set_at          INTEGER NOT NULL,               -- Unix nanoseconds; the ordering fence
    last_error      TEXT,                           -- fixed description; never a response body
    updated_at      INTEGER NOT NULL,               -- Unix nanoseconds
    PRIMARY KEY (host, class)
);

-- +goose Down
DROP INDEX IF EXISTS idx_image_release_checks_repository;
DROP TABLE IF EXISTS registry_host_backoff;
DROP TABLE IF EXISTS image_release_checks;
DROP TABLE IF EXISTS image_tag_lists;
