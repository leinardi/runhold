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

package containers

import (
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
)

// storedRepoDigests decodes the repo digests stored for a container. NULL, an empty list and a
// malformed value all come back as nil, which the response carries as null.
//
// A malformed value is served as null rather than failing the request: the list is a display fact,
// and a row the controller cannot read must not take the whole containers page down with it. The
// controller only ever stores what json.Marshal produced, so a value that does not decode means the
// stored bytes were damaged; they are never echoed back, because nothing about them is known to be
// safe to render.
func storedRepoDigests(row *db.Container) []string {
	if !row.RepoDigestsJSON.Valid {
		return nil
	}

	var digests []string

	err := json.Unmarshal([]byte(row.RepoDigestsJSON.String), &digests)
	if err != nil {
		warnMalformedRepoDigests(row.ContainerID, err)

		return nil
	}

	if len(digests) == 0 {
		return nil
	}

	return digests
}

// containerPlatform is the os/arch of the image the container runs, or nil when the agent could not
// establish both halves. Half a platform is not a platform: the same rule the image check applies
// before it trusts a container's platform (checkmodel.TargetFromContainer).
func containerPlatform(row *db.Container) *string {
	if !row.PlatformOS.Valid || !row.PlatformArch.Valid ||
		row.PlatformOS.String == "" || row.PlatformArch.String == "" {
		return nil
	}

	platform := row.PlatformOS.String + "/" + row.PlatformArch.String

	return &platform
}

// maxWarnedRepoDigestRows bounds what the warn-once set remembers. The list and detail endpoints are
// polled, so warning on every read would repeat the same line for as long as the row stays damaged;
// past the bound Runhold stops warning rather than stops answering.
const maxWarnedRepoDigestRows = 64

var warnedRepoDigestRows = struct {
	mu  sync.Mutex
	ids map[string]struct{}
}{ids: make(map[string]struct{})}

func warnMalformedRepoDigests(containerID string, err error) {
	warnedRepoDigestRows.mu.Lock()

	_, seen := warnedRepoDigestRows.ids[containerID]
	full := len(warnedRepoDigestRows.ids) >= maxWarnedRepoDigestRows

	if !seen && !full {
		warnedRepoDigestRows.ids[containerID] = struct{}{}
	}

	warnedRepoDigestRows.mu.Unlock()

	// Already warned, or past the bound: either way, saying it again buys nothing.
	if seen || full {
		return
	}

	logger.L().Warn(
		"stored container repo digests are malformed; serving none",
		slog.String("container_id", containerID),
		slog.String("err", err.Error()),
	)
}
