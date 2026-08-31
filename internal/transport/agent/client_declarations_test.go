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

package agent

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/transport/wire"
)

var errSendFailed = errors.New("the session is going away")

// sentSnapshots records the declared project sets a client puts on the wire.
type sentSnapshots struct {
	mu        sync.Mutex
	snapshots []wire.ComposeProjectsSnapshot
	err       error
}

func (sent *sentSnapshots) send(kind wire.MessageType, payload any) error {
	if kind != wire.TypeComposeProjectsSnapshot {
		return nil
	}

	snapshot, ok := payload.(*wire.ComposeProjectsSnapshot)
	if !ok {
		return nil
	}

	sent.mu.Lock()
	defer sent.mu.Unlock()

	sent.snapshots = append(sent.snapshots, *snapshot)

	return sent.err
}

func (sent *sentSnapshots) all() []wire.ComposeProjectsSnapshot {
	sent.mu.Lock()
	defer sent.mu.Unlock()

	return append([]wire.ComposeProjectsSnapshot(nil), sent.snapshots...)
}

// TestDeclarationsLoop_PublishesImmediatelyOnConnect: a session is a connection, so "on connect and
// on every reconnect" is the same rule — and the controller's fencing only accepts a set from the
// live session, so a loop that waited for its first tick would leave the agent's declarations
// unusable for the whole interval, with its resources reading unknown.
func TestDeclarationsLoop_PublishesImmediatelyOnConnect(t *testing.T) {
	sent := &sentSnapshots{}

	cli := &Client{
		declarations: func(_ context.Context, generation int64) *wire.ComposeProjectsSnapshot {
			return &wire.ComposeProjectsSnapshot{
				Version:    wire.ComposeProjectsSnapshotVersion,
				Generation: generation,
				Complete:   true,
			}
		},
	}

	// Canceled before the loop starts: whatever it sent, it sent before waiting.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.declarationsLoop(ctx, sent.send)

	snapshots := sent.all()
	if len(snapshots) != 1 {
		t.Fatalf("sent %d snapshots, want exactly the immediate one", len(snapshots))
	}

	// Generations start at 1 within a session and never repeat, which is what lets the controller
	// discard one that arrives out of order without discarding a fresh session's first set.
	if snapshots[0].Generation != 1 {
		t.Errorf("generation = %d, want the session's first", snapshots[0].Generation)
	}
}

func TestDeclarationsLoop_RetriesSoonerWhileCoverageIsUnknown(t *testing.T) {
	// An incomplete set means the controller treats this agent's coverage as unknown and refuses to
	// call anything safe to remove on its evidence, so it is worth re-trying well before the full
	// interval.
	if composeDeclarationsRetryInterval >= composeDeclarationsInterval {
		t.Fatalf("retry interval %v is not sooner than the regular %v",
			composeDeclarationsRetryInterval, composeDeclarationsInterval)
	}

	sent := &sentSnapshots{}

	cli := &Client{
		declarations: func(_ context.Context, generation int64) *wire.ComposeProjectsSnapshot {
			return &wire.ComposeProjectsSnapshot{
				Version:    wire.ComposeProjectsSnapshotVersion,
				Generation: generation,
				Complete:   false,
			}
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.declarationsLoop(ctx, sent.send)

	snapshots := sent.all()
	if len(snapshots) != 1 || snapshots[0].Complete {
		t.Fatalf("snapshots = %+v, want the incomplete set published once", snapshots)
	}
}

// TestDeclarationsLoop_StopsWhenTheSessionIsGoing: a send failure means the connection is on its
// way out, and the next one republishes from generation 1 anyway — retrying into a dead socket
// would only spin.
func TestDeclarationsLoop_StopsWhenTheSessionIsGoing(t *testing.T) {
	sent := &sentSnapshots{err: errSendFailed}

	cli := &Client{
		declarations: func(_ context.Context, generation int64) *wire.ComposeProjectsSnapshot {
			return &wire.ComposeProjectsSnapshot{
				Version:    wire.ComposeProjectsSnapshotVersion,
				Generation: generation,
				Complete:   true,
			}
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	done := make(chan struct{})

	go func() {
		cli.declarationsLoop(ctx, sent.send)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not stop after the send failed")
	}
}

// TestDeclarationsLoop_PublishesNothingWithoutAProducer: an agent build that was given no publisher
// says nothing at all, and the controller keeps what that agent last said — which is correct,
// because silence is not evidence that a project is gone.
func TestDeclarationsLoop_PublishesNothingWithoutAProducer(t *testing.T) {
	sent := &sentSnapshots{}
	cli := &Client{}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.declarationsLoop(ctx, sent.send)

	if len(sent.all()) != 0 {
		t.Errorf("sent %d snapshots with no producer installed", len(sent.all()))
	}
}
