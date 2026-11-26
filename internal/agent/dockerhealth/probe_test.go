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

package dockerhealth_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
)

// stubInfoGetter is a test double for the Docker Info() call.
type stubInfoGetter struct {
	results []stubResult // replayed in order; last entry repeats indefinitely
	idx     atomic.Int32
}

type stubResult struct {
	info *dockerclient.EngineInfo
	err  error
}

func (s *stubInfoGetter) Info(_ context.Context) (*dockerclient.EngineInfo, error) {
	cur := int(s.idx.Add(1)) - 1
	if cur >= len(s.results) {
		cur = len(s.results) - 1
	}

	r := s.results[cur]

	return r.info, r.err
}

var errConnRefused = errors.New("connection refused")

func okResult() stubResult {
	return stubResult{
		info: &dockerclient.EngineInfo{Hostname: "test-host", EngineVersion: "27.0.0"},
	}
}

func errResult() stubResult {
	return stubResult{err: errConnRefused}
}

func newProbe(stub *stubInfoGetter) *dockerhealth.Probe {
	return dockerhealth.NewWithGetter(stub)
}

// TestProbe_InitiallyUnavailable confirms the probe starts unavailable before
// the first poll.
func TestProbe_InitiallyUnavailable(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{okResult()}}
	prb := newProbe(stub)

	assert.False(t, prb.Available())
	assert.Empty(t, prb.Snapshot().ErrMsg)
}

// TestProbe_Recheck_BecomesAvailable verifies Recheck transitions the probe to
// available when Info() succeeds.
func TestProbe_Recheck_BecomesAvailable(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{okResult()}}
	prb := newProbe(stub)

	snap := prb.Recheck(context.Background())

	assert.True(t, snap.Available)
	assert.NotNil(t, snap.Info)
	assert.Equal(t, "test-host", snap.Info.Hostname)
	assert.True(t, prb.Available())
}

// TestProbe_Recheck_BecomesUnavailable verifies Recheck transitions to
// unavailable when Info() fails.
func TestProbe_Recheck_BecomesUnavailable(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{okResult(), errResult()}}
	prb := newProbe(stub)

	prb.Recheck(context.Background())         // → available
	snap := prb.Recheck(context.Background()) // → unavailable

	assert.False(t, snap.Available)
	assert.NotEmpty(t, snap.ErrMsg)
	assert.False(t, prb.Available())
}

// TestProbe_OnChange_FiresOnTransition asserts the callback fires exactly once
// per available↔unavailable transition, not on stable state.
func TestProbe_OnChange_FiresOnTransition(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{okResult(), okResult(), errResult(), okResult()}}
	prb := newProbe(stub)

	var calls []bool

	prb.OnChange(func(snap dockerhealth.Snapshot) {
		calls = append(calls, snap.Available)
	})

	prb.Recheck(context.Background()) // unavail→avail: fires
	prb.Recheck(context.Background()) // avail→avail: no fire
	prb.Recheck(context.Background()) // avail→unavail: fires
	prb.Recheck(context.Background()) // unavail→avail: fires

	require.Len(t, calls, 3)
	assert.Equal(t, []bool{true, false, true}, calls)
}

// TestProbe_OnChange_FiresOnFirstFailedCheck pins that the first check counts as a change even
// when it fails: the agent's first hello goes out before that check, with no Docker error, and
// without this callback nothing would carry the error to the controller until the next
// heartbeat tick, a full interval later.
func TestProbe_OnChange_FiresOnFirstFailedCheck(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{errResult(), errResult(), okResult()}}
	prb := newProbe(stub)

	var calls []dockerhealth.Snapshot

	prb.OnChange(func(snap dockerhealth.Snapshot) {
		calls = append(calls, snap)
	})

	prb.Recheck(context.Background()) // first observation, a failure: fires
	prb.Recheck(context.Background()) // unavail→unavail: no fire
	prb.Recheck(context.Background()) // unavail→avail: fires

	require.Len(t, calls, 2)
	assert.False(t, calls[0].Available)
	assert.Equal(t, errConnRefused.Error(), calls[0].ErrMsg)
	assert.True(t, calls[1].Available)
}

// TestProbe_WaitAvailable_ReturnImmediatelyWhenAvailable checks that
// WaitAvailable does not block when the probe is already available.
func TestProbe_WaitAvailable_ReturnImmediatelyWhenAvailable(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{okResult()}}
	prb := newProbe(stub)
	prb.Recheck(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	snap, ok := prb.WaitAvailable(ctx)
	assert.True(t, ok)
	assert.True(t, snap.Available)
}

// TestProbe_WaitAvailable_BlocksUntilAvailable verifies that WaitAvailable
// blocks when unavailable and unblocks after a Recheck transitions to available.
func TestProbe_WaitAvailable_BlocksUntilAvailable(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{errResult(), okResult()}}
	prb := newProbe(stub)

	prb.Recheck(context.Background()) // → unavailable

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	done := make(chan struct{})

	go func() {
		prb.Recheck(context.Background()) // → available (in another goroutine)
		close(done)
	}()

	snap, ok := prb.WaitAvailable(ctx)

	<-done

	assert.True(t, ok)
	assert.True(t, snap.Available)
}

// TestProbe_WaitAvailable_RespectsCancelation verifies WaitAvailable returns
// (zero, false) when the context is canceled.
func TestProbe_WaitAvailable_RespectsCancelation(t *testing.T) {
	stub := &stubInfoGetter{results: []stubResult{errResult()}}
	prb := newProbe(stub)
	prb.Recheck(context.Background()) // → unavailable

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	snap, ok := prb.WaitAvailable(ctx)
	assert.False(t, ok)
	assert.False(t, snap.Available)
}
