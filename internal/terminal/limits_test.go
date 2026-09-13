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

package terminal_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/leinardi/runhold/internal/terminal"
)

// TestLimits_PerOwnerAndPerAgent pins that every limit counts every live state, detached included:
// a detached session still holds a PTY on its node.
func TestLimits_PerOwnerAndPerAgent(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 3
	cfg.MaxSessionsPerOwner = 2
	cfg.MaxSessionsPerAgent = 3

	mgr, fake, _ := setupManager(t, cfg, "cont-b", "cont-c")

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	_ = startSession(t, mgr, aliceIdent, "cont-b")

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: "cont-c",
	})
	if !errors.Is(err, terminal.ErrSessionLimit) {
		t.Fatalf("third start error = %v, want ErrSessionLimit", err)
	}

	// A different owner still has room under the per-owner cap, up to the global one.
	_ = startSession(t, mgr, bobIdent, "cont-c")

	_, err = mgr.Start(context.Background(), bobIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if !errors.Is(err, terminal.ErrSessionLimit) {
		t.Fatalf("global-limit start error = %v, want ErrSessionLimit", err)
	}
}

// TestLimits_ConcurrentStartsNeverExceed is the reservation's reason for existing: without it, two
// starts could both read the count, both find room, and both take the last slot.
func TestLimits_ConcurrentStartsNeverExceed(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 5
	cfg.MaxSessionsPerOwner = 5
	cfg.MaxSessionsPerAgent = 5

	mgr, _, _ := setupManager(t, cfg)

	const attempts = 40

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
	)

	for range attempts {
		wg.Go(func() {
			_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
				ContainerID: testContainerID,
			})
			if err == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		})
	}

	wg.Wait()

	if succeeded > cfg.MaxSessions {
		t.Errorf("%d concurrent starts succeeded, want at most %d", succeeded, cfg.MaxSessions)
	}

	if len(mgr.Sessions(context.Background())) > cfg.MaxSessions {
		t.Errorf(
			"live sessions = %d, want at most %d",
			len(mgr.Sessions(context.Background())),
			cfg.MaxSessions,
		)
	}
}
