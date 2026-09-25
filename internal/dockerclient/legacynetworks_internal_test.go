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
	"strings"
	"testing"
)

// pinLegacyServiceInspect is a service created through the pre-1.44 API with its network attached
// at the top level of the spec, as an API 1.47 daemon still reports it.
const pinLegacyServiceInspect = `{
  "ID": "svc1",
  "Version": {"Index": 7},
  "Spec": {
    "Name": "legacy",
    "TaskTemplate": {
      "ContainerSpec": {"Image": "registry.example/legacy:1@` + pinDigestOld + `"},
      "ForceUpdate": 0, "Runtime": "container"
    },
    "Mode": {"Replicated": {"Replicas": 1}},
    "Networks": [{"Target": "secret-backend-net", "Aliases": ["legacy"]}]
  }
}`

func TestRefuseLegacyNetworks(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		raw     string
		refused bool
	}{
		{name: "top-level networks", raw: pinLegacyServiceInspect, refused: true},
		{name: "task template networks only", raw: pinServiceInspect},
		{name: "empty top-level list", raw: `{"Spec": {"Networks": []}}`},
		{name: "null top-level list", raw: `{"Spec": {"Networks": null}}`},
		{name: "no spec networks at all", raw: `{"Spec": {"Name": "x"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := refuseLegacyNetworks([]byte(tc.raw))
			if errors.Is(err, ErrServiceUpdateUnsupported) != tc.refused {
				t.Fatalf("err = %v, want refused %t", err, tc.refused)
			}

			if !tc.refused && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
}

// TestLegacyNetworks_UpdateIsNeverSent drives both service updates against a legacy service: each
// is refused after the inspect, with nothing sent that could change the service, and the refusal
// names the remedy without repeating anything from the spec.
func TestLegacyNetworks_UpdateIsNeverSent(t *testing.T) {
	t.Parallel()

	cases := map[string]func(cli *Client) error{
		"restart": func(cli *Client) error { return cli.RestartService(t.Context(), pinServiceID) },
		"refresh": func(cli *Client) error {
			return cli.RefreshServiceImageDigest(t.Context(), pinServiceID, pinDigestNew)
		},
	}

	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, map[string]cannedResponse{
				"GET /services/" + pinServiceID:              jsonResponse(pinLegacyServiceInspect),
				"POST /services/" + pinServiceID + "/update": jsonResponse(`{"Warnings": null}`),
			})

			err := act(cli)
			if !errors.Is(err, ErrServiceUpdateUnsupported) {
				t.Fatalf("err = %v, want ErrServiceUpdateUnsupported", err)
			}

			if !strings.Contains(err.Error(), "redeploy") {
				t.Errorf("err = %q, want it to name the remedy", err)
			}

			if strings.Contains(err.Error(), "secret-backend-net") {
				t.Errorf("err = %q carries a value from the spec", err)
			}

			assertWire(t, engine, "GET /services/"+pinServiceID+"?insertDefaults=false")
		})
	}
}
