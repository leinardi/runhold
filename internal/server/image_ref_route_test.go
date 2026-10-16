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

package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// The two references the image routes have to tell apart: one whose repository spans several path
// segments, and one that fits in a single segment. Both carry a colon before the tag, which is the
// character that makes even the short one ambiguous once a client escapes it.
const (
	multiSegmentRef  = "ghcr.io/leinardi/runhold:v0.7"
	singleSegmentRef = "nginx:1.27"
)

// TestImageRefRoutes holds the image routes to the spellings a client actually sends.
//
// An image reference is not a path segment. It carries the slashes of a multi-segment repository
// and the colon before the tag, and a client may send those raw -- as consecutive segments -- or
// percent-encoded into one. The console's own module encodes with encodeURIComponent, which
// escapes both. The router answers all of it through a chi wildcard plus one explicit named route
// registered for parity with the OpenAPI document, and TestOpenAPIRouteParity cannot see any of
// this: it collapses every parameter and every wildcard to the same token before comparing, which
// is exactly how the spec came to call this parameter one thing while the route called it another.
//
// So the cases below are the contract that test cannot state: which URL reaches which handler, and
// with what reference in hand once it gets there.
func TestImageRefRoutes(t *testing.T) {
	handler := newImageRefTestHandler(t)

	tests := []struct {
		name string
		// target is the request path exactly as it goes on the wire, escapes included.
		target string
		// wantRef is the reference the reached handler must have resolved, read back out of the
		// response body. An empty string means the request must answer 404 instead.
		wantRef string
	}{{
		name:    "raw slashes reach the aggregate through the wildcard",
		target:  "/api/images/ghcr.io/leinardi/runhold:v0.7",
		wantRef: multiSegmentRef,
	}, {
		name:    "an encoded reference reaches the same aggregate",
		target:  "/api/images/ghcr.io%2Fleinardi%2Frunhold%3Av0.7",
		wantRef: multiSegmentRef,
	}, {
		// The row is the image's base reference, so the short name answers under its full one.
		name:    "a single segment reaches the aggregate with its colon encoded",
		target:  "/api/images/nginx%3A1.27",
		wantRef: "docker.io/library/" + singleSegmentRef,
	}, {
		name:    "a reference nothing tracks is not found",
		target:  "/api/images/ghcr.io/leinardi/absent:v1",
		wantRef: "",
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := getImageRoute(t, handler, tc.target)

			if tc.wantRef == "" {
				if resp.Code != http.StatusNotFound {
					t.Fatalf("status = %d, want 404 (body %s)", resp.Code, resp.Body.String())
				}

				return
			}

			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", resp.Code, resp.Body.String())
			}

			var body struct {
				ImageRef string `json:"imageRef"`
			}

			decodeImageRouteBody(t, resp, &body)

			if body.ImageRef != tc.wantRef {
				t.Errorf("imageRef = %q, want %q", body.ImageRef, tc.wantRef)
			}
		})
	}
}

// TestImageRefRefreshHistoryRoutes does the same for the /refresh-history suffix.
//
// It is a separate test because the suffix is what decides between the two routes: a multi-segment
// reference keeps the wildcard and the handler splits the suffix off the captured tail itself,
// while a single-segment one is claimed by the named route chi prefers over a wildcard. Both have
// to end in the same lookup, and the seeded run per reference is what proves the lookup ran with
// the right reference rather than answering the empty list this endpoint returns for anything it
// does not recognize.
func TestImageRefRefreshHistoryRoutes(t *testing.T) {
	handler := newImageRefTestHandler(t)

	tests := []struct {
		name    string
		target  string
		wantRef string
	}{{
		name:    "raw slashes, suffix split off the wildcard tail",
		target:  "/api/images/ghcr.io/leinardi/runhold:v0.7/refresh-history",
		wantRef: multiSegmentRef,
	}, {
		name:    "an encoded reference, suffix on the named route",
		target:  "/api/images/ghcr.io%2Fleinardi%2Frunhold%3Av0.7/refresh-history",
		wantRef: multiSegmentRef,
	}, {
		name:    "a raw single segment on the named route",
		target:  "/api/images/nginx:1.27/refresh-history",
		wantRef: singleSegmentRef,
	}, {
		name:    "an encoded single segment on the named route",
		target:  "/api/images/nginx%3A1.27/refresh-history",
		wantRef: singleSegmentRef,
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := getImageRoute(t, handler, tc.target)
			if resp.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", resp.Code, resp.Body.String())
			}

			var body struct {
				Items []struct {
					ImageRef string `json:"imageRef"`
				} `json:"items"`
				Total int `json:"total"`
			}

			decodeImageRouteBody(t, resp, &body)

			if body.Total != 1 || len(body.Items) != 1 {
				t.Fatalf("total = %d, items = %d, want one run each", body.Total, len(body.Items))
			}

			if body.Items[0].ImageRef != tc.wantRef {
				t.Errorf("run imageRef = %q, want %q", body.Items[0].ImageRef, tc.wantRef)
			}
		})
	}
}

