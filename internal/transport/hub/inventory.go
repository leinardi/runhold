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

package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/inventorystore"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func (hub *Hub) handleInventorySnapshot(
	ctx context.Context,
	sess *session,
	env *wire.Envelope,
) error {
	var payload wire.InventorySnapshotPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		return fmt.Errorf("unmarshal inventory snapshot: %w", err)
	}

	_, parseErr := time.Parse(time.RFC3339, payload.CollectedAt)
	if parseErr != nil {
		return fmt.Errorf(
			"inventory snapshot: collectedAt %q: %w: %w",
			payload.CollectedAt, errInvalidCollectedAt, parseErr,
		)
	}

	// Generation fencing (docs/features/data-model.md "Inventory completeness"): comparable only
	// within this one session (sess.lastGeneration resets to 0 on every reconnect, since session
	// is a fresh struct per connection — see ConnectHandler). A non-increasing generation from the
	// SAME session is a same-session rollback (e.g. a stale, delayed retransmission racing a
	// fresher send) — applying it would let older data overwrite newer inventory and newer
	// inventory_coverage rows with stale ones, so the whole snapshot is dropped rather than
	// partially trusted.
	//
	// Generation 0 is the only value ever exempt, and only while this session has never yet sent a
	// positive one (a pre-2.0 agent that never populates the field stays exempt for its whole
	// session) — once any positive generation has been accepted, every later message (0 included)
	// is fenced normally, so a bug or a compromised agent cannot bypass fencing by simply reporting
	// 0 again. A negative generation is never legitimate and is rejected unconditionally,
	// regardless of session history.
	switch {
	case payload.Generation < 0:
		logger.L().Warn("inventory snapshot: negative generation, rejecting",
			slog.String("agent_id", sess.agentID),
			slog.Int64("generation", payload.Generation),
		)

		return nil
	case sess.lastGeneration > 0 || payload.Generation > 0:
		if payload.Generation <= sess.lastGeneration {
			logger.L().Warn("inventory snapshot: non-increasing generation, ignoring",
				slog.String("agent_id", sess.agentID),
				slog.Int64("generation", payload.Generation),
				slog.Int64("last_generation", sess.lastGeneration),
			)

			return nil
		}
	}

	kinds := make(map[wire.InventoryKind]bool, len(payload.Kinds))
	for _, declaredKind := range payload.Kinds {
		// InventoryKind is string-backed with no database CHECK on inventory_coverage.kind — an
		// unrecognized kind would otherwise let a buggy or compromised agent grow that table
		// without bound by reporting a fresh, never-repeating string on every snapshot. Reject the
		// whole snapshot rather than merely dropping the unrecognized entry, matching how a
		// malformed message is already treated elsewhere in this handler.
		if !declaredKind.Valid() {
			return fmt.Errorf(
				"inventory snapshot: kind %q: %w",
				declaredKind,
				errUnknownInventoryKind,
			)
		}

		kinds[declaredKind] = true
	}

	err = validateClusterWideArraysPresent(env.Payload, kinds)
	if err != nil {
		return err
	}

	if payload.Generation > 0 {
		sess.lastGeneration = payload.Generation
	}

	// Cluster-wide kinds (services/configs/secrets, and the prune of swarm-scoped networks) are
	// gated per-step to the confirmed Swarm leader session — see decideClusterWideAuthorityLocked
	// and clusterWideKindsStep.
	for _, step := range hub.snapshotSteps(&payload, kinds, sess) {
		err = step(ctx, sess.agentID)
		if err != nil {
			return err
		}
	}

	hub.recordInventoryCoverage(ctx, sess, &payload, kinds)

	hub.publishInventoryUpdated()

	return nil
}

