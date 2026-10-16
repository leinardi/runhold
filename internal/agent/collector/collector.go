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

// Package collector builds Docker inventory snapshots and delta events for the agent.
package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/moby/moby/api/types/events"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const defaultResyncInterval = 5 * time.Minute

// Backoff between failed attempts to establish a session baseline -- a subscription plus the
// initial snapshot. The same constants the transport reconnects with: an engine that answers Info
// but fails a list would otherwise be asked for a full snapshot in a tight loop.
const (
	baselineBackoffMin = 1 * time.Second
	baselineBackoffMax = 60 * time.Second
)

// errDockerUnavailable is collectAndSend's answer when the probe says the daemon is unreachable.
var errDockerUnavailable = errors.New("docker is unavailable")

// errSnapshotBuild marks a snapshot that could not be built, as opposed to one that could not be
// sent.
var errSnapshotBuild = errors.New("build snapshot")

// errSubscription is a Docker events subscription that failed as it was being established.
var errSubscription = errors.New("docker events subscription failed")

// dockerAPI is the dockerclient.Client subset the collector reads through. An interface so the
// ordering of a session's first reads -- subscribe, then snapshot -- can be tested without a daemon.
type dockerAPI interface {
	Subscribe(ctx context.Context) (<-chan events.Message, <-chan error)
	ListContainers(ctx context.Context) ([]dockerclient.ContainerInfo, error)
	ListNetworks(ctx context.Context) ([]dockerclient.NetworkInfo, error)
	ListVolumes(ctx context.Context) ([]dockerclient.VolumeInfo, error)
	ListServices(ctx context.Context) ([]dockerclient.ServiceInfo, error)
	ListTasks(ctx context.Context) ([]dockerclient.TaskInfo, error)
	ListConfigs(ctx context.Context) ([]dockerclient.ConfigInfo, error)
	ListSecrets(ctx context.Context) ([]dockerclient.SecretInfo, error)
	NodeList(ctx context.Context) ([]dockerclient.NodeInfo, error)
}

// snapshotNow returns the current collection-cycle timestamp, stamped once per
// InventorySnapshotPayload sent by this collector (see InventorySnapshotPayload.CollectedAt).
func snapshotNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// SendFn delivers a wire message to the controller. Returns an error if the
// connection is broken; callers should stop the collector loop on error.
type SendFn func(msgType wire.MessageType, payload any) error

// Collector builds inventory snapshots and delta events from the local Docker engine.
type Collector struct {
	docker         dockerAPI
	probe          *dockerhealth.Probe
	resyncInterval time.Duration
	refreshCh      chan struct{}
	// probeSnapshot reads the probe's current snapshot, for the agent's Swarm identity. nil means
	// probe.Snapshot; a test sets it to a probe whose answer changes between reads.
	probeSnapshot func() dockerhealth.Snapshot
	// statfs reads the filesystem holding Docker's data root, for disk telemetry. Held as a field
	// rather than called directly so the case that matters -- an agent in a container that cannot
	// see the host's data root -- is testable without arranging an unreadable path.
	statfs statfsFunc
	// diskUsage answers what a prune would free. It is coll.docker behind an interface so a sample
	// can be exercised without a Docker daemon; nothing else assigns it.
	diskUsage diskUsageReader
	// volumes is the volume figure carried between disk samples; see heldVolumes.
	volumes heldVolumes
	// now is the clock disk samples are stamped and aged with, injected like statfs.
	now func() time.Time
	// baselineBackoff is the first wait after a failed baseline, doubling to baselineBackoffMax.
	// A field so a test can shorten it.
	baselineBackoff time.Duration
	// generation is InventorySnapshotPayload.Generation's source: reset to 0 once per Run call
	// (internal/transport/agent.Client launches a fresh Run per WebSocket session — see
	// docs/features/data-model.md "Inventory completeness") and incremented once per snapshot
	// sent, so it stays monotonic within that one session regardless of which goroutine sends.
	generation atomic.Int64
}

// New creates a Collector. probe is used to gate snapshot emission and is where every collection
// reads the agent's own Swarm identity.
func New(docker *dockerclient.Client, probe *dockerhealth.Probe) *Collector {
	return &Collector{
		docker:          docker,
		probe:           probe,
		resyncInterval:  defaultResyncInterval,
		refreshCh:       make(chan struct{}, 1),
		statfs:          statfsPath,
		diskUsage:       docker,
		volumes:         heldVolumes{interval: defaultVolumeInterval},
		now:             time.Now,
		baselineBackoff: baselineBackoffMin,
	}
}

// TriggerRefresh schedules an immediate full snapshot. Non-blocking; silently drops
// the request if one is already pending.
func (coll *Collector) TriggerRefresh() {
	select {
	case coll.refreshCh <- struct{}{}:
	default:
	}
}

