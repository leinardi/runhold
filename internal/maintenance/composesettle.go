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

package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/logger"
)

// composeRecheckTimeout bounds the registry re-check after a Compose refresh. It runs after the
// operation has settled, under a context of its own, so it never eats into the dispatch's budget
// and a slow registry cannot hold the settlement's history write hostage.
const composeRecheckTimeout = time.Minute

// ComposeSettlement is one finished Compose refresh, as its caller observed it.
type ComposeSettlement struct {
	// Record is the dispatch, exactly as RecordDispatch takes it.
	Record DispatchRecord
	// Instance is one container the refresh covered, as the controller's inventory held it before
	// the dispatch. Only its identity, reference, labels and platform are read — never its digest,
	// which is the image the refresh replaced.
	Instance *db.Container
}

// SettleComposeRefresh is the one completion every Compose refresh runs, manual or scheduled, so
// the two can never disagree about what a refresh leaves behind.
//
// It keeps two facts apart. What the refresh did is the digest the agent observed running
// afterwards: the history row RecordDispatch writes carries that, and the audit outcome was already
// built from the same answer (ComposeOutcomeOf). What the registry says now is a separate question,
// answered by re-checking the reference so the cached check is not the one the refresh was decided
// from. The registry can move between the pull and the re-check, so its answer never feeds the
// record of what happened; and a re-check that fails is logged and changes nothing — the refresh
// still succeeded, the history row already stands, and the last good check row is kept.
//
// The displayed state stays a read-time derivation from current inventory against that check.
// Until the agent's next inventory reports the replacement containers it may still read "update
// available"; once it does, it reads current exactly when they run what the registry resolves now.
//
// The history write's error is returned; the re-check has none to give.
func (ref *Refresher) SettleComposeRefresh(
	ctx context.Context,
	settlement *ComposeSettlement,
) error {
	recordErr := ref.RecordDispatch(ctx, &settlement.Record)

	if composeRefreshRan(&settlement.Record) && settlement.Instance != nil {
		ref.recheckCompose(ctx, settlement)
	}

	return recordErr
}

// composeRefreshRan reports whether the agent ran the refresh and observed its result: the only
// case in which the image may have changed and the registry's answer is worth asking for again.
func composeRefreshRan(record *DispatchRecord) bool {
	if record.Err != nil {
		return false
	}

	state, known := composecli.TerminalStateOfResult(record.Result.ComposeRefresh)
	if !known {
		return false
	}

	return state.Audit == composecli.AuditSuccess || state.Audit == composecli.AuditPartial
}

// recheckCompose re-resolves the refreshed reference for the instance's platform.
//
// The target's running digest is the one the agent observed, or none: the check must never compare
// against the pre-refresh container record, which describes the image that was just replaced.
func (ref *Refresher) recheckCompose(ctx context.Context, settlement *ComposeSettlement) {
	target := checkmodel.TargetFromContainer(settlement.Instance)

	running := ""
	if compose := settlement.Record.Result.ComposeRefresh; compose != nil {
		running = image.DigestOf(compose.Digest)
	}

	target.RunningDigest = running
	for idx := range target.Platforms {
		target.Platforms[idx].RunningDigest = running
	}

	recheckCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), composeRecheckTimeout)
	defer cancel()

	_, err := ref.checker.RecheckImage(recheckCtx, &target)
	if err != nil {
		logger.L().Warn("re-check after compose refresh; the last check stands",
			slog.String("target_id", settlement.Record.Target.ID),
			slog.String("image", target.ImageRef),
			slog.String("err", err.Error()))
	}
}
