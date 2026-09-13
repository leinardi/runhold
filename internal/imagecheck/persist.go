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
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
)

// persistCheck keys the image_checks row by result.ResolvedRef, not result.ImageRef: ResolvedRef
// is what was actually resolved and checked against the registry (DetermineResolveRef — a
// runhold.declared-image label or DeclaredImageRef spec override can point a service's declared
// ImageRef at a different image entirely). Two services that happen to declare the same ImageRef
// but carry different overrides must not collapse onto one cached row — that would let one
// service's credentialed/anonymous/failure state silently overwrite the other's. ResolvedRef
// always falls back to ImageRef when no override applies, so unoverridden services key exactly
// as before.
// persistCheck returns the upsert error (in addition to logging it) so callers that reconcile
// obsolete image_checks rows immediately afterward can skip reconciliation when persistence
// failed — a failed upsert must never be treated as evidence that a platform is no longer current.
func (eng *Engine) persistCheck(ctx context.Context, result *Result, platform string) error {
	nowUnix := result.CheckedAt.Unix()

	params := &db.UpsertImageCheckParams{
		ImageRef:    result.ResolvedRef,
		Platform:    platform,
		LastCheckAt: nowUnix,
	}

	if result.RemoteDigest != "" {
		params.RemoteDigest = sql.NullString{String: result.RemoteDigest, Valid: true}
		params.LastSuccessAt = sql.NullInt64{Int64: nowUnix, Valid: true}
		params.Anonymous = result.Anonymous
	}

	if result.IndexDigest != "" {
		params.IndexDigest = sql.NullString{String: result.IndexDigest, Valid: true}
	}

	// A size only ever accompanies a resolution that succeeded, and zero there means the manifest
	// could not be read for it — so it is left unset, and the upsert decides what the row keeps:
	// the stored size survives while the digest is unchanged, and is cleared when this check
	// resolved a different one, which the stored size no longer describes.
	if result.SizeBytes > 0 {
		params.SizeBytes = sql.NullInt64{Int64: result.SizeBytes, Valid: true}
	}

	if result.FailureClass != "" {
		params.FailureClass = sql.NullString{String: result.FailureClass, Valid: true}
		params.FailureDetail = sql.NullString{String: result.FailureDetail, Valid: true}
	}

	upsertErr := eng.queries.UpsertImageCheck(ctx, params)
	if upsertErr != nil {
		logger.L().Warn("persist image check failed",
			slog.String("image", result.ImageRef),
			slog.String("err", upsertErr.Error()))

		return fmt.Errorf("persist image check: %w", upsertErr)
	}

	return nil
}

// reconcilePlatforms deletes any image_checks row for resolvedRef whose platform is not among
// infos — the platforms this scan actually just checked — unioned with the platforms of every
// other service that currently resolves to the same resolvedRef. image_checks rows are keyed by
// (resolvedRef, platform) only, with no per-service ownership, so two services that happen to
// share a resolved reference (same image, or one service's runhold.declared-image override
// pointing at what another already runs) read and write the same rows. Reconciling against only
// the calling service's own platform set would let each service's check delete the other's
// still-current platform row — e.g. service A on amd64 and service B on arm64 sharing one
// resolved ref would each see the other's platform as "not among infos" and delete it. Without
// this reconciliation entirely, a platform a service no longer runs (e.g. after migrating fully
// off arm64 to amd64) keeps whatever it last recorded forever: nothing ever updates or removes
// that row, so a stale failure on a now-irrelevant platform would permanently outrank the active
// platform's current, genuinely up-to-date success (worstCheck/applyCheckData always let any
// recorded failure win). Called only when infos came from a real inferPlatforms success — never
// its single-default-platform fallback, which is a guess made when the true current platform set
// could not be determined and must not be treated as authoritative for deciding what to delete.
// notRefreshedSince is the moment this check began: rows refreshed at or after it — by this very
// check, or by another one running concurrently — are never deleted. See
// deleteObsoletePlatformRows.
func (eng *Engine) reconcilePlatforms(
	ctx context.Context,
	excludeServiceID string,
	resolvedRef string,
	infos []platformInfo,
	notRefreshedSince int64,
) {
	current := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		current[info.platform.String()] = struct{}{}
	}

	shared, complete := eng.sharedResolvedRefPlatforms(ctx, excludeServiceID, resolvedRef)
	if !complete {
		// A ListServices failure, or an inference failure for a sibling that genuinely shares
		// resolvedRef, means the discovered platform set is missing evidence — not "empty by
		// fact". Treating that as authoritative would delete rows for platforms that are
		// actually still current. Skip this cycle entirely; a later, complete scan will catch up.
		logger.L().Warn("skipping platform reconciliation: sibling platform discovery incomplete",
			slog.String("image", resolvedRef))

		return
	}

	for platform := range shared {
		current[platform] = struct{}{}
	}

	eng.deleteObsoletePlatformRows(ctx, resolvedRef, current, notRefreshedSince)
}