// Run collects inventory until ctx is canceled. Each iteration waits for the Docker daemon to
// become available, subscribes to Docker events, and only then builds and sends a full snapshot,
// before handling events as incremental deltas and periodically re-sending a full snapshot to
// correct any drift.
//
// Subscribing first is what closes the gap between the snapshot's reads and the subscription: an
// event raised while the snapshot is built waits in the stream -- the SDK returns from Events only
// once the daemon has answered -- and is handled afterwards, re-listing its kind at state at least as
// new as the snapshot's. It is not a retention guarantee: the stream is unbuffered, so while a
// snapshot or any event handler runs, events wait in the daemon's bounded buffer and can be dropped
// under sustained churn, exactly as they can in the event loop at any other time. The periodic
// resync is the backstop for both.
//
// Everything an iteration starts runs under its own context, canceled whenever the iteration ends,
// so no stream outlives the iteration that opened it. A failed baseline -- a subscription that
// failed at once, or a snapshot that could not be built or sent -- backs off from
// baselineBackoffMin doubling to baselineBackoffMax before trying again.
//
// When the daemon becomes unreachable mid-session, Run pauses and waits for
// recovery rather than sending empty snapshots (which would prune all inventory
// rows on the controller side).
func (coll *Collector) Run(ctx context.Context, sendFn SendFn) {
	coll.generation.Store(0)

	backoff := coll.baselineBackoff

	for {
		// Block until Docker daemon is reachable (probe retries with backoff).
		_, ok := coll.probe.WaitAvailable(ctx)
		if !ok {
			return // ctx canceled
		}

		baselined := coll.runIteration(ctx, sendFn)

		if ctx.Err() != nil {
			return
		}

		if baselined {
			// Docker events stream disconnected; loop back to WaitAvailable. If the daemon is
			// still up, WaitAvailable returns immediately and we resubscribe. If it went down, we
			// wait for recovery.
			backoff = coll.baselineBackoff

			continue
		}

		if !sleepCtx(ctx, backoff) {
			return
		}

		backoff = min(backoff*2, baselineBackoffMax)
	}
}

// runIteration is one session iteration: subscribe, send the baseline snapshot, then handle events
// until the stream ends. It reports whether a baseline was established; false means the caller
// backs off before the next attempt.
func (coll *Collector) runIteration(ctx context.Context, sendFn SendFn) bool {
	iterCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	eventCh, errCh := coll.docker.Subscribe(iterCtx)

	err := establishedSubscription(errCh)
	if err == nil {
		err = coll.collectAndSend(iterCtx, sendFn)
	}

	if err != nil {
		cancel()

		if ctx.Err() != nil {
			return false
		}

		logger.L().Warn("session baseline failed", slog.String("err", err.Error()))

		// The daemon may be what failed; a fresh probe keeps WaitAvailable from answering with a
		// stale "available".
		coll.probe.Recheck(ctx)

		return false
	}

	ticker := time.NewTicker(coll.resyncInterval)
	defer ticker.Stop()

	coll.runEvents(iterCtx, ticker, eventCh, errCh, sendFn)

	return true
}

// establishedSubscription reports an error the SDK already delivered for a subscription that
// failed to establish. The SDK reports that asynchronously, so one arriving a moment later is read
// by runEvents first thing instead -- one wasted snapshot, never a session that believes it has a
// stream it lacks.
func establishedSubscription(errCh <-chan error) error {
	select {
	case err, ok := <-errCh:
		if !ok {
			return errSubscription
		}

		return fmt.Errorf("%w: %w", errSubscription, err)
	default:
		return nil
	}
}

