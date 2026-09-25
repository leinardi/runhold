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

package dockerclient

import (
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
)

// TestNew_APIVersionRange: DOCKER_API_VERSION is the one way to configure the client that skips
// negotiation, and the SDK takes it without checking its range. The floor Runhold documents holds
// only if New refuses what the SDK cannot speak.
//
// Not parallel: t.Setenv changes the process environment.
func TestNew_APIVersionRange(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		refused bool
		// sentVersion is the version the pinned restart goes out under; the engine answers a
		// ping with pinnedAPIVersion, so an unset variable must negotiate down to it.
		sentVersion string
	}{
		{name: "unset negotiates with the daemon", env: "", sentVersion: pinnedAPIVersion},
		{name: "below the minimum", env: "1.39", refused: true},
		{name: "the minimum", env: "1.40", sentVersion: "1.40"},
		{name: "the maximum", env: "1.56", sentVersion: "1.56"},
		{name: "above the maximum", env: "1.57", refused: true},
		{name: "with a v prefix", env: "v1.44", sentVersion: "1.44"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engine := &recordingEngine{
				routes: map[string]cannedResponse{
					"POST /containers/" + pinContainerID + "/restart": noContent(),
				},
			}

			srv := httptest.NewServer(engine)
			t.Cleanup(srv.Close)

			t.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
			t.Setenv("DOCKER_TLS_VERIFY", "")
			t.Setenv("DOCKER_CERT_PATH", "")
			t.Setenv("DOCKER_API_VERSION", tc.env)

			cli, err := New()
			if tc.refused {
				if !errors.Is(err, errAPIVersionUnsupported) {
					t.Fatalf(
						"New() with DOCKER_API_VERSION=%s: err = %v, want refused",
						tc.env,
						err,
					)
				}

				return
			}

			if err != nil {
				t.Fatalf("New() with DOCKER_API_VERSION=%q: %v", tc.env, err)
			}

			t.Cleanup(func() { _ = cli.Close() })

			err = cli.RestartContainer(t.Context(), pinContainerID)
			if err != nil {
				t.Fatalf("restart: %v", err)
			}

			want := "POST /v" + tc.sentVersion + "/containers/" + pinContainerID + "/restart"
			if got := engine.sentPaths(); !slices.Contains(got, want) {
				t.Errorf("paths sent = %v, want %s among them", got, want)
			}
		})
	}
}