// recordInventoryCoverage persists, per kind this snapshot declares, the raw fact that sess's
// agent reported it at this generation — see migration 029 and docs/features/data-model.md
// "Inventory completeness". This records the claim itself, not whether it was cluster-wide
// authoritative (a services/configs/secrets kind from a non-leader or not-yet-confirmed session):
// that distinction belongs to whatever later reads this table alongside the same session/authority
// bookkeeping, not to the write path — recording the raw claim here keeps this step independent of
// clusterWideKindsStep's own decision. Best-effort: a failure here must not undo the inventory
// data the steps above already applied, so it logs and continues rather than returning an error.
func (hub *Hub) recordInventoryCoverage(
	ctx context.Context,
	sess *session,
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
) {
	for kind := range kinds {
		// Same resolution the prune/membership gates use — see kindComplete for why a missing
		// entry in a non-nil map is false while a nil map is true.
		complete := kindComplete(payload, kind)

		err := hub.queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
			AgentID:     sess.agentID,
			Kind:        string(kind),
			SessionID:   sess.sessionID,
			Generation:  payload.Generation,
			Complete:    complete,
			CollectedAt: payload.CollectedAt,
		})
		if err != nil {
			logger.L().Warn("record inventory coverage failed",
				slog.String("agent_id", sess.agentID),
				slog.String("kind", string(kind)),
				slog.String("err", err.Error()),
			)
		}
	}
}

// clusterWideArrayKeys maps each InventoryKind whose absence-based prune tombstones to its
// InventorySnapshotPayload JSON field name — see validateClusterWideArraysPresent. Networks are
// here for their swarm-scoped half: a confirmed leader's network list prunes and permanently
// tombstones every swarm-scoped network it omits (PruneSwarmNetworksNotIn).
var clusterWideArrayKeys = map[wire.InventoryKind]string{
	wire.KindService: "services",
	wire.KindConfig:  "configs",
	wire.KindSecret:  "secrets",
	wire.KindNetwork: "networks",
}

// validateClusterWideArraysPresent rejects a snapshot that declares a cluster-wide kind
// authoritative (kinds[...]) without actually including that kind's array in the raw JSON
// payload. Go's JSON decoding cannot tell an omitted or explicit-null field apart from a
// genuinely empty []: InventorySnapshotPayload.Services (and Configs/Secrets/Networks) decode to a nil
// slice either way, and a nil slice applied as an authoritative keep-list prunes — and
// permanently tombstones, see resource_tombstones — every existing row of that kind. A real agent
// never sends this combination (collector.go always includes the array, even empty, for any kind
// it lists in Kinds), so this only ever matters for a malformed or malicious message; rejecting
// the whole snapshot rather than guessing which part to trust is the only safe choice.
func validateClusterWideArraysPresent(rawPayload []byte, kinds map[wire.InventoryKind]bool) error {
	anyDeclared := false

	for kind := range clusterWideArrayKeys {
		if kinds[kind] {
			anyDeclared = true

			break
		}
	}

	if !anyDeclared {
		return nil
	}

	var raw map[string]json.RawMessage

	err := json.Unmarshal(rawPayload, &raw)
	if err != nil {
		return fmt.Errorf("inventory snapshot: re-parse for presence check: %w", err)
	}

	for kind, key := range clusterWideArrayKeys {
		if !kinds[kind] {
			continue
		}

		value, present := raw[key]
		if !present || string(value) == "null" {
			return fmt.Errorf(
				"inventory snapshot: kind %q, field %q: %w",
				kind, key, errClusterWideArrayMissing,
			)
		}
	}

	return nil
}