// sleepCtx waits for delay, returning false when ctx ended first.
func sleepCtx(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// identity reads the agent's own Swarm node ID and manager role from the probe's current snapshot.
// ok is false when Docker is unavailable or the probe has no engine info, and a caller then takes the
// unreachable-daemon path rather than collecting under an empty node ID.
//
// Read once per collection, by the entry point only, and passed down: the probe refreshes Info on
// every poll, so a Swarm join, leave, promotion or demotion is reflected by the next collection --
// at once when a Docker event triggers one, otherwise at the next resync, so at most one resync
// interval plus one probe interval later. One read per build is what keeps a build from mixing two
// identities: the kinds it claims, the nodes it lists and the node ID it stamps on containers.
func (coll *Collector) identity() (nodeID string, manager, ok bool) {
	read := coll.probeSnapshot
	if read == nil {
		read = coll.probe.Snapshot
	}

	snap := read()
	if !snap.Available || snap.Info == nil {
		return "", false, false
	}

	return snap.Info.SwarmNodeID, snap.Info.SwarmRole == "manager", true
}

// nextGeneration returns the next value for InventorySnapshotPayload.Generation — see the
// Collector.generation field doc.
func (coll *Collector) nextGeneration() int64 {
	return coll.generation.Add(1)
}

// completenessFor reports every kind in kinds as completely collected — every call site
// constructs its payload only after that cycle's own collection already succeeded (an error
// returns before reaching sendFn), so a snapshot that made it this far always has full coverage
// of the kinds it declares. See InventorySnapshotPayload.Completeness.
func completenessFor(kinds ...wire.InventoryKind) map[wire.InventoryKind]bool {
	completeness := make(map[wire.InventoryKind]bool, len(kinds))
	for _, kind := range kinds {
		completeness[kind] = true
	}

	return completeness
}

// runEvents drives the incremental event loop. It returns when the Docker
// events subscription disconnects or ctx is canceled.
func (coll *Collector) runEvents(
	ctx context.Context,
	ticker *time.Ticker,
	eventCh <-chan events.Message,
	errCh <-chan error,
	sendFn SendFn,
) {
	log := logger.L()

	for {
		select {
		case <-ctx.Done():
			return
		case evErr, ok := <-errCh:
			if !ok {
				// Subscription closed (daemon connection dropped); resubscribe.
				coll.probe.Recheck(ctx)

				return
			}

			log.Warn("docker events disconnected", slog.String("err", evErr.Error()))
			// Force an immediate probe re-poll so WaitAvailable won't unblock
			// with a stale "available" snapshot if the daemon just went away.
			coll.probe.Recheck(ctx)

			return // outer loop calls WaitAvailable before resubscribing
		case msg, ok := <-eventCh:
			if !ok {
				coll.probe.Recheck(ctx)

				return
			}

			coll.handleEvent(ctx, &msg, sendFn)
		case <-coll.refreshCh:
			err := coll.sendSnapshot(ctx, sendFn)
			if err != nil {
				log.Warn("refresh snapshot failed", slog.String("err", err.Error()))
			}
		case <-ticker.C:
			err := coll.sendSnapshot(ctx, sendFn)
			if err != nil {
				log.Warn("periodic snapshot failed", slog.String("err", err.Error()))
			}
		}
	}
}

// sendSnapshot is the periodic and on-demand snapshot. An unreachable daemon and a snapshot that
// could not be built are logged and skipped -- the event loop carries on and the next resync tries
// again -- and only a failed send is returned.
func (coll *Collector) sendSnapshot(ctx context.Context, sendFn SendFn) error {
	err := coll.collectAndSend(ctx, sendFn)

	switch {
	case err == nil, errors.Is(err, errDockerUnavailable):
		return nil
	case errors.Is(err, errSnapshotBuild):
		// At least one kind-list failed. Skip this send to avoid a partial
		// snapshot pruning inventory rows the daemon can no longer serve.
		logger.L().
			Warn("snapshot skipped: one or more kind-lists failed", slog.String("err", err.Error()))

		return nil
	default:
		return err
	}
}

// collectAndSend builds a full snapshot and sends it, and says so when it could not: an unreachable
// daemon (errDockerUnavailable), a failed build (errSnapshotBuild) and a failed send are all errors.
// Run's baseline uses this strict form, because a session that enters event processing must have a
// baseline to apply events to.
func (coll *Collector) collectAndSend(ctx context.Context, sendFn SendFn) error {
	snapshot, err := coll.buildFullSnapshot(ctx)
	if errors.Is(err, errDockerUnavailable) {
		return errDockerUnavailable
	}

	if err != nil {
		return fmt.Errorf("%w: %w", errSnapshotBuild, err)
	}

	return sendFn(wire.TypeInventorySnapshot, snapshot)
}

func (coll *Collector) handleEvent(ctx context.Context, msg *events.Message, sendFn SendFn) {
	// First, before anything else this function does: an exec changes nothing the inventory
	// records, and a health-checked container emits three of them per probe. Returning here means
	// no wire message, no container list — which inspects every container on the host — and no
	// task refresh. See isExecAction for why the drop is not a daemon-side event filter, and
	// note that health_status deliberately takes the full path below: it changes the container's
	// health and feeds the service timeline.
	if isExecAction(msg.Action) {
		return
	}

	log := logger.L()

	// Forward the raw event first: the inventory refresh below reports current state, which
	// cannot reconstruct the individual transition the timeline needs.
	forwardDockerEvent(msg, sendFn)

	isRemove := msg.Action == events.ActionDestroy || msg.Action == events.ActionRemove

	switch msg.Type {
	case events.ContainerEventType:
		if isRemove {
			sendDeltaRemove(sendFn, wire.KindContainer, msg.Actor.ID)

			return
		}

		err := coll.sendContainerUpdate(ctx, sendFn)
		if err != nil {
			log.Warn("container update failed", slog.String("err", err.Error()))
		}

		// A task's own container is what actually emits daemon events (there is no
		// TaskEventType) — a container die/start is often the first-known sign a task just
		// failed or started. Refresh tasks here too so failed-task forensics don't wait for
		// the periodic snapshot (up to resyncInterval, default 5m).
		coll.sendTaskUpdateBestEffort(ctx, sendFn)
	case events.ServiceEventType:
		// Unlike containers/volumes (agent-owned, no cross-manager race), services are
		// cluster-wide -- every manager reports the same ones, and pruning them is guarded by
		// version/tombstone checks a delta-remove has no way to participate in: a delta-remove
		// is a plain, unconditional DELETE with no cutoff and no tombstone, so a delayed
		// snapshot from a different manager that still lists this service would resurrect it
		// via a plain INSERT once the row is gone (see migration 027 and
		// PruneServicesNotIn/ResourceTombstoneBlocks). Removals therefore always go through the
		// same authoritative, version/tombstone-protected path as any other service update: a
		// full current service list, which naturally excludes the one that was just removed.
		err := coll.sendServiceUpdate(ctx, sendFn)
		if err != nil {
			log.Warn("service update failed", slog.String("err", err.Error()))
		}

		coll.sendTaskUpdateBestEffort(ctx, sendFn)
	case events.NetworkEventType:
		// A removal is reported as a full list as well, never as a delta. A swarm-scoped network
		// is one cluster-wide object: its destroy event on this node means only that its last task
		// here has gone, and the controller must hear "this node no longer lists it", not "it is
		// gone" — which only the confirmed leader's list can say. A node-local network the list no
		// longer carries is pruned from it on the controller exactly as the delta removed it.
		err := coll.sendNetworkUpdate(ctx, sendFn)
		if err != nil {
			log.Warn("network update failed", slog.String("err", err.Error()))
		}
	case events.VolumeEventType:
		if isRemove {
			sendDeltaRemove(sendFn, wire.KindVolume, msg.Actor.ID)

			return
		}

		err := coll.sendVolumeUpdate(ctx, sendFn)
		if err != nil {
			log.Warn("volume update failed", slog.String("err", err.Error()))
		}
	case events.BuilderEventType,
		events.ConfigEventType,
		events.DaemonEventType,
		events.ImageEventType,
		events.NodeEventType,
		events.PluginEventType,
		events.SecretEventType:
		// Not delta-tracked; these resource kinds are refreshed via periodic snapshots.
	}
}

func sendDeltaRemove(sendFn SendFn, kind wire.InventoryKind, resourceID string) {
	log := logger.L()

	delta := &wire.InventoryDeltaPayload{
		Remove: []wire.DeltaItem{{Kind: kind, ID: resourceID}},
	}

	err := sendFn(wire.TypeInventoryDelta, delta)
	if err != nil {
		log.Warn("send delta remove failed",
			slog.String("kind", string(kind)),
			slog.String("id", resourceID),
			slog.String("err", err.Error()),
		)
	}
}

func (coll *Collector) sendContainerUpdate(ctx context.Context, sendFn SendFn) error {
	// Stamped before the List call, not after: the timestamp must represent the start of this
	// observation window, so any change that lands during or after ListContainers is guaranteed
	// to show up with a strictly later collectedAt in a subsequent snapshot. Stamping after the
	// list would let a slow List call's stale result claim a too-recent epoch, letting it
	// wrongly out-prune a genuinely fresher write that landed while this call was in flight.
	collectedAt := snapshotNow()

	nodeID, _, ok := coll.identity()
	if !ok {
		return errDockerUnavailable
	}

	containers, err := coll.docker.ListContainers(ctx)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}

	records := make([]wire.ContainerRecord, 0, len(containers))

	for idx := range containers {
		records = append(records, containerInfoToRecord(&containers[idx], nodeID))
	}

	err = sendFn(wire.TypeInventorySnapshot, &wire.InventorySnapshotPayload{
		CollectedAt:  collectedAt,
		Generation:   coll.nextGeneration(),
		Kinds:        []wire.InventoryKind{wire.KindContainer},
		Completeness: completenessFor(wire.KindContainer),
		Containers:   records,
	})
	if err != nil {
		return err
	}

	return nil
}

