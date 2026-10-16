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
	"reflect"
	"testing"

	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestParseOutcome_Accepts(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
		kind OutcomeKind
	}{
		{
			name: "lifecycle",
			raw:  `{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"container","priorState":"exited"}}`,
			kind: KindLifecycle,
		},
		{
			name: "digest",
			raw: `{"kind":"digest","digest":{"change":"refreshed",` +
				`"from":"sha256:` + strings64('a') + `","to":"sha256:` + strings64('b') + `",` +
				`"instances":{"total":3,"refreshed":3,"settled":3}}}`,
			kind: KindDigest,
		},
		{
			name: "prune",
			raw:  `{"kind":"prune","prune":{"reclaimedBytes":1974108262,"removed":12,"containers":12}}`,
			kind: KindPrune,
		},
		{
			name: "run",
			raw:  `{"kind":"run","run":{"scanned":4,"updated":1,"skipped":3,"failed":0}}`,
			kind: KindRun,
		},
		{
			name: "reason",
			raw:  `{"kind":"reason","reason":{"phase":"policy","reason":"auth-failed","registryHost":"registry.local:5000"}}`,
			kind: KindReason,
		},
		{
			name: "terminal",
			raw:  `{"kind":"terminal","terminal":{"event":"end","node":"pollux","durationMs":240000,"exitCode":0}}`,
			kind: KindTerminal,
		},
		{
			name: "terminal end with its process outcome",
			raw:  `{"kind":"terminal","terminal":{"event":"end","exitCode":0,"processOutcome":"exited"}}`,
			kind: KindTerminal,
		},
		{
			// wire carries -1 for a process that never ran; the arm keeps its duration, node and end
			// reason rather than being thrown away over one plain integer.
			name: "terminal with a negative exit code",
			raw:  `{"kind":"terminal","terminal":{"event":"end","node":"pollux","exitCode":-1}}`,
			kind: KindTerminal,
		},
		{
			name: "reason naming a bracketed IPv6 registry",
			raw:  `{"kind":"reason","reason":{"phase":"policy","reason":"auth-failed","registryHost":"[::1]:5000"}}`,
			kind: KindReason,
		},
		{
			name: "error",
			raw:  `{"kind":"error","error":{"code":"timeout"}}`,
			kind: KindError,
		},
		{
			// An agent's refused service update: without its allowlist entry the outcome would be
			// dropped, and the audit event would lose the code that says why nothing happened.
			name: "error refusing a service update",
			raw:  `{"kind":"error","error":{"code":"service_update_unsupported"}}`,
			kind: KindError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			outcome, ok := ParseOutcome([]byte(tc.raw))
			if !ok {
				t.Fatalf("ParseOutcome(%s) rejected a valid outcome", tc.raw)
			}

			if outcome.Kind != tc.kind {
				t.Errorf("kind = %q, want %q", outcome.Kind, tc.kind)
			}
		})
	}
}

