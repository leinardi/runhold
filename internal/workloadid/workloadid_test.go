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

package workloadid_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/workloadid"
)

// TestRoundTrip: an id is only useful if what comes back out is what went in — the identity is
// carried entirely by the id, since nothing persists it.
func TestRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("compose", func(t *testing.T) {
		t.Parallel()

		id := workloadid.Compose("agent-1", "media", "web")

		parsed, err := workloadid.Parse(id)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}

		if parsed.Kind != workloadid.KindCompose {
			t.Errorf("kind = %q, want compose", parsed.Kind)
		}

		if parsed.AgentID != "agent-1" || parsed.Project != "media" || parsed.Service != "web" {
			t.Errorf("decoded = %+v, want the identity it was built from", parsed)
		}
	})

	t.Run("standalone", func(t *testing.T) {
		t.Parallel()

		parsed, err := workloadid.Parse(workloadid.Standalone("agent-1", "ctr-abc"))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}

		if parsed.Kind != workloadid.KindStandalone || parsed.ContainerID != "ctr-abc" {
			t.Errorf("decoded = %+v, want the standalone identity", parsed)
		}
	})
}

// TestSwarmIDsStayBare is the compatibility guarantee that decides the whole scheme: every deep
// link shipped before v0.6 points at a bare service ID, and re-encoding those would break them all.
func TestSwarmIDsStayBare(t *testing.T) {
	t.Parallel()

	const serviceID = "abc123def456"

	if workloadid.Swarm(serviceID) != serviceID {
		t.Fatalf("Swarm(%q) = %q, want it unchanged", serviceID, workloadid.Swarm(serviceID))
	}

	parsed, err := workloadid.Parse(serviceID)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if parsed.Kind != workloadid.KindSwarm || parsed.ServiceID != serviceID {
		t.Errorf("decoded = %+v, want the bare service id", parsed)
	}
}

// TestIDsSurviveAURLPathSegment: an id with a separator in it is an id no detail route can address,
// which is the defect the encoding exists to prevent.
func TestIDsSurviveAURLPathSegment(t *testing.T) {
	t.Parallel()

	ids := []string{
		workloadid.Compose("agent-1", "media/with-slash", "web?weird"),
		workloadid.Standalone("agent-1", "ctr/with-slash"),
	}

	for _, id := range ids {
		if strings.ContainsAny(id, "/?#%") {
			t.Errorf("id %q contains a character a path segment cannot carry", id)
		}
	}
}

// TestKindComesFromThePrefixNotTheShape: a Docker ID and a base64url payload are both opaque
// strings, so a decoder that guessed from shape would eventually point an action at another object.
func TestKindComesFromThePrefixNotTheShape(t *testing.T) {
	t.Parallel()

	// A service ID that happens to look like a payload is still a service ID.
	parsed, err := workloadid.Parse("eyJ2IjoxfQ")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if parsed.Kind != workloadid.KindSwarm {
		t.Errorf("kind = %q, want swarm: nothing prefixed it", parsed.Kind)
	}
}

// TestMalformedIDsAreRefused: an id this package could not have produced is an error, not a
// half-decoded identity that would address something arbitrary.
func TestMalformedIDsAreRefused(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"empty":               "",
		"not base64":          "cmp_!!!!",
		"not an object":       "cmp_" + encodeRaw(t, `"just a string"`),
		"unknown version":     "cmp_" + encodeRaw(t, `{"v":99,"project":"p","service":"s"}`),
		"missing service":     "cmp_" + encodeRaw(t, `{"v":1,"project":"p"}`),
		"missing container":   "ctr_" + encodeRaw(t, `{"v":1,"agentId":"a"}`),
		"empty compose parts": "cmp_" + encodeRaw(t, `{"v":1}`),
	}

	for name, id := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := workloadid.Parse(id)
			if !errors.Is(err, workloadid.ErrMalformed) {
				t.Errorf("Parse(%q) = %v, want ErrMalformed", id, err)
			}
		})
	}
}

// TestEncodingMatchesTheBrowser locks the wire form the TypeScript encoder produces
// (web/src/lib/workloadId.ts). The two are separate implementations of one format: if they drift,
// a link the UI mints stops resolving on the server, and nothing else would catch it.
func TestEncodingMatchesTheBrowser(t *testing.T) {
	t.Parallel()

	// base64url, unpadded, of {"v":1,"agentId":"agent-1","project":"media","service":"web"} — the
	// exact bytes JSON.stringify + btoa produce for the same fields in the same order.
	const want = "cmp_eyJ2IjoxLCJhZ2VudElkIjoiYWdlbnQtMSIsInByb2plY3QiOiJtZWRpYSIsInNlcnZpY2UiOiJ3ZWIifQ"

	if got := workloadid.Compose("agent-1", "media", "web"); got != want {
		t.Errorf(
			"Compose(...) = %q, want %q — the Go and TypeScript encoders must agree",
			got,
			want,
		)
	}

	// The characters the two encoders disagree about unless told otherwise: Go's json.Marshal
	// escapes &, < and > as \u0026 and friends, JSON.stringify does not. Project and service names
	// are arbitrary strings, so "black&white" is a name someone will have, and the mismatch would
	// make the link the UI mints address nothing.
	const wantEscaped = "cmp_eyJ2IjoxLCJhZ2VudElkIjoiYWdlbnQtMSIsInByb2plY3QiOiJibGFjayZ3aGl0ZSIsInNlcnZpY2UiOiJ3ZWI8MT4ifQ"

	if got := workloadid.Compose("agent-1", "black&white", "web<1>"); got != wantEscaped {
		t.Errorf("Compose(...) = %q, want %q — HTML escaping must not creep in", got, wantEscaped)
	}
}

func encodeRaw(t *testing.T, payload string) string {
	t.Helper()

	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}