// isSwarmLeader reports whether this manager currently observes itself as the Swarm cluster's
// raft leader (see InventorySnapshotPayload.IsLeader for why this — not any per-object or
// cluster-object version — is the authority signal the controller trusts for pruning cluster-wide
// kinds). Any failure to determine this, including simply not finding this node's own ID in the
// list, fails closed to false: an agent that cannot prove its own leadership must never claim it,
// since the controller treats IsLeader as license to mutate cluster-wide inventory. Unlike the
// version-cutoff fallback this replaces, failing closed here only risks this cycle's cluster-wide
// data going stale (the controller simply ignores the snapshot for services/configs/secrets) —
// never a false deletion or a false acceptance of stale data.
//
// Callers that go on to collect services/tasks/configs/secrets after checking this call it again
// once collection finishes and require both results to agree before reporting IsLeader=true:
// leadership can change while the intervening Docker List* calls are in flight (more so for
// buildFullSnapshot's full sequential collection than for a single-kind refresh), and a leader
// claim sampled only at the start would let the hub trust an absence this manager no longer has
// the standing to report by the time the snapshot is actually sent. This narrows, but cannot fully
// close, the race — the daemon's own view of who is leader can itself lag a real election by a
// moment — which is why the hub does not treat a single claim as final either (see
// internal/transport/hub.decideClusterWideAuthorityLocked).
func (coll *Collector) isSwarmLeader(ctx context.Context, nodeID string) bool {
	nodes, err := coll.docker.NodeList(ctx)
	if err != nil {
		logger.L().Warn("swarm leader check failed", slog.String("err", err.Error()))

		return false
	}

	for idx := range nodes {
		if nodes[idx].NodeID == nodeID {
			return nodes[idx].ManagerStatus == "leader"
		}
	}

	return false
}

