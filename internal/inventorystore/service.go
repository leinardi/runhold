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

package inventorystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	// swarmUpdateStatePaused and swarmUpdateStateRollbackPrefix mirror the identically named
	// constants in internal/notify/notifier.go — Docker's own swarm.UpdateStatus.State values,
	// needed here to decide whether a first-observed service is already in a notable state.
	// swarmUpdateStateUpdating is the state Swarm reports for the entire duration of a rollout
	// that hasn't paused or rolled back — without it, a service whose *first* observed snapshot
	// lands mid-rollout never gets its "service update started" timeline milestone at all.
	swarmUpdateStatePaused         = "paused"
	swarmUpdateStateUpdating       = "updating"
	swarmUpdateStateRollbackPrefix = "rollback_"
)

// canonicalServiceMode stores a job mode in the API's spelling ("replicated-job"). An older agent
// still reports "replicated_job", and every reader of the column compares against the hyphenated
// form, so storing it verbatim would read a finished job as a long-running service that failed.
func canonicalServiceMode(mode string) string {
	return strings.ReplaceAll(mode, "_job", "-job")
}

// ServiceResult is what UpsertService changed, for the caller to publish after the write committed.
type ServiceResult struct {
	// Transitioned reports that a service_update_transitions row was recorded: rec's update state is
	// a genuine transition from PreviousUpdateState.
	Transitioned bool
	// PreviousUpdateState is the update state stored before this upsert, empty for a new service.
	PreviousUpdateState string
}

