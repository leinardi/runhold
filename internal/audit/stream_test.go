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

package audit

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNewStreamEvent_OmitsPrevState pins that the browser stream never carries PrevState — which
// for terminal.* holds the command a person asked to run (security.md §5.7).
func TestNewStreamEvent_OmitsPrevState(t *testing.T) {
	t.Parallel()

	payload := NewStreamEvent(&Event{
		OperationID: "op-1",
		Action:      "terminal.start",
		PrevState:   `{"cmd":"mysql -psecret"}`,
		Result:      ResultSuccess,
	})

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	encoded := string(data)

	if strings.Contains(strings.ToLower(encoded), "prevstate") {
		t.Errorf("prev_state reached the stream payload: %s", encoded)
	}

	if strings.Contains(encoded, "mysql -psecret") {
		t.Errorf("terminal command reached the stream payload: %s", encoded)
	}
}

// TestNewStreamEvent_DropsInvalidOutcome pins that what every connected browser receives is
// validated. The publisher holds the in-memory Event, which nothing has checked, and part of an
// outcome originates in an agent's answer.
func TestNewStreamEvent_DropsInvalidOutcome(t *testing.T) {
	t.Parallel()

	invalid := NewStreamEvent(&Event{
		Action: "container.restart",
		Outcome: &Outcome{
			Kind:  KindError,
			Error: &ErrorOutcome{Code: "connect tcp://user:secret@host:2376 failed"},
		},
	})

	if invalid.Outcome != nil {
		t.Errorf("unvalidated outcome published to the stream: %+v", invalid.Outcome)
	}

	// A terminal outcome is carried, unlike on the sink path: it names no command, and the console
	// renders every Activity row from it.
	terminal := NewStreamEvent(&Event{
		Action: "terminal.start",
		Outcome: &Outcome{
			Kind:     KindTerminal,
			Terminal: &TerminalOutcome{Event: TerminalStart, Node: "pollux"},
		},
	})

	if terminal.Outcome == nil {
		t.Error("a valid terminal outcome did not reach the stream")
	}
}

// TestNewStreamEvent_RedactsURLUserinfo pins the second half of the same rule: what the projection
// does carry is redacted, because the publisher holds the in-memory Event rather than the row the
// insert site already sanitized.
func TestNewStreamEvent_RedactsURLUserinfo(t *testing.T) {
	t.Parallel()

	payload := NewStreamEvent(&Event{
		Action:       "container.restart",
		ErrorDetails: `Cannot connect to the Docker daemon at tcp://user:secret@host:2376`,
	})

	if strings.Contains(payload.ErrorDetails, "secret") {
		t.Errorf("credential leaked to the stream: %q", payload.ErrorDetails)
	}

	if !strings.Contains(payload.ErrorDetails, "tcp://***@host:2376") {
		t.Errorf("ErrorDetails = %q, want the redacted host kept", payload.ErrorDetails)
	}
}

// TestNewStreamEvent_TerminalOutcomeCarriesNoCommand: every connected browser receives this
// payload, and the terminal arm is the one place a command could plausibly have been put.
func TestNewStreamEvent_TerminalOutcomeCarriesNoCommand(t *testing.T) {
	t.Parallel()

	payload := NewStreamEvent(&Event{
		OperationID: "op-terminal",
		Action:      "terminal.start",
		PrevState:   `{"cmd":"mysql -phunter2","shell":"/bin/bash,/bin/sh"}`,
		Outcome: &Outcome{
			Kind:     KindTerminal,
			Terminal: &TerminalOutcome{Event: TerminalStart, Custom: true},
		},
		Result: ResultSuccess,
	})

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	encoded := string(data)
	for _, forbidden := range []string{"mysql -phunter2", "hunter2", "/bin/bash", "/bin/sh"} {
		if strings.Contains(encoded, forbidden) {
			t.Errorf("stream payload %q carries %q", encoded, forbidden)
		}
	}

	// The phrase itself still arrives: this is a strip of the command, not of the record.
	if !strings.Contains(encoded, `"custom":true`) {
		t.Errorf("stream payload %q lost the outcome it should carry", encoded)
	}
}
