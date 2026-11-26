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

// Package dockerhealth monitors the local Docker daemon and broadcasts state transitions.
package dockerhealth

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	pollIntervalAvailable = 30 * time.Second
	backoffProbeMin       = 2 * time.Second
	backoffProbeMax       = 60 * time.Second
)

// Snapshot holds the most recently observed Docker engine health.
type Snapshot struct {
	Available bool
	Info      *dockerclient.EngineInfo
	ErrMsg    string
}

// engineInfoGetter is the dockerclient.Client subset the Probe needs.
// Keeping it minimal allows test stubs without a real Docker daemon.
type engineInfoGetter interface {
	Info(ctx context.Context) (*dockerclient.EngineInfo, error)
}

// Probe watches the local Docker daemon health with exponential-backoff retries
// and notifies registered callbacks on state transitions.
type Probe struct {
	client engineInfoGetter

	mu   sync.RWMutex
	snap Snapshot
	// observed is false until a check has completed. The first check's outcome is a change even
	// when it is a failure: the agent's first hello can go out before it, with no Docker error,
	// and only a change re-sends the hello and a heartbeat.
	observed    bool
	availableCh chan struct{} // closed on "became available"; replaced on next cycle

	callbacksMu sync.Mutex
	callbacks   []func(Snapshot)
}

// New creates a Probe that uses the given Docker client to check engine health.
func New(client *dockerclient.Client) *Probe {
	return NewWithGetter(client)
}

// NewWithGetter creates a Probe using any engineInfoGetter. Exposed for tests
// that need to inject a stub without a live Docker daemon.
func NewWithGetter(getter engineInfoGetter) *Probe {
	return &Probe{
		client:      getter,
		availableCh: make(chan struct{}),
	}
}

// OnChange registers a callback that fires synchronously (in the Run goroutine) on
// every available→unavailable or unavailable→available transition, and on the first
// check's outcome, a failure included.
// Must be called before Run. Callbacks must be non-blocking.
func (prb *Probe) OnChange(callback func(Snapshot)) {
	prb.callbacksMu.Lock()
	defer prb.callbacksMu.Unlock()

	prb.callbacks = append(prb.callbacks, callback)
}

// Snapshot returns the current observed state without blocking.
func (prb *Probe) Snapshot() Snapshot {
	prb.mu.RLock()
	defer prb.mu.RUnlock()

	return prb.snap
}

// Available reports whether the Docker daemon is currently reachable.
func (prb *Probe) Available() bool {
	prb.mu.RLock()
	defer prb.mu.RUnlock()

	return prb.snap.Available
}

// WaitAvailable blocks until the Docker engine becomes reachable or ctx is
// canceled. Returns the current snapshot and true on success, or (zero, false)
// when ctx is canceled.
func (prb *Probe) WaitAvailable(ctx context.Context) (Snapshot, bool) {
	prb.mu.RLock()

	if prb.snap.Available {
		snap := prb.snap
		prb.mu.RUnlock()

		return snap, true
	}

	ch := prb.availableCh

	prb.mu.RUnlock()

	select {
	case <-ch:
		prb.mu.RLock()
		defer prb.mu.RUnlock()

		return prb.snap, true
	case <-ctx.Done():
		return Snapshot{}, false
	}
}

// Recheck performs an out-of-band Info() call and updates the probe state
// immediately. Useful when a hard failure (e.g. Docker events stream disconnect)
// suggests the daemon may have gone away and the caller cannot wait for the next
// scheduled poll tick to reflect reality.
func (prb *Probe) Recheck(ctx context.Context) Snapshot {
	throwaway := backoffProbeMin
	prb.check(ctx, &throwaway)

	return prb.Snapshot()
}

// Run starts the health-probe polling loop and blocks until ctx is canceled.
// It performs an immediate first check, then polls on a schedule:
// every 30 s when the daemon is healthy, or with exponential backoff (2–60 s)
// when it is unreachable.
func (prb *Probe) Run(ctx context.Context) {
	backoff := backoffProbeMin

	prb.check(ctx, &backoff)

	for {
		var wait time.Duration
		if prb.Available() {
			wait = pollIntervalAvailable
		} else {
			wait = backoff
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		prb.check(ctx, &backoff)
	}
}

func (prb *Probe) check(ctx context.Context, backoff *time.Duration) {
	log := logger.L()

	info, err := prb.client.Info(ctx)
	if err != nil {
		changed := prb.setUnavailable(err.Error())
		if changed {
			log.Warn("docker engine became unavailable", slog.String("err", err.Error()))
			prb.notifyAll()
		}

		*backoff = min(*backoff*2, backoffProbeMax)

		return
	}

	changed := prb.setAvailable(info)
	if changed {
		log.Info("docker engine became available",
			slog.String("hostname", info.Hostname),
			slog.String("engine_version", info.EngineVersion),
		)
		prb.notifyAll()

		*backoff = backoffProbeMin
	}
}

// setAvailable transitions the probe to the available state. Returns true if the
// state actually changed (i.e. was previously unavailable).
func (prb *Probe) setAvailable(info *dockerclient.EngineInfo) bool {
	prb.mu.Lock()
	defer prb.mu.Unlock()

	prb.observed = true

	if prb.snap.Available {
		prb.snap.Info = info // refresh info even if no state change

		return false
	}

	prb.snap = Snapshot{Available: true, Info: info}

	// Unblock all WaitAvailable callers that are holding a reference to the
	// old channel, then create a fresh channel for the next unavailable cycle.
	close(prb.availableCh)
	prb.availableCh = make(chan struct{})

	return true
}

// setUnavailable transitions the probe to the unavailable state. Returns true if
// the state actually changed (i.e. was previously available), or if this is the
// first check's outcome.
func (prb *Probe) setUnavailable(errMsg string) bool {
	prb.mu.Lock()
	defer prb.mu.Unlock()

	changed := prb.snap.Available || !prb.observed
	prb.observed = true
	prb.snap = Snapshot{Available: false, ErrMsg: errMsg}

	return changed
}

func (prb *Probe) notifyAll() {
	prb.mu.RLock()
	snap := prb.snap
	prb.mu.RUnlock()

	prb.callbacksMu.Lock()
	cbs := make([]func(Snapshot), len(prb.callbacks))
	copy(cbs, prb.callbacks)
	prb.callbacksMu.Unlock()

	for _, callback := range cbs {
		callback(snap)
	}
}