func (coll *Collector) sendServiceUpdate(ctx context.Context, sendFn SendFn) error {
	nodeID, manager, ok := coll.identity()
	if !ok {
		return errDockerUnavailable
	}

	if !manager {
		return nil
	}

	// See sendContainerUpdate for why this is stamped before the list call.
	collectedAt := snapshotNow()
	isLeaderBefore := coll.isSwarmLeader(ctx, nodeID)

	services, err := coll.docker.ListServices(ctx)
	if err != nil {
		return fmt.Errorf("list services: %w", err)
	}

	// Re-checked after the list call: leadership can change mid-collection, and a stale "yes"
	// sampled only before the list ran would let the hub trust an absence this manager no longer
	// has the standing to report. Both checks must agree — see isSwarmLeader.
	isLeader := isLeaderBefore && coll.isSwarmLeader(ctx, nodeID)

	records := make([]wire.ServiceRecord, 0, len(services))

	for idx := range services {
		records = append(records, serviceInfoToRecord(&services[idx]))
	}

	err = sendFn(wire.TypeInventorySnapshot, &wire.InventorySnapshotPayload{
		CollectedAt:  collectedAt,
		Generation:   coll.nextGeneration(),
		IsLeader:     isLeader,
		Kinds:        []wire.InventoryKind{wire.KindService},
		Completeness: completenessFor(wire.KindService),
		Services:     records,
	})
	if err != nil {
		return err
	}

	return nil
}

// sendTaskUpdateBestEffort refreshes the full task list on a worker-only-visible container
// event or a service event. It is "best effort" (logs rather than propagates) because it rides
// along an unrelated event's handling — a failure here must not stop the container/service
// update it's attached to from being reported.
func (coll *Collector) sendTaskUpdateBestEffort(ctx context.Context, sendFn SendFn) {
	err := coll.sendTaskUpdate(ctx, sendFn)
	if err != nil {
		logger.L().Warn("task update failed", slog.String("err", err.Error()))
	}
}

// sendTaskUpdate refreshes tasks together with the full current services and nodes lists. The
// hub scrubs a task's service_id/node_id FK against whatever services/nodes came in the *same*
// payload (hub.go snapshotSteps) — sending tasks alone would make every real reference look
// dangling and wipe it.
func (coll *Collector) sendTaskUpdate(ctx context.Context, sendFn SendFn) error {
	nodeID, manager, ok := coll.identity()
	if !ok {
		return errDockerUnavailable
	}

	if !manager {
		return nil
	}

	// One epoch shared by all three lists below, captured before any of them: see
	// sendContainerUpdate for why the stamp must precede observation, not follow it.
	collectedAt := snapshotNow()
	isLeaderBefore := coll.isSwarmLeader(ctx, nodeID)

	tasks, err := coll.docker.ListTasks(ctx)
	if err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}

	taskRecords := make([]wire.TaskRecord, 0, len(tasks))

	for idx := range tasks {
		taskRecords = append(taskRecords, taskInfoToRecord(&tasks[idx]))
	}

	services, err := coll.docker.ListServices(ctx)
	if err != nil {
		return fmt.Errorf("list services: %w", err)
	}

	serviceRecords := make([]wire.ServiceRecord, 0, len(services))

	for idx := range services {
		serviceRecords = append(serviceRecords, serviceInfoToRecord(&services[idx]))
	}

	nodes, err := coll.collectNodesAt(ctx, collectedAt, manager)
	if err != nil {
		return fmt.Errorf("nodes: %w", err)
	}

	// Re-checked after every list call above: see isSwarmLeader's doc.
	isLeader := isLeaderBefore && coll.isSwarmLeader(ctx, nodeID)

	err = sendFn(wire.TypeInventorySnapshot, &wire.InventorySnapshotPayload{
		CollectedAt: collectedAt,
		Generation:  coll.nextGeneration(),
		IsLeader:    isLeader,
		Kinds:       []wire.InventoryKind{wire.KindTask, wire.KindService, wire.KindNode},
		Completeness: completenessFor(
			wire.KindTask, wire.KindService, wire.KindNode,
		),
		Tasks:    taskRecords,
		Services: serviceRecords,
		Nodes:    nodes,
	})
	if err != nil {
		return err
	}

	return nil
}