// UpsertService writes a cluster-wide service record reported by agentID.
//
// The tombstone check, the previous-state read, the upsert and the transition insert run in one
// transaction; ServiceResult is returned only once it has committed, so nothing is ever published
// off a write a rollback undid.
func (st *Store) UpsertService(
	ctx context.Context,
	agentID string,
	rec *wire.ServiceRecord,
) (ServiceResult, error) {
	labelsJSON, portsJSON, err := marshalServiceJSONFields(rec)
	if err != nil {
		return ServiceResult{}, err
	}

	refs, err := marshalServiceRefs(rec)
	if err != nil {
		return ServiceResult{}, err
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	// Every manager-role agent independently collects and reports this same cluster-wide service,
	// so the read-modify-write below (previous state → upsert → transition insert) must be atomic
	// across agents, not just within one: two managers' snapshots processed without this could
	// both read the same previousUpdateState and both insert a transition, or interleave their
	// upsert/transition writes into an inconsistent pair. A real DB transaction is required for
	// crash/error atomicity between the two writes (see recordServiceUpdateTransition); it also
	// closes the cross-agent race because SQLite is configured single-connection (db.Open), so
	// holding this transaction blocks any concurrent agent's snapshot processing until it commits.
	svcTx, qtx, err := st.queries.BeginTx(ctx)
	if err != nil {
		return ServiceResult{}, fmt.Errorf(
			"begin service upsert transaction %q: %w",
			rec.ServiceID,
			err,
		)
	}
	defer func() { _ = svcTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := ServiceTombstoneBlocks(ctx, qtx, rec.ServiceID)
	if err != nil {
		return ServiceResult{}, err
	}

	if blocked {
		err = svcTx.Commit()
		if err != nil {
			return ServiceResult{}, fmt.Errorf(
				"commit tombstoned service upsert %q: %w",
				rec.ServiceID,
				err,
			)
		}

		return ServiceResult{}, nil
	}

	previousUpdateState, found, err := previousServiceState(ctx, qtx, rec.ServiceID)
	if err != nil {
		return ServiceResult{}, err
	}

	params := &db.UpsertServiceParams{
		ServiceID:       rec.ServiceID,
		AgentID:         sql.NullString{String: agentID, Valid: true},
		Name:            rec.Name,
		Mode:            canonicalServiceMode(rec.Mode),
		ReplicasDesired: sql.NullInt64{Int64: rec.ReplicasDesired, Valid: true},
		ReplicasRunning: sql.NullInt64{Int64: rec.ReplicasRunning, Valid: true},
		ImageRef:        rec.ImageRef,
		ImageDigest:     sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		DeclaredImageRef: sql.NullString{
			String: rec.DeclaredImageRef,
			Valid:  rec.DeclaredImageRef != "",
		},
		Stack:       sql.NullString{String: rec.Stack, Valid: rec.Stack != ""},
		Ports:       portsJSON,
		Labels:      labelsJSON,
		CollectedAt: collectedAt,
		CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		Version:     rec.Version,
		UpdateState: sql.NullString{String: rec.UpdateState, Valid: rec.UpdateState != ""},
		UpdateMsg: sql.NullString{
			String: rec.UpdateMessage,
			Valid:  rec.UpdateMessage != "",
		},
		UpdateStartedAt: sql.NullString{
			String: rec.UpdateStartedAt,
			Valid:  rec.UpdateStartedAt != "",
		},
		UpdateCompletedAt: sql.NullString{
			String: rec.UpdateCompletedAt,
			Valid:  rec.UpdateCompletedAt != "",
		},
		PreviousImage: sql.NullString{
			String: rec.PreviousImageRef,
			Valid:  rec.PreviousImageRef != "",
		},
		NetworkRefsJSON: refs.networks,
		ConfigRefsJSON:  refs.configs,
		SecretRefsJSON:  refs.secrets,
	}

	rowsAffected, err := qtx.UpsertServiceRows(ctx, params)
	if err != nil {
		return ServiceResult{}, fmt.Errorf("upsert service %q: %w", rec.ServiceID, err)
	}

	if rowsAffected == 0 {
		// The query's collected_at guard skipped the update: rec is a stale, out-of-order
		// snapshot from a manager whose write raced a fresher one another manager already
		// committed (services are cluster-wide — every manager reports the same ones). The row
		// is untouched, so treating rec's (stale) state as a real transition or replica-count
		// change would be wrong — commit the no-op and stop here.
		err = svcTx.Commit()
		if err != nil {
			return ServiceResult{}, fmt.Errorf(
				"commit stale service upsert %q: %w",
				rec.ServiceID,
				err,
			)
		}

		return ServiceResult{}, nil
	}

	transitioned, err := recordServiceUpdateTransition(ctx, qtx, rec, previousUpdateState, found)
	if err != nil {
		return ServiceResult{}, err
	}

	err = svcTx.Commit()
	if err != nil {
		return ServiceResult{}, fmt.Errorf("commit service upsert %q: %w", rec.ServiceID, err)
	}

	// Replica-count status_changed events are NOT derived here: replicas_running is derived live
	// from the tasks table at read time (see GetServiceByID/ListServices), and the snapshot's task
	// upserts have not run yet, so any comparison here would race the very data it's trying to
	// observe. The hub compares replica counts across the whole snapshot instead.
	return ServiceResult{Transitioned: transitioned, PreviousUpdateState: previousUpdateState}, nil
}

// ServiceTombstoneBlocks reports whether rec must be rejected because a delayed write from a
// since-superseded source still lists a service that was already, permanently deleted
// (services.sql's prune step tombstones what it removes — see migration 027). Must run inside
// the same transaction as the upsert it gates, so the check can't race a concurrent prune/upsert
// for the same service_id.
func ServiceTombstoneBlocks(
	ctx context.Context,
	qtx *db.Queries,
	serviceID string,
) (bool, error) {
	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "service", serviceID)
	if err != nil {
		return false, fmt.Errorf("check service tombstone %q: %w", serviceID, err)
	}

	return blocked, nil
}

// previousServiceState returns the previously collected update state for a service, or
// found=false if the service is new — mirrors PreviousContainer. Takes qrs explicitly (rather
// than the store's own queries) so UpsertService can bind it to the transaction that also performs
// the upsert and transition insert — see UpsertService. Does not return replicas_running: that
// is derived live from the tasks table at read time (see GetServiceByID), so a snapshot's
// replica-count status_changed detection is done separately, after this snapshot's task upserts
// complete — see the hub's publishTaskDrivenServiceReplicaChanges.
func previousServiceState(
	ctx context.Context,
	qrs *db.Queries,
	serviceID string,
) (updateState string, found bool, err error) {
	svc, err := qrs.GetServiceByID(ctx, serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}

		return "", false, fmt.Errorf("get service %q: %w", serviceID, err)
	}

	return svc.UpdateState.String, true, nil
}