// handleInventoryDelta applies an incremental inventory.delta message: today agents only ever
// send removals (Upsert is reserved for a future delta-collector path), so this evicts the named
// rows and reports the resource-specific status_changed event alongside inventory.updated.
func (hub *Hub) handleInventoryDelta(ctx context.Context, sess *session, env *wire.Envelope) error {
	var payload wire.InventoryDeltaPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		return fmt.Errorf("unmarshal inventory delta: %w", err)
	}

	for _, item := range payload.Remove {
		switch item.Kind {
		case wire.KindContainer:
			err = hub.queries.DeleteContainerByID(ctx, item.ID)
			if err == nil {
				hub.publishContainerStatusChanged(item.ID, "removed", "")
			}
		case wire.KindNetwork:
			// Only a non-swarm network this agent owns. A swarm-scoped network's destroy event on
			// one node means its last task left that node, not that the network is gone; deleting
			// the row on it made the network vanish from the inventory, and answer 404 to a
			// removal, every time a task moved. It leaves through the confirmed leader's prune
			// instead (clusterWideKindsStep), so an older agent's delta for one is a no-op.
			err = hub.queries.DeleteLocalNetwork(ctx, item.ID, sess.agentID)
		case wire.KindVolume:
			err = hub.queries.DeleteVolumeByNameAndAgent(ctx, &db.DeleteVolumeByNameAndAgentParams{
				VolumeName: item.ID,
				AgentID:    sess.agentID,
			})
		case wire.KindService, wire.KindNode, wire.KindTask, wire.KindConfig, wire.KindSecret:
			// KindService is deliberately not handled here: services are cluster-wide (every
			// manager reports the same ones), so removing one needs the version/tombstone-guarded
			// path (PruneServicesNotIn / ResourceTombstoneBlocks) a delta's unconditional DELETE
			// has no way to participate in -- a delayed snapshot from a different manager could
			// otherwise resurrect it via a plain INSERT once the row is gone. The agent always
			// reports service removal through a full sendServiceUpdate snapshot instead (see
			// collector.go's ServiceEventType handling). The other kinds are simply not sent by
			// the agent's delta path today.
		}

		if err != nil {
			return fmt.Errorf("remove %s %q: %w", item.Kind, item.ID, err)
		}
	}

	if len(payload.Remove) > 0 {
		hub.publishInventoryUpdated()
	}

	return nil
}

// publishInventoryUpdated reports that an inventory collection cycle (snapshot or delta) has
// completed, so browser caches for services/nodes/containers can be invalidated.
func (hub *Hub) publishInventoryUpdated() {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{Type: eventbus.EventInventoryUpdated})
}

// publishContainerStatusChanged mirrors publishServiceUpdateStatus for plain container status
// transitions (running/exited/removed/...), which have no dedicated per-field tracking elsewhere.
func (hub *Hub) publishContainerStatusChanged(containerID, status, previousStatus string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventContainerStatusChanged,
		Payload: map[string]string{
			"containerId":            containerID,
			payloadKeyStatus:         status,
			payloadKeyPreviousStatus: previousStatus,
		},
	})
}

// publishServiceStatusChanged reports a service's replica-derived status transition, distinct
// from publishServiceUpdateStatus which tracks the Swarm rollout state machine.
func (hub *Hub) publishServiceStatusChanged(serviceID, name, status, previousStatus string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceStatusChanged,
		Payload: map[string]string{
			"serviceId":              serviceID,
			payloadKeyName:           name,
			payloadKeyStatus:         status,
			payloadKeyPreviousStatus: previousStatus,
		},
	})
}

// kindComplete reports whether payload's own report of kind should be trusted to prune or remove
// state (as opposed to merely upsert whatever records it did include) — see
// InventorySnapshotPayload.Completeness, whose contract this implements exactly: "A kind present in
// Kinds but absent (or false) here means the agent attempted to report it but its own collection
// did not fully succeed."
//
// So a missing entry in a map the agent *did* send resolves to false, not true. Only a wholly nil
// map — an agent predating this field, which never reports completeness for anything — defaults to
// true, for backward compatibility. Treating a missing entry in a present map as complete would let
// a malformed or partially-populated map re-enable exactly the destructive prune and
// membership-removal paths this gate exists to suppress.
//
// This is the single resolution used by every consumer, the prune/membership gates and
// recordInventoryCoverage alike: persisting a kind as incomplete coverage while simultaneously
// letting it prune would be the same fact answered two different ways.
func kindComplete(payload *wire.InventorySnapshotPayload, kind wire.InventoryKind) bool {
	if payload.Completeness == nil {
		return true
	}

	return payload.Completeness[kind]
}

type snapshotStep func(ctx context.Context, agentID string) error

