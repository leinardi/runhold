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

package collector

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/events"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

var errListFailed = errors.New("list failed")

// subscription is one Subscribe call: its context's Err, so a test can assert the context was
// canceled, and the channels the fake handed back.
type subscription struct {
	ctxErr func() error
	events chan events.Message
	errs   chan error
}

// fakeDocker records every call in order, hands out one subscription per Subscribe, and fails
// ListContainers on the calls a test names.
type fakeDocker struct {
	mu            sync.Mutex
	calls         []string
	subscriptions []*subscription
	failListOn    map[int]bool
	listCalls     int
	onList        func(call int)
	subscribeErr  map[int]error
	containers    []dockerclient.ContainerInfo
	networks      []dockerclient.NetworkInfo
	nodes         []dockerclient.NodeInfo
	// nodeList, when set, answers NodeList in place of nodes, given the 1-based call number: a
	// test of a leadership check sampled twice needs the two samples to differ.
	nodeList      func(call int) ([]dockerclient.NodeInfo, error)
	nodeListCalls int
}

func newFakeDocker() *fakeDocker {
	return &fakeDocker{failListOn: map[int]bool{}, subscribeErr: map[int]error{}}
}

func (fd *fakeDocker) Subscribe(
	ctx context.Context,
) (msgCh <-chan events.Message, errCh <-chan error) {
	fd.record("subscribe")

	fd.mu.Lock()
	defer fd.mu.Unlock()

	// Buffered, standing in for the daemon's own buffer: an event raised while the subscriber is
	// busy waits here rather than being lost.
	sub := &subscription{
		ctxErr: ctx.Err,
		events: make(chan events.Message, 4),
		errs:   make(chan error, 1),
	}

	err := fd.subscribeErr[len(fd.subscriptions)]
	if err != nil {
		sub.errs <- err
	}

	fd.subscriptions = append(fd.subscriptions, sub)

	return sub.events, sub.errs
}

func (fd *fakeDocker) ListContainers(context.Context) ([]dockerclient.ContainerInfo, error) {
	fd.record("list-containers")

	fd.mu.Lock()
	fd.listCalls++
	call := fd.listCalls
	failing := fd.failListOn[call]
	onList := fd.onList
	fd.mu.Unlock()

	if onList != nil {
		onList(call)
	}

	if failing {
		return nil, errListFailed
	}

	fd.mu.Lock()
	defer fd.mu.Unlock()

	return slices.Clone(fd.containers), nil
}

func (fd *fakeDocker) ListNetworks(context.Context) ([]dockerclient.NetworkInfo, error) {
	fd.mu.Lock()
	defer fd.mu.Unlock()

	return slices.Clone(fd.networks), nil
}

func (*fakeDocker) ListVolumes(context.Context) ([]dockerclient.VolumeInfo, error) {
	return nil, nil
}

func (*fakeDocker) ListServices(context.Context) ([]dockerclient.ServiceInfo, error) {
	return nil, nil
}

func (*fakeDocker) ListTasks(context.Context) ([]dockerclient.TaskInfo, error) {
	return nil, nil
}

func (*fakeDocker) ListConfigs(context.Context) ([]dockerclient.ConfigInfo, error) {
	return nil, nil
}

func (*fakeDocker) ListSecrets(context.Context) ([]dockerclient.SecretInfo, error) {
	return nil, nil
}

func (fd *fakeDocker) NodeList(context.Context) ([]dockerclient.NodeInfo, error) {
	fd.mu.Lock()
	defer fd.mu.Unlock()

	fd.nodeListCalls++
	if fd.nodeList != nil {
		return fd.nodeList(fd.nodeListCalls)
	}

	return slices.Clone(fd.nodes), nil
}

func (fd *fakeDocker) record(call string) {
	fd.mu.Lock()
	defer fd.mu.Unlock()

	fd.calls = append(fd.calls, call)
}

func (fd *fakeDocker) callLog() []string {
	fd.mu.Lock()
	defer fd.mu.Unlock()

	return slices.Clone(fd.calls)
}