// recordServiceUpdateTransition persists a service_update_transitions row when rec's UpdateState
// is a genuine transition, returning whether it did so the caller can publish
// service.update_status_changed only once its transaction has actually committed (see
// UpsertService — publishing off an uncommitted read would report a transition a subsequent
// rollback never persisted). Fire on every change for a service already on record (found=true).
// For a service seen for the first time (found=false, e.g. a genuinely new service, or one this
// controller has never persisted a row for), also fire if it's *already* in a notable state —
// otherwise a service first observed mid-rollout (updating/paused/rollback_*) never produces the
// required notification, live transition, or timeline "service update started" milestone at all.
// Takes qrs explicitly so it binds to the same transaction as the upsert it derives
// previousUpdateState from — see UpsertService.
func recordServiceUpdateTransition(
	ctx context.Context,
	qrs *db.Queries,
	rec *wire.ServiceRecord,
	previousUpdateState string,
	found bool,
) (bool, error) {
	notableFirstSeen := !found &&
		(rec.UpdateState == swarmUpdateStatePaused ||
			rec.UpdateState == swarmUpdateStateUpdating ||
			strings.HasPrefix(rec.UpdateState, swarmUpdateStateRollbackPrefix))

	if previousUpdateState == rec.UpdateState || (!found && !notableFirstSeen) {
		return false, nil
	}

	// Persisted regardless of whether anything publishes it: the services table only ever holds the *current* state,
	// so without this row the intermediate states of a rollout that pauses or rolls back
	// (paused, rollback_started, rollback_paused) are gone the moment the next snapshot
	// overwrites them — the forensics panel and timeline's swarm lane need the full sequence,
	// not just start+current.
	err := qrs.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
		ServiceID:     rec.ServiceID,
		State:         rec.UpdateState,
		PreviousState: previousUpdateState,
		Message:       rec.UpdateMessage,
		OccurredAt:    time.Now().UTC(),
	})
	if err != nil {
		return false, fmt.Errorf("insert service update transition %q: %w", rec.ServiceID, err)
	}

	return true, nil
}

// serviceRefsJSON holds a ServiceRecord's three sanitized reference lists already marshaled for
// storage -- see marshalServiceRefs.
type serviceRefsJSON struct {
	networks sql.NullString
	configs  sql.NullString
	secrets  sql.NullString
}

// marshalServiceRefs marshals a ServiceRecord's network/config/secret reference lists, grouped into
// one call for the same reason as marshalServiceJSONFields: three separate marshal-and-check pairs
// inline would push UpsertService's cyclomatic complexity past the project limit.
func marshalServiceRefs(rec *wire.ServiceRecord) (serviceRefsJSON, error) {
	networks, err := marshalRefList(rec.NetworkRefs, "service network refs")
	if err != nil {
		return serviceRefsJSON{}, err
	}

	configs, err := marshalRefList(rec.ConfigRefs, "service config refs")
	if err != nil {
		return serviceRefsJSON{}, err
	}

	secrets, err := marshalRefList(rec.SecretRefs, "service secret refs")
	if err != nil {
		return serviceRefsJSON{}, err
	}

	return serviceRefsJSON{networks: networks, configs: configs, secrets: secrets}, nil
}

// marshalServiceJSONFields marshals a ServiceRecord's Labels/Ports maps to the JSON strings
// UpsertServiceParams expects, split out of UpsertService to keep its cyclomatic complexity down.
func marshalServiceJSONFields(
	rec *wire.ServiceRecord,
) (labelsJSON, portsJSON sql.NullString, err error) {
	if len(rec.Labels) > 0 {
		data, marshalErr := json.Marshal(rec.Labels)
		if marshalErr != nil {
			return sql.NullString{}, sql.NullString{}, fmt.Errorf(
				"marshal service labels: %w",
				marshalErr,
			)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	if len(rec.Ports) > 0 {
		data, marshalErr := json.Marshal(rec.Ports)
		if marshalErr != nil {
			return sql.NullString{}, sql.NullString{}, fmt.Errorf(
				"marshal service ports: %w",
				marshalErr,
			)
		}

		portsJSON = sql.NullString{String: string(data), Valid: true}
	}

	return labelsJSON, portsJSON, nil
}
