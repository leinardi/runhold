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
	"encoding/json"
	"testing"
	"time"
)

// An API 1.52+ daemon answers GET /system/df in another shape: each category is an object with
// the daemon's own totals, and its objects are listed only when the request is verbose. The
// figures Runhold reports are computed from the objects either way, so the same engine state has
// to produce the same figures in both shapes -- the ones TestComputedPin_DiskUsage and
// TestComputedPin_PrunePlan pin against the API 1.47 shape.

// modernDiskUsage re-expresses pinDiskUsage in the API 1.52+ shape. The daemon totals are set to
// figures nothing should agree with, so a computation that read them instead of the objects fails.
func modernDiskUsage(t *testing.T) string {
	t.Helper()

	var legacy map[string]json.RawMessage

	err := json.Unmarshal([]byte(pinDiskUsage), &legacy)
	if err != nil {
		t.Fatalf("decode the API 1.47 fixture: %v", err)
	}

	category := func(totalSize json.RawMessage, items json.RawMessage) map[string]any {
		return map[string]any{
			"ActiveCount": 99,
			"TotalCount":  99,
			"Reclaimable": 987654321,
			"TotalSize":   totalSize,
			"Items":       items,
		}
	}

	modern := map[string]any{
		// TotalSize is the daemon's own layer total, which is what LayersSize was.
		"ImageUsage":      category(legacy["LayersSize"], legacy["Images"]),
		"ContainerUsage":  category(json.RawMessage("123456789"), legacy["Containers"]),
		"VolumeUsage":     category(json.RawMessage("123456789"), legacy["Volumes"]),
		"BuildCacheUsage": category(json.RawMessage("123456789"), legacy["BuildCache"]),
	}

	encoded, err := json.Marshal(modern)
	if err != nil {
		t.Fatalf("encode the API 1.52+ fixture: %v", err)
	}

	return string(encoded)
}

func TestDiskUsage_SameFiguresInBothResponseShapes(t *testing.T) {
	t.Parallel()

	want := ReclaimableUsage{Images: 5000, Containers: 287, Volumes: 766, BuildCache: 380}

	for _, version := range []string{"1.52", "1.56"} {
		t.Run("API "+version, func(t *testing.T) {
			t.Parallel()

			cli, engine := startRecordingEngine(t, &recordingEngine{
				apiVersion: version,
				routes: map[string]cannedResponse{
					"GET /system/df": jsonResponse(modernDiskUsage(t)),
				},
			})

			got, err := cli.DiskUsage(t.Context(), DiskUsageOptions{Volumes: true})
			if err != nil {
				t.Fatalf("disk usage: %v", err)
			}

			if *got != want {
				t.Errorf("reclaimable = %+v, want %+v", *got, want)
			}

			assertWire(
				t,
				engine,
				"GET /system/df?type=image&type=container&type=build-cache&type=volume",
			)
		})
	}
}

// TestPrunePlan_SameFiguresInBothResponseShapes: the build-cache and volume plans read the disk
// usage too, and a plan made against either shape is the plan TestComputedPin_PrunePlan pins.
func TestPrunePlan_SameFiguresInBothResponseShapes(t *testing.T) {
	t.Parallel()

	policies := map[string]PrunePolicy{
		"protected, with an until window": {
			Until: 24 * time.Hour, BuildCache: true, Volumes: true, DryRun: true,
		},
		"protect override, no window": {
			BuildCache: true, Volumes: true, ProtectOverride: true, DryRun: true,
		},
	}

	wants := map[string]PruneResult{
		"protected, with an until window": {
			BuildCache: &PruneCategoryResult{Count: 3, SpaceReclaimed: 720},
			Volumes:    &PruneCategoryResult{Count: 1, SpaceReclaimed: 700},
		},
		"protect override, no window": {
			BuildCache: &PruneCategoryResult{Count: 4, SpaceReclaimed: 780},
			Volumes:    &PruneCategoryResult{Count: 2, SpaceReclaimed: 755},
		},
	}

	for name, policy := range policies {
		for _, version := range []string{pinnedAPIVersion, "1.52", "1.56"} {
			t.Run(name+" at API "+version, func(t *testing.T) {
				t.Parallel()

				body := pinDiskUsage
				if version != pinnedAPIVersion {
					body = modernDiskUsage(t)
				}

				cli, _ := startRecordingEngine(t, &recordingEngine{
					apiVersion: version,
					routes:     map[string]cannedResponse{"GET /system/df": jsonResponse(body)},
				})

				got, err := cli.PruneNode(t.Context(), policy)
				if err != nil {
					t.Fatalf("prune plan: %v", err)
				}

				want := wants[name]
				assertPruneResult(t, got, &want)
			})
		}
	}
}