// snapshotSteps returns upsert steps in FK-safe order: parent rows must exist
// before referencing rows. tasks.service_id FK requires services before tasks;
// tasks.node_id FK requires nodes before tasks.
//
// sess identifies the reporting connection for the cluster-wide (services/configs/secrets, and the
// swarm-network prune) step — see clusterWideKindsStep and decideClusterWideAuthorityLocked; a
// non-authoritative snapshot's items for those three kinds are dropped entirely rather than merely
// having their prune skipped,
// since Runhold only trusts the confirmed Swarm leader to mutate cluster-wide inventory at all —
// see InventorySnapshotPayload.IsLeader.
func (hub *Hub) snapshotSteps(
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
	sess *session,
) []snapshotStep {
	// Populated by the first step below, before the services step upserts anything, and read by
	// the tasks step once it finishes upserting — see captureServiceReplicaSnapshot and
	// publishTaskDrivenServiceReplicaChanges for why a service's replica-count status_changed
	// event can only be correctly detected after this snapshot's own task upserts complete.
	serviceReplicaBefore := make(map[string]*db.Service, len(payload.Services))

	// Populated by the cluster-wide step below (services/configs/secrets) with whichever service
	// IDs actually exist in the database afterward — not merely whichever this payload listed —
	// and read by the tasks step for FK scrubbing. See clusterWideKindsStep's doc for why the
	// distinction matters: a rejected (non-authoritative) service record must not count as known.
	knownServiceIDs := make(map[string]bool, len(payload.Services))

	return []snapshotStep{
		func(ctx context.Context, _ string) error {
			return hub.captureServiceReplicaSnapshot(ctx, payload, serviceReplicaBefore)
		},
		func(ctx context.Context, _ string) error {
			for idx := range payload.Nodes {
				err := hub.upsertNode(ctx, &payload.Nodes[idx])
				if err != nil {
					return err
				}
			}

			return nil
		},
		hub.clusterWideKindsStep(payload, kinds, sess, knownServiceIDs),
		func(ctx context.Context, agentID string) error {
			// Checked against every persisted node, not merely this payload's own Nodes list: a
			// node that departed the Swarm node list stays a retained row (removed_at set, never
			// deleted — see docs/features/data-model.md "Inventory completeness" and migration
			// 029), and the tasks.node_id FK only requires the row to exist, not that it's a
			// current member. Membership governs coverage, not existence — scrubbing a
			// departed-but-retained node's ID here would silently lose it from the task even
			// though the FK it exists purely to satisfy is still perfectly satisfiable.
			persistedNodes, err := hub.queries.ListNodes(ctx)
			if err != nil {
				return fmt.Errorf("list nodes for task FK scrub: %w", err)
			}

			knownNodeIDs := make(map[string]bool, len(persistedNodes))
			for idx := range persistedNodes {
				knownNodeIDs[persistedNodes[idx].NodeID] = true
			}

			for idx := range payload.Tasks {
				task := payload.Tasks[idx]

				// A task can reference a service that no longer exists by the time it's collected
				// (Swarm retains a removed service's shutdown tasks briefly, and there's a TOCTOU
				// gap between listing services and tasks). The FK requires the parent row to
				// exist, so scrub dangling references rather than aborting the whole snapshot:
				// losing containers/networks/etc. for one orphan task is worse than recording that
				// task with an unknown parent. Any caller sending Tasks must therefore also send
				// the full current Services alongside them (see collector.go sendTaskUpdate) —
				// otherwise every real reference looks dangling and gets wiped.
				if task.ServiceID != "" && !knownServiceIDs[task.ServiceID] {
					task.ServiceID = ""
				}

				if task.NodeID != "" && !knownNodeIDs[task.NodeID] {
					task.NodeID = ""
				}

				err := hub.store.UpsertTask(ctx, agentID, &task)
				if err != nil {
					return err //nolint:wrapcheck // the store's errors already name the task and the step
				}
			}

			return hub.publishTaskDrivenServiceReplicaChanges(ctx, serviceReplicaBefore)
		},
		inventorystore.UpsertAndPrune(
			payload.Containers,
			func(rec *wire.ContainerRecord) string { return rec.ContainerID },
			hub.upsertContainer,
			hub.queries.PruneContainersNotIn,
			"containers",
			kinds[wire.KindContainer] && kindComplete(payload, wire.KindContainer),
		),
		inventorystore.UpsertAndPrune(
			payload.Networks,
			func(rec *wire.NetworkRecord) string { return rec.NetworkID },
			hub.store.UpsertNetwork,
			// Local networks only: swarm-scoped rows are pruned in clusterWideKindsStep, under
			// the authority decision, since no one node's list is a complete list of them.
			hub.queries.PruneLocalNetworksNotIn,
			"networks",
			kinds[wire.KindNetwork] && kindComplete(payload, wire.KindNetwork),
		),
		inventorystore.UpsertAndPrune(
			payload.Volumes,
			func(rec *wire.VolumeRecord) string { return rec.VolumeName },
			hub.store.UpsertVolume,
			hub.queries.PruneVolumesNotIn,
			"volumes",
			kinds[wire.KindVolume] && kindComplete(payload, wire.KindVolume),
		),
		func(ctx context.Context, agentID string) error {
			return hub.markMountedVolumesUsed(ctx, agentID, payload)
		},
	}
}

