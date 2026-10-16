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

package containers_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

// malformedDigests is what a damaged repo_digests_json column could hold. It must never reach a
// response body, so the tests look for its marker as well as for the null.
const malformedDigests = `{"damaged-marker": [`

type imageFactsCase struct {
	name            string
	params          db.UpsertContainerParams
	wantRepoDigests string
	wantPlatform    string
}

func imageFactsCases() []imageFactsCase {
	valid := func(value string) sql.NullString { return sql.NullString{String: value, Valid: true} }

	return []imageFactsCase{
		{
			name: "populated",
			params: db.UpsertContainerParams{
				ContainerID:     "ctr-populated",
				RepoDigestsJSON: valid(`["nginx@sha256:aaa","mirror.example/nginx@sha256:aaa"]`),
				PlatformOS:      valid("linux"),
				PlatformArch:    valid("arm64"),
			},
			wantRepoDigests: `["nginx@sha256:aaa","mirror.example/nginx@sha256:aaa"]`,
			wantPlatform:    `"linux/arm64"`,
		},
		{
			name:            "null columns",
			params:          db.UpsertContainerParams{ContainerID: "ctr-null"},
			wantRepoDigests: "null",
			wantPlatform:    "null",
		},
		{
			name: "malformed stored digests",
			params: db.UpsertContainerParams{
				ContainerID:     "ctr-malformed",
				RepoDigestsJSON: valid(malformedDigests),
				PlatformOS:      valid("linux"),
				PlatformArch:    valid("amd64"),
			},
			wantRepoDigests: "null",
			wantPlatform:    `"linux/amd64"`,
		},
		{
			name: "os without arch",
			params: db.UpsertContainerParams{
				ContainerID:  "ctr-half-platform",
				PlatformOS:   valid("linux"),
				PlatformArch: valid(""),
			},
			wantRepoDigests: "null",
			wantPlatform:    "null",
		},
		{
			name: "os with a NULL arch",
			params: db.UpsertContainerParams{
				ContainerID: "ctr-null-arch",
				PlatformOS:  valid("linux"),
			},
			wantRepoDigests: "null",
			wantPlatform:    "null",
		},
	}
}

func seedImageFacts(t *testing.T) *db.Queries {
	t.Helper()

	queries := dbtest.Queries(t)

	cases := imageFactsCases()
	for i := range cases {
		params := cases[i].params
		params.ImageRef = "nginx:1.27"
		params.Status = "running"
		apitest.SeedContainer(t, queries, &params)
	}

	return queries
}

// requireImageFacts checks one serialized container: both fields present, with the values wanted.
// Present matters as much as the value: the client reads a missing key and a null differently only
// by accident, so the contract is that both are always sent.
func requireImageFacts(t *testing.T, raw json.RawMessage, tc *imageFactsCase) {
	t.Helper()

	if strings.Contains(string(raw), "damaged-marker") {
		t.Errorf("%s: the malformed stored value was echoed back: %s", tc.name, raw)
	}

	var fields map[string]json.RawMessage

	err := json.Unmarshal(raw, &fields)
	if err != nil {
		t.Fatalf("%s: decode container: %v", tc.name, err)
	}

	gotDigests, ok := fields["repoDigests"]
	if !ok || string(gotDigests) != tc.wantRepoDigests {
		t.Errorf(
			"%s: repoDigests: got %s (present %v), want %s",
			tc.name,
			gotDigests,
			ok,
			tc.wantRepoDigests,
		)
	}

	gotPlatform, ok := fields["platform"]
	if !ok || string(gotPlatform) != tc.wantPlatform {
		t.Errorf(
			"%s: platform: got %s (present %v), want %s",
			tc.name,
			gotPlatform,
			ok,
			tc.wantPlatform,
		)
	}
}

func TestContainersList_ImageFacts(t *testing.T) {
	t.Parallel()

	hdl := containers.New(seedImageFacts(t), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/containers",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []json.RawMessage `json:"items"`
	}](t, rec)

	byID := make(map[string]json.RawMessage, len(body.Items))

	for _, item := range body.Items {
		var ident struct {
			ContainerID string `json:"containerId"`
		}

		err := json.Unmarshal(item, &ident)
		if err != nil {
			t.Fatalf("decode item: %v", err)
		}

		byID[ident.ContainerID] = item
	}

	cases := imageFactsCases()
	for i := range cases {
		tc := &cases[i]

		raw, ok := byID[tc.params.ContainerID]
		if !ok {
			t.Errorf("%s: container %q missing from the list", tc.name, tc.params.ContainerID)

			continue
		}

		requireImageFacts(t, raw, tc)
	}
}

func TestContainersGet_ImageFacts(t *testing.T) {
	t.Parallel()

	hdl := containers.New(seedImageFacts(t), nil, nil, nil)

	cases := imageFactsCases()
	for i := range cases {
		tc := &cases[i]
		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			"/api/containers/"+tc.params.ContainerID,
			http.NoBody,
		)
		req = apitest.WithChiParam(req, "id", tc.params.ContainerID)
		rec := httptest.NewRecorder()
		hdl.Get(rec, req)

		apitest.RequireStatus(t, rec, http.StatusOK)
		requireImageFacts(t, rec.Body.Bytes(), tc)
	}
}

// TestContainersList_ImageDigestIsBare: the row keeps the repo digest the agent picked from
// RepoDigests, and the API serves its bare form — the one every other digest takes, and the one the
// console's formatter expects. Served raw, a registry with a port rendered as "sha256:localhost…".
func TestContainersList_ImageDigestIsBare(t *testing.T) {
	t.Parallel()

	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	queries := dbtest.Queries(t)
	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID: "ctr-local-registry",
		ImageRef:    "localhost:5000/team/app:latest",
		ImageDigest: sql.NullString{String: "localhost:5000/team/app@" + digest, Valid: true},
		Status:      "running",
	})

	hdl := containers.New(queries, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/containers",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			ImageDigest string `json:"imageDigest"`
		} `json:"items"`
	}](t, rec)

	if len(body.Items) != 1 || body.Items[0].ImageDigest != digest {
		t.Errorf("items = %+v, want one whose imageDigest is %q", body.Items, digest)
	}
}