// TestImageRefWildcardDoesNotSwallowFailedHistory guards the one static route under /api/images
// that a wildcard could shadow.
//
// /api/images/refresh-history/failed is registered after /api/images/*, and it would be a legal
// wildcard match: a reference named refresh-history whose history was asked for. chi prefers the
// static route, and this test is what says so out loud, because nothing else would notice the day
// it stopped -- the wildcard would answer an empty list rather than an error.
func TestImageRefWildcardDoesNotSwallowFailedHistory(t *testing.T) {
	handler := newImageRefTestHandler(t)

	resp := getImageRoute(t, handler, "/api/images/refresh-history/failed")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", resp.Code, resp.Body.String())
	}

	var body struct {
		Items []struct {
			ImageRef string `json:"imageRef"`
			Outcome  string `json:"outcome"`
		} `json:"items"`
	}

	decodeImageRouteBody(t, resp, &body)

	// The failed feed carries the one seeded failure. The refresh history of a reference called
	// "refresh-history" would be empty, so the count alone separates the two routes.
	if len(body.Items) != 1 || body.Items[0].ImageRef != multiSegmentRef {
		t.Fatalf("failed feed = %+v, want the one failed run for %s", body.Items, multiSegmentRef)
	}

	if body.Items[0].Outcome != "failed" {
		t.Errorf("outcome = %q, want failed", body.Items[0].Outcome)
	}
}

func getImageRoute(t *testing.T, handler http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()

	resp := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	handler.ServeHTTP(resp, req)

	return resp
}

func decodeImageRouteBody(t *testing.T, resp *httptest.ResponseRecorder, into any) {
	t.Helper()

	err := json.Unmarshal(resp.Body.Bytes(), into)
	if err != nil {
		t.Fatalf("decode response %s: %v", resp.Body.String(), err)
	}
}

// newImageRefTestHandler serves the routes over two tracked references, each with one refresh run.
//
// Both halves matter. The aggregate endpoint only answers 200 for a reference some service or
// container actually runs, and the history endpoint answers 200 with an empty list for every
// reference alike -- so without a seeded run per reference, a history assertion could not tell a
// correctly routed request from one that arrived with an escaped reference nothing matches.
func newImageRefTestHandler(t *testing.T) http.Handler {
	t.Helper()

	queries := dbtest.Queries(t)
	ctx := context.Background()
	now := time.Now().UTC()
	collectedAt := now.Format(time.RFC3339)

	// Pre-computed bcrypt hash at MinCost -- not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	const agentID = "22222222-2222-4222-8222-222222222222"

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "image-route-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "none",
		EnrolledAt:    now,
	})
	if err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	agentRef := sql.NullString{String: agentID, Valid: true}

	for idx, ref := range []string{multiSegmentRef, singleSegmentRef} {
		err = queries.UpsertService(ctx, &db.UpsertServiceParams{
			ServiceID:   "svc-image-route-" + ref,
			AgentID:     agentRef,
			Name:        "image-route-svc-" + ref,
			Mode:        "replicated",
			ImageRef:    ref,
			CollectedAt: collectedAt,
		})
		if err != nil {
			t.Fatalf("seed service for %s: %v", ref, err)
		}

		// The multi-segment reference gets the failed run, so the failed feed has exactly one
		// entry and naming it is enough to tell that route from the wildcard.
		outcome := "applied"
		if idx == 0 {
			outcome = "failed"
		}

		err = queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
			ID:         "run-image-route-" + ref,
			TargetType: "service",
			TargetID:   "svc-image-route-" + ref,
			ImageRef:   ref,
			Outcome:    outcome,
			Actor:      "test",
			StartedAt:  now.Unix(),
		})
		if err != nil {
			t.Fatalf("seed refresh run for %s: %v", ref, err)
		}
	}

	srv := server.New(
		&config.Config{
			Auth:      config.AuthConfig{Mode: config.AuthModeNone},
			Server:    config.ServerConfig{Addr: ":0"},
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		},
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}