func (fd *fakeDocker) firstSubscription() *subscription {
	fd.mu.Lock()
	defer fd.mu.Unlock()

	if len(fd.subscriptions) == 0 {
		return nil
	}

	return fd.subscriptions[0]
}

// availableEngine is a probe getter for a reachable, non-Swarm engine.
type availableEngine struct{}

func (availableEngine) Info(context.Context) (*dockerclient.EngineInfo, error) {
	return &dockerclient.EngineInfo{EngineID: "engine", SwarmRole: "none"}, nil
}

// runHarness runs a collector over a fake engine and records what it sends, in order.
type runHarness struct {
	coll   *Collector
	docker *fakeDocker
	mu     sync.Mutex
	sent   []wire.MessageType
	cancel context.CancelFunc
	done   chan struct{}
}

func newRunHarness(t *testing.T, docker *fakeDocker, resync time.Duration) *runHarness {
	t.Helper()

	probe := dockerhealth.NewWithGetter(availableEngine{})
	probe.Recheck(t.Context())

	coll := &Collector{
		docker:          docker,
		probe:           probe,
		resyncInterval:  resync,
		refreshCh:       make(chan struct{}, 1),
		baselineBackoff: time.Millisecond,
		now:             time.Now,
	}

	return &runHarness{coll: coll, docker: docker, done: make(chan struct{})}
}

func (h *runHarness) send(msgType wire.MessageType, _ any) error {
	h.docker.record("send:" + string(msgType))

	h.mu.Lock()
	defer h.mu.Unlock()

	h.sent = append(h.sent, msgType)

	return nil
}

func (h *runHarness) start(t *testing.T) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	h.cancel = cancel

	go func() {
		defer close(h.done)

		h.coll.Run(ctx, h.send)
	}()

	t.Cleanup(h.stop)
}

func (h *runHarness) stop() {
	h.cancel()
	<-h.done
}

func (h *runHarness) sentCount(msgType wire.MessageType) int {
	h.mu.Lock()
	defer h.mu.Unlock()

	count := 0

	for _, sent := range h.sent {
		if sent == msgType {
			count++
		}
	}

	return count
}

func indexOf(calls []string, call string) int {
	return slices.Index(calls, call)
}

func lastIndex(calls []string, call string) int {
	for idx, call0 := range slices.Backward(calls) {
		if call0 == call {
			return idx
		}
	}

	return -1
}

// TestRunSubscribesBeforeTheSnapshot: the subscription is established before the snapshot's first
// read, on every iteration, so nothing raised between the two can go unseen.
func TestRunSubscribesBeforeTheSnapshot(t *testing.T) {
	t.Parallel()

	docker := newFakeDocker()
	harness := newRunHarness(t, docker, time.Hour)
	harness.start(t)

	testsync.WaitFor(t, 5*time.Second, "the baseline snapshot", func() bool {
		return harness.sentCount(wire.TypeInventorySnapshot) > 0
	})

	calls := docker.callLog()
	if subscribe, list := indexOf(
		calls,
		"subscribe",
	), indexOf(
		calls,
		"list-containers",
	); subscribe < 0 ||
		list < 0 ||
		subscribe > list {
		t.Errorf("calls = %v, want subscribe strictly before the first container list", calls)
	}
}

// TestRunHandlesAnEventRaisedDuringTheSnapshot: an event raised while the snapshot is being built
// waits in the stream and is handled after the snapshot is sent -- re-listing its kind.
func TestRunHandlesAnEventRaisedDuringTheSnapshot(t *testing.T) {
	t.Parallel()

	docker := newFakeDocker()
	docker.onList = func(call int) {
		if call != 1 {
			return
		}

		docker.firstSubscription().events <- events.Message{
			Type:   events.ContainerEventType,
			Action: events.ActionStart,
			Actor:  events.Actor{ID: "c1", Attributes: map[string]string{"name": "web"}},
		}
	}

	harness := newRunHarness(t, docker, time.Hour)
	harness.start(t)

	testsync.WaitFor(t, 5*time.Second, "the event to be handled", func() bool {
		calls := docker.callLog()

		return slices.Index(calls, "list-containers") != lastIndex(calls, "list-containers")
	})

	calls := docker.callLog()
	snapshotSent := indexOf(calls, "send:"+string(wire.TypeInventorySnapshot))
	secondList := lastIndex(calls, "list-containers")

	if snapshotSent < 0 || secondList < snapshotSent {
		t.Errorf("calls = %v, want the event's re-list after the baseline was sent", calls)
	}
}

