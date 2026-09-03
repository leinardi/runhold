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

package images_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/images"
	"github.com/leinardi/runhold/internal/db"
)

const sizeTestRef = "nginx:1.2.3"

type sizeImageItem struct {
	ImageRef  string `json:"imageRef"`
	SizeBytes *int64 `json:"sizeBytes"`
	Nodes     []struct {
		NodeID    string `json:"nodeId"`
		Platform  string `json:"platform"`
		SizeBytes *int64 `json:"sizeBytes"`
	} `json:"nodes"`
}

func listImagesForSize(t *testing.T, queries *db.Queries) []sizeImageItem {
	t.Helper()

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/images",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []sizeImageItem `json:"items"`
	}

	err := json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	return resp.Items
}

// seedSizeCluster builds the shape sizes exist to describe: one reference, two nodes of different
// architectures, and one check row per platform.
func seedSizeCluster(t *testing.T, queries *db.Queries, sizes map[string]sql.NullInt64) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-1",
		Name:        "svc-1",
		Mode:        "replicated",
		ImageRef:    sizeTestRef,
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("seed service: %v", err)
	}

	arches := map[string]string{"node-amd": "amd64", "node-arm": "arm64"}

	for nodeID, arch := range arches {
		nodeErr := queries.UpsertNode(ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID,
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          arch,
			CollectedAt:   now,
		})
		if nodeErr != nil {
			t.Fatalf("seed node %q: %v", nodeID, nodeErr)
		}

		taskErr := queries.UpsertTask(ctx, &db.UpsertTaskParams{
			TaskID:       "task-" + nodeID,
			ServiceID:    sql.NullString{String: "svc-1", Valid: true},
			NodeID:       sql.NullString{String: nodeID, Valid: true},
			ImageRef:     sizeTestRef,
			CurrentState: "running",
			DesiredState: "running",
			CollectedAt:  now,
		})
		if taskErr != nil {
			t.Fatalf("seed task on %q: %v", nodeID, taskErr)
		}
	}

	for platform, size := range sizes {
		checkErr := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
			ImageRef:      sizeTestRef,
			Platform:      platform,
			RemoteDigest:  sql.NullString{String: "sha256:" + platform, Valid: true},
			LastCheckAt:   time.Now().UTC().Unix(),
			LastSuccessAt: sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
			SizeBytes:     size,
		})
		if checkErr != nil {
			t.Fatalf("seed check for %q: %v", platform, checkErr)
		}
	}
}

// TestImagesList_SizeIsReportedPerNodePlatform: one reference, two architectures, two sizes. A
// single row-level number cannot describe both, which is why the node entries carry their own.
func TestImagesList_SizeIsReportedPerNodePlatform(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedSizeCluster(t, queries, map[string]sql.NullInt64{
		"linux/amd64": {Int64: 42_000_000, Valid: true},
		"linux/arm64": {Int64: 39_000_000, Valid: true},
	})

	items := listImagesForSize(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	byPlatform := map[string]*int64{}
	for _, node := range items[0].Nodes {
		byPlatform[node.Platform] = node.SizeBytes
	}

	for platform, want := range map[string]int64{"linux/amd64": 42_000_000, "linux/arm64": 39_000_000} {
		got := byPlatform[platform]
		if got == nil {
			t.Errorf("%s node carries no size", platform)

			continue
		}

		if *got != want {
			t.Errorf("%s node size = %d, want %d", platform, *got, want)
		}
	}

	if items[0].SizeBytes == nil {
		t.Error("the row carries no size, though a check established one")
	}
}

// TestImagesList_NodeSizesComeFromTheWinningService: two services can declare one reference and
// resolve to different images through a runhold.declared-image override. The row reports the
// winning service's check data, so the node sizes have to come from the same service — stamping
// the other one's per-platform sizes onto these nodes would describe an image this row does not
// report anywhere else.
func TestImagesList_NodeSizesComeFromTheWinningService(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	seedSizeCluster(t, queries, map[string]sql.NullInt64{
		"linux/amd64": {Int64: 42_000_000, Valid: true},
	})

	// The second service declares the same reference but overrides to a different image, whose
	// check carries a size of its own for the same platform.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-2",
		Name:      "svc-2",
		Mode:      "replicated",
		ImageRef:  sizeTestRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/other:1.0.0"}`,
			Valid:  true,
		},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed overriding service: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      "ghcr.io/org/other:1.0.0",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:other", Valid: true},
		LastCheckAt:   time.Now().UTC().Unix(),
		LastSuccessAt: sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
		SizeBytes:     sql.NullInt64{Int64: 999_000_000, Valid: true},
	})
	if err != nil {
		t.Fatalf("seed overriding check: %v", err)
	}

	items := listImagesForSize(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	// Whichever service wins the row, the two answers have to come from it: the row-level size and
	// the size on the node running that platform describe the same image or they describe none.
	if items[0].SizeBytes == nil {
		t.Fatal("the row carries no size, though both candidate services have one")
	}

	for _, node := range items[0].Nodes {
		if node.Platform != "linux/amd64" {
			continue
		}

		if node.SizeBytes == nil {
			t.Fatal("the amd64 node carries no size, though its platform was checked and sized")
		}

		if *node.SizeBytes != *items[0].SizeBytes {
			t.Errorf(
				"amd64 node size = %d but the row reports %d: the two came from different services",
				*node.SizeBytes,
				*items[0].SizeBytes,
			)
		}
	}
}

// TestImagesList_UnsizedPlatformReportsNothing: absent means "no check has sized this", which is a
// different fact from zero bytes and must not be rendered as one.
func TestImagesList_UnsizedPlatformReportsNothing(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedSizeCluster(t, queries, map[string]sql.NullInt64{
		"linux/amd64": {Int64: 42_000_000, Valid: true},
		"linux/arm64": {},
	})

	items := listImagesForSize(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	for _, node := range items[0].Nodes {
		if node.Platform == "linux/arm64" && node.SizeBytes != nil {
			t.Errorf("arm64 node size = %d, want absent: nothing has sized that platform",
				*node.SizeBytes)
		}
	}
}