// sendNetworkUpdate sends this node's full network list. On a manager the list also carries
// whether this node is the Swarm leader, sampled before and after the list call as
// sendServiceUpdate does: a manager lists every swarm-scoped network in the cluster, so the
// confirmed leader's list is the one the controller prunes swarm-scoped networks by, and the
// leadership it reports must hold for the whole of the list it vouches for. A worker, or a manager
// that cannot prove its leadership, reports IsLeader=false.
func (coll *Collector) sendNetworkUpdate(ctx context.Context, sendFn SendFn) error {
	nodeID, manager, ok := coll.identity()
	if !ok {
		return errDockerUnavailable
	}

	// See sendContainerUpdate for why this is stamped before the list call.
	collectedAt := snapshotNow()
	isLeaderBefore := manager && coll.isSwarmLeader(ctx, nodeID)

	networks, err := coll.docker.ListNetworks(ctx)
	if err != nil {
		return fmt.Errorf("list networks: %w", err)
	}

	// Re-checked after the list call, for the reason given in sendServiceUpdate.
	isLeader := isLeaderBefore && coll.isSwarmLeader(ctx, nodeID)

	records := make([]wire.NetworkRecord, 0, len(networks))

	for idx := range networks {
		records = append(records, networkInfoToRecord(&networks[idx]))
	}

	err = sendFn(wire.TypeInventorySnapshot, &wire.InventorySnapshotPayload{
		CollectedAt:  collectedAt,
		Generation:   coll.nextGeneration(),
		Kinds:        []wire.InventoryKind{wire.KindNetwork},
		Completeness: completenessFor(wire.KindNetwork),
		IsLeader:     isLeader,
		Networks:     records,
	})
	if err != nil {
		return err
	}

	return nil
}

func (coll *Collector) sendVolumeUpdate(ctx context.Context, sendFn SendFn) error {
	// See sendContainerUpdate for why this is stamped before the list call.
	collectedAt := snapshotNow()

	volumes, err := coll.docker.ListVolumes(ctx)
	if err != nil {
		return fmt.Errorf("list volumes: %w", err)
	}

	records := make([]wire.VolumeRecord, 0, len(volumes))

	for idx := range volumes {
		records = append(records, volumeInfoToRecord(&volumes[idx]))
	}

	err = sendFn(wire.TypeInventorySnapshot, &wire.InventorySnapshotPayload{
		CollectedAt:  collectedAt,
		Generation:   coll.nextGeneration(),
		Kinds:        []wire.InventoryKind{wire.KindVolume},
		Completeness: completenessFor(wire.KindVolume),
		Volumes:      records,
	})
	if err != nil {
		return err
	}

	return nil
}

func (coll *Collector) buildFullSnapshot(
	ctx context.Context,
) (*wire.InventorySnapshotPayload, error) {
	// Guard against sending an empty snapshot when the daemon is unreachable — an empty snapshot
	// would prune all inventory rows on the controller side. The same read is the build's one
	// identity: every kind claimed, node listed and container stamped below follows from it.
	nodeID, isManager, ok := coll.identity()
	if !ok {
		return nil, errDockerUnavailable
	}

	snap := &wire.InventorySnapshotPayload{
		CollectedAt: snapshotNow(),
		Generation:  coll.nextGeneration(),
		Kinds: []wire.InventoryKind{
			wire.KindContainer,
			wire.KindNetwork,
			wire.KindVolume,
		},
	}

	var isLeaderBefore bool

	if isManager {
		isLeaderBefore = coll.isSwarmLeader(ctx, nodeID)

		// KindNode is manager-only, not a base kind every agent advertises: collectNodesAt
		// returns nil for a worker (it has no Swarm node-list visibility at all), so a worker
		// declaring authority over KindNode would let the controller wrongly trust its empty
		// Nodes array as "no nodes" — see docs/features/data-model.md "Inventory completeness"
		// ("workers must not claim node-list authority").
		snap.Kinds = append(snap.Kinds,
			wire.KindNode,
			wire.KindService,
			wire.KindTask,
			wire.KindConfig,
			wire.KindSecret,
		)
	}

	// Every kind above is either fully collected or the whole snapshot is discarded by the caller
	// (sendSnapshot) without ever reaching sendFn — see completenessFor's doc — so this is safe to
	// set once, up front, from the final Kinds list rather than tracked per collection call below.
	snap.Completeness = completenessFor(snap.Kinds...)

	var errs []error

	nodes, err := coll.collectNodesAt(ctx, snap.CollectedAt, isManager)
	if err != nil {
		errs = append(errs, fmt.Errorf("nodes: %w", err))
	} else {
		snap.Nodes = nodes
	}

	containers, err := coll.docker.ListContainers(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("containers: %w", err))
	} else {
		snap.Containers = make([]wire.ContainerRecord, 0, len(containers))

		for idx := range containers {
			snap.Containers = append(
				snap.Containers,
				containerInfoToRecord(&containers[idx], nodeID),
			)
		}
	}

	networks, err := coll.docker.ListNetworks(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("networks: %w", err))
	} else {
		snap.Networks = make([]wire.NetworkRecord, 0, len(networks))

		for idx := range networks {
			snap.Networks = append(snap.Networks, networkInfoToRecord(&networks[idx]))
		}
	}

	volumes, err := coll.docker.ListVolumes(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("volumes: %w", err))
	} else {
		snap.Volumes = make([]wire.VolumeRecord, 0, len(volumes))

		for idx := range volumes {
			snap.Volumes = append(snap.Volumes, volumeInfoToRecord(&volumes[idx]))
		}
	}

	if isManager {
		mgrErr := coll.collectManagerResources(ctx, snap)
		if mgrErr != nil {
			errs = append(errs, mgrErr)
		}

		// Re-checked after collectManagerResources's List* calls: see isSwarmLeader's doc.
		snap.IsLeader = isLeaderBefore && coll.isSwarmLeader(ctx, nodeID)
	}

	return snap, errors.Join(errs...)
}

