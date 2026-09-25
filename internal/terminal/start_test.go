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
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/testsync"
)

// TestStart_AuditsAcceptanceBeforeDispatch pins decision 10 at its most consequential point: the
// terminal.start record is written before anything reaches the agent, so a session the controller
// accepted can never be invisible in the audit trail.
func TestStart_AuditsAcceptanceBeforeDispatch(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	entered, release := auditor.holdOn(t, "terminal.start")

	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
			ContainerID: testContainerID,
		})
	}()

	// While the audit write is in flight, nothing has been dispatched. Waiting for the write to
	// begin, rather than for a guessed time, is what makes this a check: a start that had not got
	// that far yet would pass it without proving anything.
	awaitEntered(t, entered, "the terminal.start audit write")

	if len(fake.sentEnvelopes()) != 0 {
		t.Error("terminal.start reached the agent before its audit record was written")
	}

	release()
	<-done

	if auditor.countOf("terminal.start") != 1 {
		t.Errorf("terminal.start records = %d, want 1", auditor.countOf("terminal.start"))
	}

	if len(fake.sentEnvelopes()) != 1 {
		t.Errorf("dispatched envelopes = %d, want 1", len(fake.sentEnvelopes()))
	}
}

// TestStart_AuditFailureDispatchesNothing is the fail-closed half: no record, no session.
func TestStart_AuditFailureDispatchesNothing(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	auditor.failNext("terminal.start", 1)

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if err == nil {
		t.Fatal("Start succeeded despite a failing audit write")
	}

	if len(fake.sentEnvelopes()) != 0 {
		t.Error("a start was dispatched despite its audit record failing")
	}

	if len(mgr.Sessions(context.Background())) != 0 {
		t.Error("a session survived a failed start audit")
	}

	// The reservation must have been given back, or the next start would be refused.
	_ = startSession(t, mgr, aliceIdent, testContainerID)
}

// TestStart_SendFailureRecordsStartAndEnd covers a dispatch that the hub refuses: the acceptance
// was already recorded, so the session has to be closed out with an end record rather than
// vanishing.
func TestStart_SendFailureRecordsStartAndEnd(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendErr = errFakeSendFailure
	fake.mu.Unlock()

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if err == nil {
		t.Fatal("Start succeeded despite a hub send failure")
	}

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	if auditor.countOf("terminal.start") != 1 || auditor.countOf("terminal.end") != 1 {
		t.Fatalf("audit actions = %v, want one start and one end", auditor.actions())
	}

	end, _ := auditor.lastOf("terminal.end")
	if reason, _ := detailsOf(t, &end)["reason"].(string); reason != "start_failed" {
		t.Errorf("end reason = %q, want start_failed", reason)
	}
}

// TestStart_UnknownContainerIsNotAudited keeps the existing convention: pre-dispatch validation
// failures are 404-shaped and are not audited.
func TestStart_UnknownContainerIsNotAudited(t *testing.T) {
	t.Parallel()

	mgr, _, auditor := setupManager(t, enabledCfg())

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: "no-such-container",
	})
	if !errors.Is(err, terminal.ErrContainerNotFound) {
		t.Fatalf("Start error = %v, want ErrContainerNotFound", err)
	}

	if len(auditor.actions()) != 0 {
		t.Errorf("audit actions = %v, want none", auditor.actions())
	}
}

func TestStart_DisabledIsRefused(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, config.TerminalConfig{Enabled: false})

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if !errors.Is(err, terminal.ErrDisabled) {
		t.Fatalf("Start error = %v, want ErrDisabled", err)
	}
}

// TestStart_CloseBetweenAuditAndDispatch covers the riskiest window in the start sequence: the
// acceptance has been recorded but nothing has been dispatched, and Close arrives. The start must
// be refused, nothing may reach the agent, and Close must not return until the start has settled —
// otherwise it would snapshot a session map that is about to gain an entry.
func TestStart_CloseBetweenAuditAndDispatch(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	entered, release := auditor.holdOn(t, "terminal.start")

	type startResult struct {
		err error
	}

	started := make(chan startResult, 1)

	go func() {
		_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
			ContainerID: testContainerID,
		})
		started <- startResult{err: err}
	}()

	// The start must be past its reservation and inside the audit write before Close begins, and
	// Close must have begun before the write finishes. Both are waited for, not slept past: a start
	// that reached its reservation after Close would be refused there instead, with no session and
	// so no terminal.end, and the case this test is named for would never run.
	awaitEntered(t, entered, "the terminal.start audit write")

	closed := make(chan error, 1)

	go func() { closed <- mgr.Close(context.Background()) }()

	testsync.WaitFor(t, 5*time.Second, "Close to begin", mgr.IsClosingForTest)
	release()

	var result startResult

	select {
	case result = <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("Start never returned")
	}

	if !errors.Is(result.err, terminal.ErrClosing) {
		t.Errorf("Start error = %v, want ErrClosing", result.err)
	}

	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Close did not return")
	}

	if len(fake.sentEnvelopes()) != 0 {
		t.Error("a start was dispatched after the manager began closing")
	}

	if auditor.countOf("terminal.end") != 1 {
		t.Errorf("terminal.end records = %d, want 1 for the accepted-but-undispatched start",
			auditor.countOf("terminal.end"))
	}

	end, _ := auditor.lastOf("terminal.end")
	if reason, _ := detailsOf(t, &end)["reason"].(string); reason != "controller_shutdown" {
		t.Errorf("end reason = %q, want controller_shutdown", reason)
	}
}