// markMountedVolumesUsed stamps volumes.last_seen_used_at for every named volume this snapshot's
// containers mount — the evidence half of reclaim candidacy (migration 029, internal/consumers).
//
// Last of the snapshot steps on purpose: the volume rows it updates are written by the volumes step
// above, and a stamp aimed at a row that does not exist yet is silently lost. Ordering them this way
// means a volume first reported in the same snapshot as the container mounting it is stamped
// immediately rather than a collection cycle later.
//
// Snapshot-only, not delta: this feeds a threshold measured in days (default 30), so the collector's
// five-minute resync is ample resolution, and doing it per delta would multiply writes for no
// change in any answer. Best-effort per volume — a failed stamp is logged and the rest continue,
// since losing one cycle's "still in use" evidence must not abort applying the inventory itself.
//
// A container's mount is evidence of use whatever its state: a stopped container still holds the
// volume, and removing it out from under one would break it on next start.
func (hub *Hub) markMountedVolumesUsed(
	ctx context.Context,
	agentID string,
	payload *wire.InventorySnapshotPayload,
) error {
	// Controller observation time, deliberately NOT payload.CollectedAt: this feeds the idle half
	// of reclaim candidacy, and a skewed or delayed agent must not be able to backdate a volume it
	// is reporting as mounted right now past the idle threshold. MarkVolumeUsed additionally
	// refuses to move the stored value backwards.
	usedAt := time.Now().UTC().Format(time.RFC3339)

	seen := make(map[string]bool)

	for idx := range payload.Containers {
		for _, mnt := range payload.Containers[idx].Mounts {
			// Only `volume` mounts name a volume; bind and tmpfs mounts have no Name at all.
			if mnt.Name == "" || seen[mnt.Name] {
				continue
			}

			seen[mnt.Name] = true

			err := hub.queries.MarkVolumeUsed(ctx, mnt.Name, agentID, usedAt)
			if err != nil {
				logger.L().Warn("mark volume used failed",
					slog.String("agent_id", agentID),
					slog.String("volume", mnt.Name),
					slog.String("err", err.Error()),
				)
			}
		}
	}

	return nil
}

// upsertService writes a service record and, once the write has committed, publishes the
// update-state transition it recorded. Replica-count status_changed events are not published here:
// see publishTaskDrivenServiceReplicaChanges.
func (hub *Hub) upsertService(ctx context.Context, agentID string, rec *wire.ServiceRecord) error {
	result, err := hub.store.UpsertService(ctx, agentID, rec)
	if err != nil {
		return err //nolint:wrapcheck // the store's errors already name the service and the step
	}

	if result.Transitioned {
		hub.publishServiceUpdateStatus(rec, result.PreviousUpdateState)
	}

	return nil
}

// upsertContainer writes a container record and publishes its status change, if it had one.
func (hub *Hub) upsertContainer(
	ctx context.Context,
	agentID string,
	rec *wire.ContainerRecord,
) error {
	result, err := hub.store.UpsertContainer(ctx, agentID, rec)
	if err != nil {
		return err //nolint:wrapcheck // the store's errors already name the container and the step
	}

	if result.PreviousStatus != "" && result.PreviousStatus != rec.Status {
		hub.publishContainerStatusChanged(rec.ContainerID, rec.Status, result.PreviousStatus)
	}

	return nil
}