// TestRunTakesTheFailurePathForAFailedSubscription: an error the subscription already holds means
// no stream, so no snapshot is sent on it; the next iteration subscribes again.
func TestRunTakesTheFailurePathForAFailedSubscription(t *testing.T) {
	t.Parallel()

	docker := newFakeDocker()
	docker.subscribeErr[0] = errListFailed

	harness := newRunHarness(t, docker, time.Hour)
	harness.start(t)

	testsync.WaitFor(t, 5*time.Second, "the retried baseline", func() bool {
		return harness.sentCount(wire.TypeInventorySnapshot) > 0
	})

	calls := docker.callLog()
	if len(calls) < 2 || calls[0] != "subscribe" || calls[1] != "subscribe" {
		t.Errorf("calls = %v, want the failed subscription followed directly by a new one", calls)
	}

	if docker.firstSubscription().ctxErr() == nil {
		t.Error("the failed subscription's context was not canceled")
	}
}

// TestRunRetriesAFailedBaselineWithoutProcessingEvents: a baseline that could not be built cancels
// the subscription, never enters event processing, and is retried after the backoff.
func TestRunRetriesAFailedBaselineWithoutProcessingEvents(t *testing.T) {
	t.Parallel()

	docker := newFakeDocker()
	docker.failListOn[1] = true
	docker.onList = func(call int) {
		if call != 1 {
			return
		}

		// Queued on the first subscription. If the failed iteration entered event processing,
		// this would be handled -- a container list on a subscription with no baseline.
		docker.firstSubscription().events <- events.Message{
			Type:   events.ContainerEventType,
			Action: events.ActionStart,
			Actor:  events.Actor{ID: "c1"},
		}
	}

	harness := newRunHarness(t, docker, time.Hour)
	harness.start(t)

	testsync.WaitFor(t, 5*time.Second, "the retried baseline", func() bool {
		return harness.sentCount(wire.TypeInventorySnapshot) > 0
	})

	if docker.firstSubscription().ctxErr() == nil {
		t.Error("the failed iteration's subscription context was not canceled")
	}

	calls := docker.callLog()
	want := []string{"subscribe", "list-containers", "subscribe", "list-containers"}

	if len(calls) < len(want) || !slices.Equal(calls[:len(want)], want) {
		t.Errorf(
			"calls = %v, want %v first: no event handled between the two baselines",
			calls,
			want,
		)
	}

	if harness.sentCount(wire.TypeDockerEvent) != 0 {
		t.Error("an event from the failed iteration was handled")
	}
}

// TestRunKeepsTheEventLoopThroughAFailedPeriodicSnapshot: a periodic snapshot that cannot be built
// is logged and skipped; the session keeps its subscription and the next resync sends again.
func TestRunKeepsTheEventLoopThroughAFailedPeriodicSnapshot(t *testing.T) {
	t.Parallel()

	docker := newFakeDocker()
	docker.failListOn[2] = true

	harness := newRunHarness(t, docker, 5*time.Millisecond)
	harness.start(t)

	testsync.WaitFor(t, 5*time.Second, "a periodic snapshot after the failed one", func() bool {
		return harness.sentCount(wire.TypeInventorySnapshot) >= 2
	})

	subscribes := 0

	for _, call := range docker.callLog() {
		if call == "subscribe" {
			subscribes++
		}
	}

	if subscribes != 1 {
		t.Errorf(
			"subscribed %d times, want once: a failed periodic snapshot must not leave the loop",
			subscribes,
		)
	}
}