// deleteObsoletePlatformRows removes every image_checks row for resolvedRef whose platform is not
// in current, skipping any row refreshed at or after notRefreshedSince — the moment the calling
// operation began.
//
// The staleness predicate is evaluated inside the DELETE rather than against the listed rows: the
// list is a snapshot, and a check running alongside this one can refresh a row after it was listed
// and judged obsolete. Filtering in Go would decide on that stale snapshot and then delete
// unconditionally, discarding the fresh state; letting SQLite re-check last_check_at as part of the
// delete makes the decision and the delete a single atomic step.
//
// last_check_at has one-second granularity, so a row written in the same second the operation
// started is treated as fresh and kept — erring toward keeping live state rather than deleting it.
func (eng *Engine) deleteObsoletePlatformRows(
	ctx context.Context,
	resolvedRef string,
	current map[string]struct{},
	notRefreshedSince int64,
) {
	existing, err := eng.queries.ListImageChecksForRef(ctx, resolvedRef)
	if err != nil {
		logger.L().Warn("list image checks for platform reconciliation failed",
			slog.String("image", resolvedRef),
			slog.String("err", err.Error()))

		return
	}

	for idx := range existing {
		platform := existing[idx].Platform

		_, stillCurrent := current[platform]
		if stillCurrent {
			continue
		}

		delErr := eng.queries.DeleteImageCheckIfNotRefreshed(
			ctx,
			resolvedRef,
			platform,
			notRefreshedSince,
		)
		if delErr != nil {
			logger.L().Warn("delete obsolete platform check failed",
				slog.String("image", resolvedRef),
				slog.String("platform", platform),
				slog.String("err", delErr.Error()))
		}
	}
}

// reconcilePlatformGroup deletes any image_checks row for resolvedRef whose platform is not in
// group.platforms — the union of the platforms every service sharing that reference just wrote,
// assembled by platformGroupsFromOutcomes. Skips deletion entirely when group.complete is false,
// so incomplete platform discovery (a service whose platforms couldn't be fully inferred, or one
// that failed to persist its current-platform rows) is never treated as authoritative.
//
// notRefreshedSince fences the sweep against checks racing alongside it: only rows last written
// before the sweep began can be deleted, so a row a concurrent Check persisted mid-sweep — for a
// service that wasn't in this sweep's snapshot, and therefore contributed nothing to the union —
// survives instead of being deleted as an apparent leftover.
func (eng *Engine) reconcilePlatformGroup(
	ctx context.Context,
	resolvedRef string,
	group *platformUnion,
	notRefreshedSince int64,
) {
	if !group.complete {
		logger.L().Warn("skipping platform reconciliation: platform discovery incomplete",
			slog.String("image", resolvedRef))

		return
	}

	eng.deleteObsoletePlatformRows(ctx, resolvedRef, group.platforms, notRefreshedSince)
}