// upsertNode writes a node record and publishes its Swarm status change, if it had one. A write the
// collected_at guard skipped as stale publishes nothing: the persisted state already reflects the
// newer snapshot.
func (hub *Hub) upsertNode(ctx context.Context, rec *wire.NodeRecord) error {
	result, err := hub.store.UpsertNode(ctx, rec)
	if err != nil {
		return err //nolint:wrapcheck // the store's errors already name the node and the step
	}

	if result.Written && result.PreviousStatus != "" && result.PreviousStatus != rec.Status {
		hub.publishNodeStatus(rec.NodeID, result.PreviousStatus, rec.Status)
	}

	return nil
}

// captureServiceReplicaSnapshot records each service's current, live (task-derived)
// replicas_running before this snapshot's task upserts run, keyed by service_id — see
// publishTaskDrivenServiceReplicaChanges for why. No-op when the payload carries no tasks
// (nothing will change), so a task-less service-only or container-only snapshot doesn't pay for
// a GetServiceByID round trip per service for no reason.
func (hub *Hub) captureServiceReplicaSnapshot(
	ctx context.Context,
	payload *wire.InventorySnapshotPayload,
	before map[string]*db.Service,
) error {
	if len(payload.Tasks) == 0 {
		return nil
	}

	for idx := range payload.Services {
		serviceID := payload.Services[idx].ServiceID

		svc, err := hub.queries.GetServiceByID(ctx, serviceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}

			return fmt.Errorf("get service %q for replica snapshot: %w", serviceID, err)
		}

		before[serviceID] = svc
	}

	return nil
}

// publishTaskDrivenServiceReplicaChanges compares each service's live (task-derived)
// replicas_running against the pre-task-upsert snapshot captureServiceReplicaSnapshot took, and
// publishes status_changed for any that differ. This is the only reliable point to detect a
// replica-count change caused by tasks transitioning within the same snapshot as their owning
// service: the services step runs before this one (snapshotSteps), so a task going e.g. running
// -> failed in this same payload isn't reflected in replicas_running (derived live from the
// tasks table, not the stale value the agent's own Docker service-status aggregate reported)
// until this tasks step's own upserts commit.
func (hub *Hub) publishTaskDrivenServiceReplicaChanges(
	ctx context.Context,
	before map[string]*db.Service,
) error {
	for serviceID, beforeSvc := range before {
		afterSvc, err := hub.queries.GetServiceByID(ctx, serviceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue // pruned within this same snapshot cycle; nothing to publish
			}

			return fmt.Errorf("get service %q for replica comparison: %w", serviceID, err)
		}

		if beforeSvc.ReplicasRunning.Int64 == afterSvc.ReplicasRunning.Int64 {
			continue
		}

		hub.publishServiceStatusChanged(
			serviceID,
			afterSvc.Name,
			strconv.FormatInt(
				afterSvc.ReplicasRunning.Int64,
				10,
			)+"/"+strconv.FormatInt(
				afterSvc.ReplicasDesired.Int64,
				10,
			),
			strconv.FormatInt(
				beforeSvc.ReplicasRunning.Int64,
				10,
			)+"/"+strconv.FormatInt(
				beforeSvc.ReplicasDesired.Int64,
				10,
			),
		)
	}

	return nil
}

// publishServiceUpdateStatus reports a service's swarm.UpdateStatus.State transition so the
// notifier can detect update.failed/rolled_back (notifications.md); mirrors publishNodeStatus.
func (hub *Hub) publishServiceUpdateStatus(rec *wire.ServiceRecord, previousState string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId":     rec.ServiceID,
			payloadKeyName:  rec.Name,
			"state":         rec.UpdateState,
			"previousState": previousState,
			"message":       rec.UpdateMessage,
		},
	})
}

// publishNodeStatus announces a Swarm node status transition (ready/down/disconnected/unknown —
// Docker's own NodeState, collected from inventory) so internal/notify can raise node.unhealthy.
// This is distinct from publishAgentStatus, which reports the agent WS connection / local Docker
// daemon health, not Swarm's view of the node (notifications.md "node.unhealthy").
func (hub *Hub) publishNodeStatus(nodeID, previousStatus, status string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventNodeStatusChanged,
		Payload: map[string]string{
			"nodeId": nodeID, payloadKeyStatus: status, payloadKeyPreviousStatus: previousStatus,
		},
	})
}