func (coll *Collector) collectNodesAt(
	ctx context.Context,
	collectedAt string,
	isManager bool,
) ([]wire.NodeRecord, error) {
	if !isManager {
		return nil, nil
	}

	nodeInfos, err := coll.docker.NodeList(ctx)
	if err != nil {
		return nil, fmt.Errorf("node list: %w", err)
	}

	records := make([]wire.NodeRecord, 0, len(nodeInfos))

	for idx := range nodeInfos {
		node := &nodeInfos[idx]
		records = append(records, wire.NodeRecord{
			NodeID:        node.NodeID,
			Hostname:      node.Hostname,
			Role:          node.Role,
			Availability:  node.Availability,
			Status:        node.Status,
			ManagerStatus: node.ManagerStatus,
			EngineVersion: node.EngineVersion,
			OS:            node.OS,
			Arch:          node.Arch,
			Addr:          node.Addr,
			Labels:        node.Labels,
			CPUCount:      node.CPUCount,
			MemBytes:      node.MemBytes,
			CollectedAt:   collectedAt,
			Version:       node.Version,
		})
	}

	return records, nil
}

func (coll *Collector) collectManagerResources(
	ctx context.Context,
	snap *wire.InventorySnapshotPayload,
) error {
	var errs []error

	services, err := coll.docker.ListServices(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("services: %w", err))
	} else {
		snap.Services = make([]wire.ServiceRecord, 0, len(services))

		for idx := range services {
			snap.Services = append(snap.Services, serviceInfoToRecord(&services[idx]))
		}
	}

	tasks, err := coll.docker.ListTasks(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("tasks: %w", err))
	} else {
		snap.Tasks = make([]wire.TaskRecord, 0, len(tasks))

		for idx := range tasks {
			snap.Tasks = append(snap.Tasks, taskInfoToRecord(&tasks[idx]))
		}
	}

	configs, err := coll.docker.ListConfigs(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("configs: %w", err))
	} else {
		snap.Configs = make([]wire.ConfigRecord, 0, len(configs))

		for idx := range configs {
			snap.Configs = append(snap.Configs, configInfoToRecord(&configs[idx]))
		}
	}

	secrets, err := coll.docker.ListSecrets(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("secrets: %w", err))
	} else {
		snap.Secrets = make([]wire.SecretRecord, 0, len(secrets))

		for idx := range secrets {
			snap.Secrets = append(snap.Secrets, secretInfoToRecord(&secrets[idx]))
		}
	}

	return errors.Join(errs...)
}

func containerInfoToRecord(
	info *dockerclient.ContainerInfo,
	selfNodeID string,
) wire.ContainerRecord {
	nodeID := info.NodeID
	if nodeID == "" {
		nodeID = selfNodeID
	}

	return wire.ContainerRecord{
		ContainerID:    info.ContainerID,
		Name:           info.Name,
		ImageRef:       info.ImageRef,
		ImageID:        info.ImageID,
		ImageDigest:    info.ImageDigest,
		RepoDigests:    info.RepoDigests,
		Status:         info.Status,
		HealthStatus:   info.HealthStatus,
		RestartCount:   info.RestartCount,
		StateKnown:     info.StateKnown,
		Ports:          info.Ports,
		Labels:         info.Labels,
		NodeID:         nodeID,
		ComposeProject: info.ComposeProject,
		ComposeService: info.ComposeService,
		SwarmTaskID:    info.SwarmTaskID,
		SwarmServiceID: info.SwarmServiceID,
		CreatedAt:      info.CreatedAt,
		StartedAt:      info.StartedAt,
		FinishedAt:     info.FinishedAt,
		CollectedAt:    info.CollectedAt,
		Networks:       objectRefsToWire(info.Networks),
		Mounts:         mountRefsToWire(info.Mounts),
		PlatformOS:     info.PlatformOS,
		PlatformArch:   info.PlatformArch,
		ExitCode:       info.ExitCode,
		OOMKilled:      info.OOMKilled,
		Error:          info.Error,
	}
}

// objectRefsToWire maps sanitized identity-only references onto their wire form. A nil input stays
// nil rather than becoming an empty slice: the receiver distinguishes "this agent does not report
// the field" from "reported, references nothing", and flattening the two would make a pre-2.1
// agent's silence look like a positive claim that nothing is attached.
func objectRefsToWire(refs []dockerclient.ObjectRef) []wire.ObjectRef {
	if refs == nil {
		return nil
	}

	out := make([]wire.ObjectRef, 0, len(refs))
	for idx := range refs {
		out = append(out, wire.ObjectRef{
			ID:     refs[idx].ID,
			Name:   refs[idx].Name,
			Target: refs[idx].Target,
		})
	}

	return out
}

