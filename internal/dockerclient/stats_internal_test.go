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
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
)

// TestCgroupAccounting pins the allow-list: only the drivers known to give each container its own
// cgroup confirm anything, and every other answer, empty included, names why it does not.
func TestCgroupAccounting(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"cgroupfs": AccountingConfirmed,
		"systemd":  AccountingConfirmed,
		"none":     AccountingCgroupDriverNone,
		"":         AccountingCgroupDriverUnknown,
		"Systemd":  AccountingCgroupDriverUnknown,
		"other":    AccountingCgroupDriverUnknown,
	}

	for driver, want := range cases {
		if got := CgroupAccounting(driver); got != want {
			t.Errorf("CgroupAccounting(%q) = %q, want %q", driver, got, want)
		}
	}
}

// TestContainerStats_Accounting: the engine's answer to docker info travels with every reading,
// and no answer at all is reported as such. Either way the container is still sampled, because an
// unconfirmed figure may well be right and the console shows it with a warning.
func TestContainerStats_Accounting(t *testing.T) {
	t.Parallel()

	info := func(driver string) cannedResponse {
		return jsonResponse(
			`{"ID": "ENGINE-1", "CgroupDriver": "` + driver + `", "CgroupVersion": "2"}`,
		)
	}

	cases := []struct {
		name string
		info cannedResponse
		want string
	}{
		{name: "cgroupfs", info: info("cgroupfs"), want: AccountingConfirmed},
		{name: "systemd", info: info("systemd"), want: AccountingConfirmed},
		{name: "none", info: info("none"), want: AccountingCgroupDriverNone},
		{name: "empty driver", info: info(""), want: AccountingCgroupDriverUnknown},
		{name: "unknown driver", info: info("other"), want: AccountingCgroupDriverUnknown},
		{
			name: "info fails",
			info: cannedResponse{
				status: http.StatusInternalServerError,
				body:   `{"message":"boom"}`,
			},
			want: AccountingEngineInfoFailed,
		},
		{
			name: "info is malformed",
			info: jsonResponse(`{"CgroupDriver": `),
			want: AccountingEngineInfoFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cli, engine := newRecordingClient(t, map[string]cannedResponse{
				"GET /info": tc.info,
				"GET /containers/" + pinContainerID + "/stats": jsonResponse(pinStats),
			})

			samples, err := cli.ContainerStats(t.Context(), []string{pinContainerID})
			if err != nil {
				t.Fatalf("stats: %v", err)
			}

			stats := "GET /containers/" + pinContainerID + "/stats?stream=0"
			if !slices.Contains(engine.recorded(), stats) {
				t.Errorf("requests = %v, want the container sampled regardless", engine.recorded())
			}

			if len(samples) != 1 {
				t.Fatalf("samples = %+v, want one", samples)
			}

			got := samples[0]
			if got.Err != "" || got.MemoryBytes != 100000000 {
				t.Errorf("sample = %+v, want the reading kept", got)
			}

			if got.Accounting != tc.want {
				t.Errorf("accounting = %q, want %q", got.Accounting, tc.want)
			}
		})
	}
}

// TestContainerStats_FailedSampleCarriesNoAccounting: a sample that failed has no figures for the
// accounting to qualify, so it reports the failure alone.
func TestContainerStats_FailedSampleCarriesNoAccounting(t *testing.T) {
	t.Parallel()

	// No stats route: the fake engine answers 404, as the daemon does for a removed container.
	cli, _ := newRecordingClient(t, map[string]cannedResponse{"GET /info": jsonResponse(pinInfo)})

	samples, err := cli.ContainerStats(t.Context(), []string{pinContainerID})
	if err != nil {
		t.Fatalf("stats: %v", err)
	}

	if len(samples) != 1 || samples[0].Err == "" || samples[0].Accounting != "" {
		t.Errorf("samples = %+v, want one failure without accounting", samples)
	}
}

// TestContainerStats_EmptyBatchAsksNothing: nothing to sample means no docker info either.
func TestContainerStats_EmptyBatchAsksNothing(t *testing.T) {
	t.Parallel()

	cli, engine := newRecordingClient(
		t,
		map[string]cannedResponse{"GET /info": jsonResponse(pinInfo)},
	)

	samples, err := cli.ContainerStats(t.Context(), nil)
	if err != nil || samples != nil {
		t.Fatalf("ContainerStats(nil) = %v, %v; want nil, nil", samples, err)
	}

	if got := engine.recorded(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

// TestContainerStats_CanceledBeforeInfo: a context that ends while docker info is asked fails the
// whole batch with the context's error, as a cancellation during sampling does, instead of turning
// into an engine_info_failed reading on every container.
func TestContainerStats_CanceledBeforeInfo(t *testing.T) {
	t.Parallel()

	cli, _ := newRecordingClient(t, map[string]cannedResponse{
		"GET /info": jsonResponse(pinInfo),
		"GET /containers/" + pinContainerID + "/stats": jsonResponse(pinStats),
	})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := cli.ContainerStats(ctx, []string{pinContainerID})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's own cancellation", err)
	}
}