// TestStart_OutcomeCarriesNeitherCommandNorShell is the writer-side half of the terminal rule: the
// record says a session was accepted and whether a custom command was asked for, and nothing else.
//
// The command a person asked to run is auditable intent, so it stays in prev_state, which never
// reaches the API. The outcome is what every reader gets — Activity, the event stream, an external
// sink — so neither the command nor a shell name may be in it. The controller does not even know
// the resolved shell: it stores the candidate list.
func TestStart_OutcomeCarriesNeitherCommandNorShell(t *testing.T) {
	t.Parallel()

	mgr, _, auditor := setupManager(t, enabledCfg())

	const secretCmd = "mysql -phunter2"

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
		Cmd:         secretCmd,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	evt, ok := auditor.lastOf("terminal.start")
	if !ok {
		t.Fatal("no terminal.start recorded")
	}

	outcome := evt.Outcome
	if outcome == nil || outcome.Terminal == nil {
		t.Fatalf("outcome = %+v, want a terminal arm", outcome)
	}

	if outcome.Terminal.Event != audit.TerminalStart {
		t.Errorf("event = %q, want %q", outcome.Terminal.Event, audit.TerminalStart)
	}

	if !outcome.Terminal.Custom {
		t.Error("custom = false, want true: a command other than the default shells was asked for")
	}

	// The host an operator would name, resolved from the inventory: the row says where the session
	// was accepted, not only that it was.
	if outcome.Terminal.Node != "term-test-host" {
		t.Errorf("node = %q, want the host the session was accepted on", outcome.Terminal.Node)
	}

	if !outcome.Valid() {
		t.Error("the outcome must validate, or it is stored as NULL")
	}

	encoded := audit.MarshalOutcome(outcome).String
	for _, forbidden := range []string{secretCmd, "hunter2", "/bin/bash", "/bin/sh"} {
		if strings.Contains(encoded, forbidden) {
			t.Errorf("outcome %q carries %q", encoded, forbidden)
		}
	}

	// The intent itself is still on the record, where the API cannot reach it.
	if !strings.Contains(evt.PrevState, secretCmd) {
		t.Errorf("prev_state = %q, want the command the operator asked to run", evt.PrevState)
	}
}

// TestStart_DetailsNameCmdOrShells pins the terminal.start prev_state shape, which the shell
// probe trace must not disturb: a custom start records the command it asked for and no shell list,
// a default start records the joined candidate list and no command.
func TestStart_DetailsNameCmdOrShells(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		cmd       string
		wantCmd   string
		wantShell string
	}{
		{name: "custom command", cmd: "/bin/ash -l", wantCmd: "/bin/ash -l"},
		{name: "default shells", wantShell: "/bin/bash,/bin/sh"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mgr, _, auditor := setupManager(t, enabledCfg())

			_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
				ContainerID: testContainerID,
				Cmd:         tc.cmd,
			})
			if err != nil {
				t.Fatalf("Start: %v", err)
			}

			evt, ok := auditor.lastOf("terminal.start")
			if !ok {
				t.Fatal("no terminal.start recorded")
			}

			var details struct {
				Shell *string `json:"shell"`
				Cmd   *string `json:"cmd"`
			}

			err = json.Unmarshal([]byte(evt.PrevState), &details)
			if err != nil {
				t.Fatalf("decode prev_state %q: %v", evt.PrevState, err)
			}

			assertOptional(t, "cmd", details.Cmd, tc.wantCmd)
			assertOptional(t, "shell", details.Shell, tc.wantShell)
		})
	}
}

func assertOptional(t *testing.T, field string, got *string, want string) {
	t.Helper()

	switch {
	case want == "" && got != nil:
		t.Errorf("%s = %q, want absent", field, *got)
	case want != "" && (got == nil || *got != want):
		t.Errorf("%s = %v, want %q", field, got, want)
	}
}
