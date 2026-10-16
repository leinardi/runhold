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
package workloads_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func seedCheck(t *testing.T, queries *db.Queries, imageRef, remoteDigest string) {
	t.Helper()

	now := time.Now().UTC().Unix()

	err := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      imageRef,
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: remoteDigest, Valid: remoteDigest != ""},
		LastCheckAt:   now,
		LastSuccessAt: sql.NullInt64{Int64: now, Valid: true},
	})
	if err != nil {
		t.Fatalf("seed image check %q: %v", imageRef, err)
	}
}

// TestWorkloads_RemoteDigestComesFromTheCheck: the Image & update card names the digest the
// registry resolved beside the running one, for a Swarm service and a container-backed workload
// alike, and says nothing when no check has resolved one.
func TestWorkloads_RemoteDigestComesFromTheCheck(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:1.2.3", desired: 1, running: 1,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-1", name: "media-web-1", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	seedCheck(t, queries, "api:1.2.3", "sha256:aaaa")
	seedCheck(t, queries, "nginx:1", "sha256:bbbb")

	want := map[string]string{"api": "sha256:aaaa", "web": "sha256:bbbb", "solo": ""}

	items := listWorkloads(t, queries, "").Items
	if len(items) != len(want) {
		t.Fatalf("workloads = %v, want %d", namesOf(items), len(want))
	}

	for _, item := range items {
		got := ""
		if item.RemoteDigest != nil {
			got = *item.RemoteDigest
		}

		if got != want[item.Name] {
			t.Errorf("%s: remoteDigest = %q, want %q", item.Name, got, want[item.Name])
		}
	}
}

// TestWorkloads_RepoDigestOnTheIndexReadsCurrentAndUniform: a container's digest arrives as the repo
// digest the agent picked from RepoDigests, and two instances on the same image can carry it under
// different repositories. The workload compares it bare: both instances run one image, the digest
// it serves is bare, and a repo digest naming the index the check resolved is current.
func TestWorkloads_RepoDigestOnTheIndexReadsCurrentAndUniform(t *testing.T) {
	t.Parallel()

	const (
		platformDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		indexDigest    = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	)

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-1", name: "media-web-1", project: "media", service: "web",
		image: "nginx:1", status: "running", imageDigest: "nginx@" + indexDigest,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-2", name: "media-web-2", project: "media", service: "web",
		image: "nginx:1", status: "running", imageDigest: "mirror.example/nginx@" + indexDigest,
	})

	now := time.Now().UTC().Unix()

	err := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      "nginx:1",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: platformDigest, Valid: true},
		IndexDigest:   sql.NullString{String: indexDigest, Valid: true},
		LastCheckAt:   now,
		LastSuccessAt: sql.NullInt64{Int64: now, Valid: true},
	})
	if err != nil {
		t.Fatalf("seed image check: %v", err)
	}

	items := listWorkloads(t, queries, "").Items
	if len(items) != 1 {
		t.Fatalf("workloads = %v, want one", namesOf(items))
	}

	wkl := items[0]

	if wkl.ImageState != "uniform" {
		t.Errorf("imageState = %q, want uniform", wkl.ImageState)
	}

	if wkl.ImageDigest == nil || *wkl.ImageDigest != indexDigest {
		t.Errorf("imageDigest = %v, want the bare %q", wkl.ImageDigest, indexDigest)
	}

	if wkl.UpdateState == nil || *wkl.UpdateState != "current" {
		t.Errorf("updateState = %v, want current", wkl.UpdateState)
	}
}
