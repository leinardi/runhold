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

package imagecheck

import (
	"context"
	"log/slog"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

// TrackedImageLister is the narrow persistence surface WarnUnmatchedRegistryHosts needs —
// separate from the broader Queries interface so callers outside this package (the maintenance
// runner) can supply *db.Queries without depending on the engine's full check-time surface.
// Runhold's tracked image set spans both Swarm services and containers (standalone and Compose —
// see internal/api/images/handler.go's buildImageAggregates), so both lists are required: a
// registry used only by standalone or Compose containers must not be reported unmatched.
type TrackedImageLister interface {
	ListServices(ctx context.Context) ([]db.Service, error)
	ListContainers(ctx context.Context) ([]db.Container, error)
}

// WarnUnmatchedRegistryHosts compares every configured registry host against the distinct
// registries a check would actually resolve tracked services and containers against, and logs a
// warning for any configured host that matches none of them (images.md §9.10.1). A host like this
// is perfectly parseable — a load-time check (config.validateRegistries) cannot catch a typo such
// as "ghrc.io" — so only inventory can reveal it. Warning only: it never blocks startup or a scan
// run.
//
// A service contributes both its raw ImageRef registry and, when a runhold.declared-image label
// or DeclaredImageRef spec override applies, its DetermineResolveRef-resolved registry — not one
// in place of the other. The raw ImageRef is what buildImageAggregates keys the Images tab's
// tracked-image set on, so a configured host matching only the raw (pre-override) registry is
// still a genuine match; but the override is what a check actually resolves against, so a host
// matching only the override target is also genuine. Using only one of the two would produce a
// false warning for whichever registry the other omits. Containers carry no such override
// (buildImageAggregates uses their raw ImageRef directly), so their registry is taken as-is.
//
// A controller with no tracked images yet does not exempt any configured host: every one of them
// is reported unmatched, since "nothing tracked" is not evidence any host is correctly spelled —
// this function's whole purpose is to have inventory answer that question.
func WarnUnmatchedRegistryHosts(ctx context.Context, queries TrackedImageLister, hosts []string) {
	if len(hosts) == 0 {
		return
	}

	svcs, err := queries.ListServices(ctx)
	if err != nil {
		logger.L().Warn("check configured registry hosts against tracked images failed",
			slog.String("err", err.Error()))

		return
	}

	containers, err := queries.ListContainers(ctx)
	if err != nil {
		logger.L().Warn("check configured registry hosts against tracked images failed",
			slog.String("err", err.Error()))

		return
	}

	tracked := make(map[string]struct{})

	for idx := range svcs {
		ref, parseErr := image.Parse(svcs[idx].ImageRef)
		if parseErr != nil {
			continue
		}

		addTrackedRegistry(tracked, ref.Registry)

		policy := labels.Read(labels.DecodeNullJSONStrict(svcs[idx].Labels), labels.Defaults{})
		resolveRef, _ := checkmodel.DetermineResolveRef(&svcs[idx], &policy, ref)

		addTrackedRegistry(tracked, resolveRef.Registry)
	}

	for idx := range containers {
		ref, parseErr := image.Parse(containers[idx].ImageRef)
		if parseErr != nil {
			continue
		}

		addTrackedRegistry(tracked, ref.Registry)
	}

	for _, host := range hosts {
		canonical, normErr := hostnorm.Normalize(host)
		if normErr != nil {
			// Already rejected at config load (config.validateRegistries); defensive only.
			continue
		}

		if _, ok := tracked[canonical]; !ok {
			logger.L().Warn("configured registry host matches no tracked image",
				slog.String("host", host),
				slog.String("normalizedHost", canonical))
		}
	}
}

// addTrackedRegistry normalizes registry and records it in tracked, silently skipping a registry
// value that fails to normalize (never expected for a value already produced by image.Parse or
// DetermineResolveRef, but defensive rather than panicking on it).
func addTrackedRegistry(tracked map[string]struct{}, registry string) {
	canonical, normErr := hostnorm.Normalize(registry)
	if normErr != nil {
		return
	}

	tracked[canonical] = struct{}{}
}
