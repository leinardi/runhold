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

package services_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/db"
)

// TestServicesList_ReleasePerTargetPolicy: one release row, three services running the reference,
// three different answers.
//
// The row is keyed by image reference and shared by everyone using it, so the projection has to
// apply each service's own policy. Reporting the row verbatim would tell a service that opted out
// about a release it asked not to hear about, and would credit its policy source to whichever
// service happened to be looked at first.
func TestServicesList_ReleasePerTargetPolicy(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	seeds := []struct {
		id     string
		labels string
	}{
		{id: "svc-off", labels: `{"runhold.release-check":"off"}`},
		{id: "svc-labeled", labels: `{"runhold.release-check":"semver"}`},
		{id: "svc-default", labels: ""},
	}

	for _, seed := range seeds {
		err := queries.UpsertService(ctx, &db.UpsertServiceParams{
			ServiceID:   seed.id,
			Name:        seed.id,
			Mode:        "replicated",
			ImageRef:    "nginx:1.2.3",
			Labels:      sql.NullString{String: seed.labels, Valid: seed.labels != ""},
			CollectedAt: now.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("seed service %q: %v", seed.id, err)
		}
	}

	err := queries.UpsertImageReleaseCheck(ctx, &db.UpsertImageReleaseCheckParams{
		ImageRef:       "nginx:1.2.3",
		Repository:     "index.docker.io/library/nginx",
		RunningTag:     "1.2.3",
		Status:         "major-available",
		LatestMajor:    sql.NullString{String: "2.0.0", Valid: true},
		CandidatesJSON: `[{"tag":"2.0.0","kind":"major"}]`,
		CheckedAt:      now.Unix(),
		LastSuccessAt:  sql.NullInt64{Int64: now.Unix(), Valid: true},
	})
	if err != nil {
		t.Fatalf("seed release check: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []struct {
			ServiceID   string  `json:"serviceId"`
			UpdateState *string `json:"updateState"`
			Release     *struct {
				Status       string `json:"status"`
				PolicySource string `json:"policySource"`
				LatestMajor  string `json:"latestMajor"`
			} `json:"release"`
		} `json:"items"`
	}

	decErr := json.NewDecoder(rec.Body).Decode(&resp)
	if decErr != nil {
		t.Fatalf("decode: %v", decErr)
	}

	byID := make(map[string]int, len(resp.Items))
	for idx := range resp.Items {
		byID[resp.Items[idx].ServiceID] = idx
	}

	want := map[string]struct {
		status string
		source string
	}{
		"svc-off":     {status: "disabled", source: "label"},
		"svc-labeled": {status: "major-available", source: "label"},
		"svc-default": {status: "major-available", source: "default"},
	}

	for id, expected := range want {
		idx, ok := byID[id]
		if !ok {
			t.Fatalf("service %q missing from the listing", id)
		}

		item := resp.Items[idx]
		if item.Release == nil {
			t.Fatalf("service %q carries no release object", id)
		}

		if item.Release.Status != expected.status {
			t.Errorf("%s release.status = %q, want %q", id, item.Release.Status, expected.status)
		}

		if item.Release.PolicySource != expected.source {
			t.Errorf(
				"%s release.policySource = %q, want %q",
				id, item.Release.PolicySource, expected.source,
			)
		}
	}

	// The overlay follows the same policy: the service that opted out is not moved to
	// major-available by a release it asked not to be told about.
	offState := resp.Items[byID["svc-off"]].UpdateState
	if offState != nil && *offState == "major-available" {
		t.Error("a service that turned release detection off was still raised to major-available")
	}
}