// mountRefsToWire maps container mounts onto their wire form, preserving nil as nil for the same
// reason as objectRefsToWire.
func mountRefsToWire(refs []dockerclient.MountRef) []wire.MountRef {
	if refs == nil {
		return nil
	}

	out := make([]wire.MountRef, 0, len(refs))
	for idx := range refs {
		out = append(out, wire.MountRef{
			Type:        refs[idx].Type,
			Name:        refs[idx].Name,
			Destination: refs[idx].Destination,
			Driver:      refs[idx].Driver,
		})
	}

	return out
}

func serviceInfoToRecord(svc *dockerclient.ServiceInfo) wire.ServiceRecord {
	return wire.ServiceRecord{
		ServiceID:         svc.ServiceID,
		Name:              svc.Name,
		Mode:              svc.Mode,
		ReplicasDesired:   svc.ReplicasDesired,
		ReplicasRunning:   svc.ReplicasRunning,
		ImageRef:          svc.ImageRef,
		ImageDigest:       svc.ImageDigest,
		DeclaredImageRef:  svc.DeclaredImageRef,
		Stack:             svc.Stack,
		Ports:             svc.Ports,
		Labels:            svc.Labels,
		CollectedAt:       svc.CollectedAt,
		CreatedAt:         svc.CreatedAt,
		Version:           svc.Version,
		UpdateState:       svc.UpdateState,
		UpdateMessage:     svc.UpdateMessage,
		UpdateStartedAt:   svc.UpdateStartedAt,
		UpdateCompletedAt: svc.UpdateCompletedAt,
		PreviousImageRef:  svc.PreviousImageRef,
		NetworkRefs:       objectRefsToWire(svc.NetworkRefs),
		ConfigRefs:        objectRefsToWire(svc.ConfigRefs),
		SecretRefs:        objectRefsToWire(svc.SecretRefs),
	}
}

func taskInfoToRecord(task *dockerclient.TaskInfo) wire.TaskRecord {
	return wire.TaskRecord{
		TaskID:       task.TaskID,
		ServiceID:    task.ServiceID,
		NodeID:       task.NodeID,
		Slot:         task.Slot,
		ImageRef:     task.ImageRef,
		ImageDigest:  task.ImageDigest,
		CurrentState: task.CurrentState,
		DesiredState: task.DesiredState,
		Error:        task.Error,
		ExitCode:     task.ExitCode,
		ContainerID:  task.ContainerID,
		CollectedAt:  task.CollectedAt,
		CreatedAt:    task.CreatedAt,
		StartedAt:    task.StartedAt,
		FinishedAt:   task.FinishedAt,
		Version:      task.Version,
	}
}

func networkInfoToRecord(netInfo *dockerclient.NetworkInfo) wire.NetworkRecord {
	return wire.NetworkRecord{
		NetworkID:   netInfo.NetworkID,
		Name:        netInfo.Name,
		Driver:      netInfo.Driver,
		Scope:       netInfo.Scope,
		IPAM:        netInfo.IPAM,
		Labels:      netInfo.Labels,
		Internal:    netInfo.Internal,
		Attachable:  netInfo.Attachable,
		Ingress:     netInfo.Ingress,
		CollectedAt: netInfo.CollectedAt,
	}
}

func volumeInfoToRecord(vol *dockerclient.VolumeInfo) wire.VolumeRecord {
	return wire.VolumeRecord{
		VolumeName:  vol.VolumeName,
		Driver:      vol.Driver,
		Scope:       vol.Scope,
		Mountpoint:  vol.Mountpoint,
		Labels:      vol.Labels,
		Options:     vol.Options,
		CollectedAt: vol.CollectedAt,
	}
}

func configInfoToRecord(cfgInfo *dockerclient.ConfigInfo) wire.ConfigRecord {
	return wire.ConfigRecord{
		ConfigID:    cfgInfo.ConfigID,
		Name:        cfgInfo.Name,
		Labels:      cfgInfo.Labels,
		CreatedAt:   cfgInfo.CreatedAt,
		UpdatedAt:   cfgInfo.UpdatedAt,
		CollectedAt: cfgInfo.CollectedAt,
		Version:     cfgInfo.Version,
	}
}

func secretInfoToRecord(secInfo *dockerclient.SecretInfo) wire.SecretRecord {
	return wire.SecretRecord{
		SecretID:    secInfo.SecretID,
		Name:        secInfo.Name,
		Labels:      secInfo.Labels,
		CreatedAt:   secInfo.CreatedAt,
		UpdatedAt:   secInfo.UpdatedAt,
		CollectedAt: secInfo.CollectedAt,
		Version:     secInfo.Version,
	}
}