// TestParseOutcome_Rejects is the reason validation is semantic rather than a json.Valid check:
// every input here is well-formed JSON, and part of what is stored originated in an agent's answer.
func TestParseOutcome_Rejects(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ``},
		{"bare string", `"secret"`},
		{"null", `null`},
		{"no kind", `{"error":{"code":"timeout"}}`},
		{"unknown kind", `{"kind":"explosion","error":{"code":"timeout"}}`},
		{"no arm", `{"kind":"error"}`},
		{"mismatched arm", `{"kind":"error","prune":{"reclaimedBytes":0,"removed":0}}`},
		{"two arms", `{"kind":"error","error":{"code":"timeout"},"run":{"scanned":1}}`},
		{
			name: "agent-supplied error code of arbitrary prose",
			raw:  `{"kind":"error","error":{"code":"connect tcp://user:secret@host:2376 failed"}}`,
		},
		{"negative count", `{"kind":"run","run":{"scanned":-1}}`},
		{"negative reclaimed bytes", `{"kind":"prune","prune":{"reclaimedBytes":-4,"removed":0}}`},
		{
			"negative instance count",
			`{"kind":"digest","digest":{"change":"mixed","instances":{"total":-1}}}`,
		},
		{
			"malformed digest",
			`{"kind":"digest","digest":{"change":"refreshed","from":"sha256:beef"}}`,
		},
		{
			"uppercase digest",
			`{"kind":"digest","digest":{"change":"refreshed","to":"sha256:` + strings64(
				'A',
			) + `"}}`,
		},
		{
			"unknown lifecycle op",
			`{"kind":"lifecycle","lifecycle":{"op":"detonate","objectKind":"container"}}`,
		},
		{
			"unknown object kind",
			`{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"reactor"}}`,
		},
		{
			"unknown prior state",
			`{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"container","priorState":"melted"}}`,
		},
		{"unknown reason slug", `{"kind":"reason","reason":{"phase":"policy","reason":"because"}}`},
		{"unknown phase", `{"kind":"reason","reason":{"phase":"vibes","reason":"auth-failed"}}`},
		{
			name: "registry host carrying credentials",
			raw:  `{"kind":"reason","reason":{"phase":"policy","reason":"auth-failed","registryHost":"user:pass@registry.local"}}`,
		},
		{"unknown terminal event", `{"kind":"terminal","terminal":{"event":"screenshot"}}`},
		{
			"unknown process outcome",
			`{"kind":"terminal","terminal":{"event":"end","processOutcome":"probably fine"}}`,
		},
		{
			"unknown end reason",
			`{"kind":"terminal","terminal":{"event":"end","endReason":"boredom"}}`,
		},
		{
			"node holding free text",
			`{"kind":"terminal","terminal":{"event":"start","node":"pollux (the fast one)"}}`,
		},
		{
			"unknown field",
			`{"kind":"error","error":{"code":"timeout","detail":"registry said no"}}`,
		},
		{"truncated", `{"kind":"error","error":{"code":"timeo`},
		{"trailing content", `{"kind":"error","error":{"code":"timeout"}}{"kind":"run"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			outcome, ok := ParseOutcome([]byte(tc.raw))
			if ok {
				t.Fatalf("ParseOutcome(%s) accepted an invalid outcome: %+v", tc.raw, outcome)
			}

			if outcome != nil {
				t.Errorf("rejected outcome must be nil, got %+v", outcome)
			}
		})
	}
}

// TestOutcomeArmMatchesKind pins what the OpenAPI schema deliberately cannot say — the spec uses
// required kind plus optional sibling objects, with no oneOf — so the "exactly one sibling, and it
// is the one kind names" rule is enforced here instead.
func TestOutcomeArmMatchesKind(t *testing.T) {
	t.Parallel()

	arms := map[OutcomeKind]Outcome{
		KindLifecycle: {
			Lifecycle: &LifecycleOutcome{Op: LifecycleRemove, ObjectKind: TargetContainer},
		},
		KindDigest:   {Digest: &DigestOutcome{Change: DigestUnchanged}},
		KindPrune:    {Prune: &PruneOutcome{}},
		KindRun:      {Run: &RunOutcome{}},
		KindReason:   {Reason: &ReasonOutcome{Phase: PhasePolicy, Reason: ReasonDryRun}},
		KindTerminal: {Terminal: &TerminalOutcome{Event: TerminalStart}},
		KindError:    {Error: &ErrorOutcome{Code: ErrTimeoutReported}},
	}

	for kind, arm := range arms {
		for otherKind := range arms {
			outcome := arm
			outcome.Kind = otherKind

			data, err := json.Marshal(outcome)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}

			_, ok := ParseOutcome(data)
			if ok != (kind == otherKind) {
				t.Errorf("kind %q with the %q arm: accepted = %v, want %v",
					otherKind, kind, ok, kind == otherKind)
			}
		}
	}
}

// TestOutcomeArmsCarryNoProse walks every arm's fields and fails on a string field the validator
// does not hold to a named vocabulary or a shape. The column's safety property is that there is
// nowhere in it to put free text; a new string field added without validation would quietly end
// that, and a formatter test would not notice.
func TestOutcomeArmsCarryNoProse(t *testing.T) {
	t.Parallel()

	// Every string-typed field the validator constrains, by arm struct and field name.
	validated := map[string]map[string]bool{
		"LifecycleOutcome": {"Op": true, "ObjectKind": true, "PriorState": true, "Mode": true},
		"DigestOutcome":    {"Change": true, "From": true, "To": true},
		"ReasonOutcome":    {"Phase": true, "Reason": true, "RegistryHost": true},
		"TerminalOutcome": {
			"Event":          true,
			"Node":           true,
			"EndReason":      true,
			"ProcessOutcome": true,
		},
		"ErrorOutcome":    {"Code": true, "Reason": true},
		"PruneOutcome":    {},
		"RunOutcome":      {},
		"DigestInstances": {},
	}

	outcomeType := reflect.TypeFor[Outcome]()

	for field := range outcomeType.Fields() {
		if field.Type.Kind() != reflect.Pointer {
			continue // the kind discriminator itself
		}

		walkArm(t, field.Type.Elem(), validated)
	}
}

func walkArm(t *testing.T, arm reflect.Type, validated map[string]map[string]bool) {
	t.Helper()

	known, ok := validated[arm.Name()]
	if !ok {
		t.Fatalf(
			"%s is not listed in the no-prose guard; validate its fields and list it",
			arm.Name(),
		)
	}

	for field := range arm.Fields() {
		fieldType := field.Type
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}

		//nolint:exhaustive // the default arm covers every kind that cannot carry text
		switch fieldType.Kind() {
		case reflect.String:
			if !known[field.Name] {
				t.Errorf("%s.%s is an unvalidated string field — it can carry free text",
					arm.Name(), field.Name)
			}
		case reflect.Struct:
			walkArm(t, fieldType, validated)
		case reflect.Slice, reflect.Array, reflect.Map:
			// A collection of strings is as good a place to hide prose as a string is, and the
			// validator has no rule for one. If an arm ever needs a list, give it a named element
			// type and a rule, then teach this guard about it.
			t.Errorf("%s.%s is a %s — the no-prose guard has no rule for collections",
				arm.Name(), field.Name, fieldType.Kind())
		default:
			// Numbers and bools carry no text.
		}
	}
}

// TestMarshalOutcome covers the write seam every later phase depends on: what an in-memory outcome
// becomes in the column, and that it survives the round trip back through ParseOutcome.
func TestMarshalOutcome(t *testing.T) {
	t.Parallel()

	t.Run("nil stores NULL", func(t *testing.T) {
		t.Parallel()

		evt := &Event{Action: "inventory.refresh"}

		stored := evt.MarshalOutcome()
		if stored.Valid {
			t.Errorf("stored = %q, want NULL", stored.String)
		}
	})

	t.Run("valid outcome round-trips", func(t *testing.T) {
		t.Parallel()

		evt := &Event{
			Action: "container.remove",
			Outcome: &Outcome{
				Kind: KindLifecycle,
				Lifecycle: &LifecycleOutcome{
					Op:         LifecycleRemove,
					ObjectKind: TargetContainer,
					PriorState: PriorExited,
				},
			},
		}

		stored := evt.MarshalOutcome()
		if !stored.Valid {
			t.Fatal("a valid outcome stored NULL")
		}

		parsed, ok := ParseOutcome([]byte(stored.String))
		if !ok {
			t.Fatalf("stored outcome %q did not parse back", stored.String)
		}

		if parsed.Kind != KindLifecycle || parsed.Lifecycle.PriorState != PriorExited {
			t.Errorf("round-tripped outcome = %+v, want the lifecycle arm intact", parsed)
		}
	})

	// A refused service update is the agent's code, carried through the allowlist: it must be
	// stored and read back, not dropped as a code this package does not name.
	t.Run("refused service update round-trips", func(t *testing.T) {
		t.Parallel()

		evt := &Event{
			Action: "service.restart",
			Outcome: &Outcome{
				Kind:  KindError,
				Error: &ErrorOutcome{Code: ErrorCode(wire.ErrorCodeServiceUpdateUnsupported)},
			},
		}

		stored := evt.MarshalOutcome()
		if !stored.Valid {
			t.Fatal("a refused service update stored NULL")
		}

		parsed, ok := ParseOutcome([]byte(stored.String))
		if !ok || parsed.Error == nil || parsed.Error.Code != ErrServiceUpdateUnsupported {
			t.Errorf(
				"round-tripped outcome = %+v, want code %q",
				parsed,
				ErrServiceUpdateUnsupported,
			)
		}
	})

	// An outcome is partly built from an agent's answer, and wire.ErrorCode is a bare string type.
	// Storing one unchecked would put prose — here a credential-bearing URL — into a column nothing
	// downstream redacts.
	t.Run("invalid outcome stores NULL", func(t *testing.T) {
		t.Parallel()

		evt := &Event{
			Action: "container.restart",
			Outcome: &Outcome{
				Kind:  KindError,
				Error: &ErrorOutcome{Code: "connect tcp://user:secret@host:2376 failed"},
			},
		}

		stored := evt.MarshalOutcome()
		if stored.Valid {
			t.Errorf("stored = %q, want NULL for an outcome that does not validate", stored.String)
		}
	})
}

// strings64 builds a 64-character run, the length of a sha256 hex digest.
func strings64(char byte) string {
	const digestHexLen = 64

	out := make([]byte, digestHexLen)
	for idx := range out {
		out[idx] = char
	}

	return string(out)
}

// TestPriorStateOf covers the mapping from a container inventory row's status word onto the closed
// vocabulary. The unknown arms matter most: passing a word through would build an outcome that
// fails validation and is stored as NULL, losing the whole record of what was removed.
func TestPriorStateOf(t *testing.T) {
	t.Parallel()

	cases := map[string]PriorState{
		"running":     PriorRunning,
		"exited":      PriorExited,
		"created":     PriorCreated,
		"paused":      PriorPaused,
		"restarting":  PriorRestarting,
		"removing":    PriorRemoving,
		"dead":        PriorDead,
		"stopped":     PriorStopped,
		"":            PriorUnknown,
		"hibernating": PriorUnknown,
		"Running":     PriorUnknown,
	}

	for status, want := range cases {
		t.Run(status, func(t *testing.T) {
			t.Parallel()

			if got := PriorStateOf(status); got != want {
				t.Errorf("PriorStateOf(%q) = %q, want %q", status, got, want)
			}
		})
	}
}

// TestLifecycle_Validates builds the outcome every lifecycle handler now supplies and checks it
// survives its own validator: one that does not is stored as NULL, which is the silent failure
// mode this whole union is meant to avoid.
func TestLifecycle_Validates(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		outcome *Outcome
	}{
		{
			"container remove with prior state",
			Lifecycle(LifecycleRemove, TargetContainer, PriorExited, ""),
		},
		{
			"service rolling restart",
			Lifecycle(LifecycleRestart, TargetService, "", ModeRolling),
		},
		{
			"network remove without state or mode",
			Lifecycle(LifecycleRemove, TargetNetwork, "", ""),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if !tc.outcome.Valid() {
				t.Fatalf("outcome %+v does not validate", tc.outcome.Lifecycle)
			}

			stored := MarshalOutcome(tc.outcome)
			if !stored.Valid {
				t.Fatal("a valid outcome must be stored, not dropped to NULL")
			}

			parsed, ok := ParseOutcome([]byte(stored.String))
			if !ok || parsed.Lifecycle == nil {
				t.Fatalf("stored outcome %q did not parse back into a lifecycle arm", stored.String)
			}

			if !reflect.DeepEqual(parsed.Lifecycle, tc.outcome.Lifecycle) {
				t.Errorf(
					"round-tripped arm = %+v, want %+v",
					parsed.Lifecycle,
					tc.outcome.Lifecycle,
				)
			}
		})
	}
}

// TestEndReasonOf covers the filter that stops a caller-supplied end cause from invalidating the
// whole terminal outcome. A session can be ended with an arbitrary cause string, and that value
// reaches this function.
func TestEndReasonOf(t *testing.T) {
	t.Parallel()

	cases := map[string]EndReason{
		"ended_by_operator":  EndEndedByOperator,
		"agent_disconnected": EndAgentDisconnected,
		"stopped":            EndAgentStopped,
		"idle_timeout":       EndIdleTimeout,
		"":                   "",
		"because I said so":  "",
		"Ended_By_Operator":  "",
	}

	for reason, want := range cases {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()

			if got := EndReasonOf(reason); got != want {
				t.Errorf("EndReasonOf(%q) = %q, want %q", reason, got, want)
			}
		})
	}
}

// TestHostOrEmpty: a hostname read out of the inventory is not guaranteed to look like one, and one
// that does not would take the outcome it is part of down to NULL.
func TestHostOrEmpty(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"pollux":            "pollux",
		"pollux.lan":        "pollux.lan",
		"registry.local:50": "registry.local:50",
		"[::1]:5000":        "[::1]:5000",
		"":                  "",
		"pollux (lab)":      "",
		"https://pollux":    "",
		"user:pw@pollux":    "",
	}

	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := HostOrEmpty(name); got != want {
				t.Errorf("HostOrEmpty(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

// TestDigestRefresh_StoresTheBareDigest: a Compose agent reports what its containers run as the
// repo digest it read from RepoDigests. That is the same image as its bare digest, so it is stored
// bare rather than dropped as unreadable; anything that is not a digest in either form still is.
func TestDigestRefresh_StoresTheBareDigest(t *testing.T) {
	t.Parallel()

	const digest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"

	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "bare", in: digest, want: digest},
		{name: "repo digest", in: "nginx@" + digest, want: digest},
		{name: "registry with a port", in: "localhost:5000/team/app@" + digest, want: digest},
		{name: "not a digest", in: "nginx@sha256:short", want: ""},
		{name: "empty", in: "", want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			outcome := DigestRefresh(DigestRefreshed, tc.in, tc.in, nil)
			if outcome.Digest.From != tc.want || outcome.Digest.To != tc.want {
				t.Errorf(
					"from/to = %q/%q, want %q",
					outcome.Digest.From,
					outcome.Digest.To,
					tc.want,
				)
			}

			if !outcome.Valid() {
				t.Errorf("outcome %+v does not validate", outcome.Digest)
			}
		})
	}
}

// TestProcessOutcomeOf: an outcome nobody named — an older agent's silence, or a value this
// package does not know — is unknown, never a claim about the process.
func TestProcessOutcomeOf(t *testing.T) {
	t.Parallel()

	cases := map[string]ProcessOutcome{
		"":            ProcessUnknown,
		"exited":      ProcessExited,
		"running":     ProcessRunning,
		"not_started": ProcessNotStarted,
		"zombie":      ProcessUnknown,
	}

	for reported, want := range cases {
		if got := ProcessOutcomeOf(reported); got != want {
			t.Errorf("ProcessOutcomeOf(%q) = %q, want %q", reported, got, want)
		}
	}
}
