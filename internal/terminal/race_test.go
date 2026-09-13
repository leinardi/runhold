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
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/terminal"
)

// ---- race coverage ----
//
// These carry no assertions beyond "nothing exploded": they exist to give the race detector
// concurrent access to the state the actor owns, from every direction a real deployment can.

func TestRace_AttachVersusOutput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 50 {
			fake.deliver(t, att.SessionID, outputEnv(att.SessionID, []byte("noise")))
		}
	})

	wg.Go(func() {
		previous := att.ID

		for range 10 {
			next, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID:            att.SessionID,
				PreviousAttachmentID: previous,
				Cols:                 80,
				Rows:                 24,
			})
			if err != nil {
				return
			}

			previous = next.ID
		}
	})

	wg.Go(func() {
		for range 50 {
			_, _ = pollFrame(att, time.Millisecond)
		}
	})

	wg.Wait()
}

func TestRace_ReplacementVersusInput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 100 {
			_ = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))
			_ = mgr.Resize(context.Background(), att.SessionID, att.ID, 100, 40)
		}
	})

	wg.Go(func() {
		for range 10 {
			_, _ = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID: att.SessionID,
				Takeover:  true,
				Cols:      80,
				Rows:      24,
			})
		}
	})

	wg.Wait()
}

func TestRace_IdleVersusInput(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxIdle = 20 * time.Millisecond

	mgr, fake, _ := setupManager(t, cfg)

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 100 {
			_ = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))

			time.Sleep(time.Millisecond)
		}
	})

	wg.Go(func() {
		for range 20 {
			_ = mgr.Sessions(context.Background())

			time.Sleep(2 * time.Millisecond)
		}
	})

	wg.Wait()
}

func TestRace_OverrunVersusAttach(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	chunk := make([]byte, 32*1024)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 20 {
			fake.deliver(t, att.SessionID, outputEnv(att.SessionID, chunk))
		}
	})

	wg.Go(func() {
		for range 10 {
			_, _ = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID: att.SessionID,
				Takeover:  true,
				Cols:      80,
				Rows:      24,
			})
		}
	})

	wg.Wait()
}

func TestRace_EndVersusNaturalEOF(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		_ = mgr.End(context.Background(), aliceIdent, att.SessionID)
	}()

	go func() {
		defer wg.Done()

		fake.deliver(t, att.SessionID, endEnv(att.SessionID, "eof", nil))
	}()

	wg.Wait()
	waitForNoSessions(t, mgr)
}

func TestRace_OverflowVersusEnd(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		fake.overflowSink(att.SessionID)
	}()

	go func() {
		defer wg.Done()

		_ = mgr.End(context.Background(), aliceIdent, att.SessionID)
	}()

	wg.Wait()

	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", nil))
	waitForNoSessions(t, mgr)
}

// TestRace_CloseVersusStartAndAttach drives Close against starts in all three of their windows —
// before the reservation, between the audit and the dispatch, and after the dispatch — and against
// concurrent attaches and agent disconnects. It is also the -race check on the mgr.mu → hub.mu
// lock order, which holding the manager's lock across SendAndRegisterTerminalSink relies on.
func TestRace_CloseVersusStartAndAttach(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 40
	cfg.MaxSessionsPerOwner = 40
	cfg.MaxSessionsPerAgent = 40

	mgr, fake, _ := setupManager(t, cfg)

	// One session already running, so Close has something to end while starts are still arriving.
	existing := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	for range 12 {
		wg.Go(func() {
			att, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
				ContainerID: testContainerID,
			})
			if err == nil {
				mgr.Detach(att.SessionID, att.ID, "client_disconnected")
			}
		})
	}

	for range 4 {
		wg.Go(func() {
			_, _ = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID: existing.SessionID,
				Takeover:  true,
				Cols:      80,
				Rows:      24,
			})
		})
	}

	wg.Go(func() {
		fake.disconnectAgent(existing.SessionID)
	})

	wg.Go(func() {
		time.Sleep(5 * time.Millisecond)

		_ = mgr.Close(context.Background())
	})

	wg.Wait()
}
