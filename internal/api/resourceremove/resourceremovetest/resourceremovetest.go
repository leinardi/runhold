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

// Package resourceremovetest is the conformance suite for the network, volume, config and secret
// handlers built on internal/api/resourceremove. Every one of them must answer the same way to a
// missing resource, an unknown safety verdict, a protect label and an audited override; Run checks
// that once per kind, so the four copies cannot drift apart.
package resourceremovetest

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/resourceremove"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
)

const (
	// AgentID is the agent every resource the suite seeds belongs to, and the one SafeProjector
	// covers and grants cluster authority.
	AgentID = apitest.DefaultAgentID

	coveredSession        = "session-covered"
	projectorStaleAfter   = time.Minute
	projectorReclaimAfter = time.Hour
	protectLabels         = `{"runhold.prune.protect":"true"}`
	overrideHeader        = "X-Runhold-Override"
	missingID             = "nonexistent"
	codeProtected         = "protected"
	overrideAction        = "prune.protect_override"
)

// Handler is the part of a resource handler the suite drives.
type Handler interface {
	List(resp http.ResponseWriter, req *http.Request)
	Get(resp http.ResponseWriter, req *http.Request)
	Remove(resp http.ResponseWriter, req *http.Request)
}

// Kind describes one resource kind to Run.
type Kind[H Handler] struct {
	// New is the package's handler constructor.
	New func(
		queries *db.Queries,
		projector *consumers.Projector,
		disp dispatcher.RunCaller,
		router *dispatcher.Router,
		auditor audit.Auditor,
	) H
	// Seed upserts one resource with the given ID and labels, owned by AgentID. The agent row it
	// references already exists when Seed is called.
	Seed func(tb testing.TB, queries *db.Queries, resourceID string, labels sql.NullString)
	// AuditTargetID is the target an override event must name for the resource id; nil means id.
	AuditTargetID func(resourceID string) string
	// Resource is the collection's URL segment, e.g. "configs".
	Resource string
	// IDPrefix prefixes the IDs of seeded resources, e.g. "cfg" seeds "cfg-1".
	IDPrefix string
	// ParamKey is the chi URL parameter the routes are keyed on.
	ParamKey string
	// IDField is the JSON field a list item carries the resource ID in.
	IDField string
	// RemoveQuery is appended to every removal URL, e.g. the agentId a volume removal requires.
	RemoveQuery string
	// ManagerOnly is set for kinds that live in the Raft store, whose removal needs a confirmed
	// manager.
	ManagerOnly bool
}

// Run runs the shared handler cases for kind, each as a subtest.
func Run[H Handler](t *testing.T, kind *Kind[H]) {
	t.Helper()

	t.Run("ListEmpty", listEmpty(kind))
	t.Run("ListResponse_NoValueField", listNoValueField(kind))
	t.Run("Get_NotFound", getNotFound(kind))
	t.Run("Remove_NotFound", removeNotFound(kind))
	t.Run("Remove_UnknownSafetyIsRefused", removeUnknownSafety(kind))

	if kind.ManagerOnly {
		t.Run(
			"Remove_WithoutAConfirmedManagerIsRefused",
			removeWithoutManager(kind, apitest.Presence{}),
		)
		// The leader claim a read accepts is not enough for a removal.
		t.Run(
			"Remove_WithAnUnconfirmedClaimantIsRefused",
			removeWithoutManager(kind, apitest.Presence{Claimant: AgentID}),
		)
	}

	t.Run(
		"Remove_ProtectedWithoutOverrideIsRefused",
		removeProtectedWithoutOverride(kind),
	)
	t.Run("Remove_OverrideIsAudited", removeOverrideIsAudited(kind))
}

// SafeProjector marks AgentID online and records the complete inventory coverage the consumer
// completeness model requires, so it answers "safe" for resources AgentID owns. The coverage is
// recorded explicitly so a test about routing or overrides is not silently testing the safety gate.
func SafeProjector(tb testing.TB, queries *db.Queries) *consumers.Projector {
	tb.Helper()

	apitest.SetAgentStatus(tb, queries, AgentID, "online")

	ctx := context.Background()
	now := apitest.Now()

	for _, kind := range []string{"container", "service", "network", "volume", "config", "secret"} {
		err := queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
			AgentID:     AgentID,
			Kind:        kind,
			SessionID:   coveredSession,
			Generation:  1,
			Complete:    true,
			CollectedAt: now,
		})
		if err != nil {
			tb.Fatalf("seed coverage for %s: %v", kind, err)
		}
	}

	return consumers.New(queries, coveredSessions{}, projectorStaleAfter, projectorReclaimAfter)
}

// coveredSessions matches the coverage SafeProjector records: the agent's live session is the one
// that recorded it, and it holds confirmed cluster authority -- the two facts the coverage
// algorithm deliberately does not persist.
type coveredSessions struct{}

func (coveredSessions) CurrentSessionID(string) (string, bool) { return coveredSession, true }

func (coveredSessions) ClusterAuthorityAgentID() (string, bool) { return AgentID, true }

func listEmpty[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		hdl := kind.New(queries, apitest.TestProjector(queries), nil, nil, nil)
		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			"/api/"+kind.Resource,
			http.NoBody,
		)
		rec := httptest.NewRecorder()
		hdl.List(rec, req)

		apitest.RequireStatus(t, rec, http.StatusOK)
	}
}

// listNoValueField verifies the list endpoint never returns a value, data, or spec field in any
// item -- metadata only, which for secrets is the critical security invariant.
func listNoValueField[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		resourceID := kind.IDPrefix + "-1"
		seed(t, queries, kind, resourceID, sql.NullString{})

		hdl := kind.New(queries, apitest.TestProjector(queries), nil, nil, nil)
		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			"/api/"+kind.Resource,
			http.NoBody,
		)
		rec := httptest.NewRecorder()
		hdl.List(rec, req)

		apitest.RequireStatus(t, rec, http.StatusOK)

		resp := apitest.Decode[struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}](t, rec)

		if resp.Total != 1 {
			t.Fatalf("total: got %d want 1", resp.Total)
		}

		item := resp.Items[0]

		for _, forbidden := range []string{"value", "data", "spec", "Value", "Data", "Spec"} {
			if _, ok := item[forbidden]; ok {
				t.Errorf("%s response must not contain field %q", kind.Resource, forbidden)
			}
		}

		if item[kind.IDField] != resourceID {
			t.Errorf("%s: got %v", kind.IDField, item[kind.IDField])
		}
	}
}

func getNotFound[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		hdl := kind.New(queries, apitest.TestProjector(queries), nil, nil, nil)

		req := httptest.NewRequestWithContext(
			context.Background(),
			http.MethodGet,
			"/api/"+kind.Resource+"/"+missingID,
			http.NoBody,
		)
		req = apitest.WithChiParam(req, kind.ParamKey, missingID)
		rec := httptest.NewRecorder()
		hdl.Get(rec, req)

		apitest.RequireStatus(t, rec, http.StatusNotFound)
	}
}

func removeNotFound[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)

		hdl := kind.New(
			queries,
			apitest.TestProjector(queries),
			&apitest.RecordingDispatcher{},
			dispatcher.NewRouter(apitest.Presence{Authority: AgentID}),
			nil,
		)

		rec := remove(t, kind, hdl, missingID, false)

		apitest.RequireStatus(t, rec, http.StatusNotFound)
	}
}

// removeUnknownSafety: the test projector has no session evidence, so the answer is `unknown` --
// which is not a weaker `safe`: it means Runhold cannot see what is using the resource. Nothing may
// be dispatched on that basis, however confidently the client asked.
func removeUnknownSafety[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		resourceID := kind.IDPrefix + "-1"
		seed(t, queries, kind, resourceID, sql.NullString{})

		disp := &apitest.RecordingDispatcher{}
		hdl := kind.New(
			queries,
			apitest.TestProjector(queries),
			disp,
			dispatcher.NewRouter(apitest.Presence{Authority: AgentID}),
			nil,
		)

		rec := remove(t, kind, hdl, resourceID, false)

		apitest.RequireStatus(t, rec, http.StatusConflict)

		if code := errorCode(t, rec); code != resourceremove.CodeSafetyUnknown {
			t.Errorf("code = %q, want safety_unknown", code)
		}

		if disp.Calls != 0 {
			t.Errorf("dispatched %d times; a refused removal must reach no agent", disp.Calls)
		}
	}
}

// removeWithoutManager: a kind living in the Raft store needs a manager Runhold has actually
// confirmed. Without one the removal is refused rather than aimed at whichever agent happens to be
// connected, or at one merely claiming leadership -- the answer is 502, since nothing is wrong with
// the request itself. presence holds no confirmed authority.
func removeWithoutManager[H Handler](kind *Kind[H], presence apitest.Presence) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		resourceID := kind.IDPrefix + "-1"
		seed(t, queries, kind, resourceID, sql.NullString{})

		disp := &apitest.RecordingDispatcher{}
		hdl := kind.New(
			queries,
			SafeProjector(t, queries),
			disp,
			dispatcher.NewRouter(presence),
			nil,
		)

		rec := remove(t, kind, hdl, resourceID, false)

		apitest.RequireStatus(t, rec, http.StatusBadGateway)

		if code := errorCode(t, rec); code != resourceremove.CodeNoManager {
			t.Errorf("code = %q, want no_manager", code)
		}

		if disp.Calls != 0 {
			t.Errorf("dispatched %d times; an unroutable removal must reach no agent", disp.Calls)
		}
	}
}

// removeProtectedWithoutOverride: the protect label blocks by default, and a refusal records no
// override -- the event marks a decision, and nobody made one here.
func removeProtectedWithoutOverride[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		resourceID := kind.IDPrefix + "-protected"
		seed(t, queries, kind, resourceID, sql.NullString{String: protectLabels, Valid: true})

		auditor := &audittest.Recorder{}
		disp := &apitest.RecordingDispatcher{}
		hdl := kind.New(
			queries,
			SafeProjector(t, queries),
			disp,
			dispatcher.NewRouter(apitest.Presence{Authority: AgentID}),
			auditor,
		)

		rec := remove(t, kind, hdl, resourceID, false)

		apitest.RequireStatus(t, rec, http.StatusConflict)

		if code := errorCode(t, rec); code != codeProtected {
			t.Errorf("code = %q, want protected", code)
		}

		if disp.Calls != 0 {
			t.Errorf("dispatched %d times; a protected resource must reach no agent", disp.Calls)
		}

		if events := auditor.Events(); len(events) != 0 {
			t.Errorf("recorded %d events for a refused removal, want none", len(events))
		}
	}
}

// removeOverrideIsAudited: an admin may drop the protect label for a manual removal, and labels.md
// requires that override to leave a prune.protect_override event behind. Without the event,
// honoring the label and quietly ignoring it are the same thing.
func removeOverrideIsAudited[H Handler](kind *Kind[H]) func(t *testing.T) {
	return func(t *testing.T) {
		queries := dbtest.Queries(t)
		resourceID := kind.IDPrefix + "-override"
		seed(t, queries, kind, resourceID, sql.NullString{String: protectLabels, Valid: true})

		auditor := &audittest.Recorder{}
		disp := &apitest.RecordingDispatcher{}
		hdl := kind.New(
			queries,
			SafeProjector(t, queries),
			disp,
			dispatcher.NewRouter(apitest.Presence{Authority: AgentID}),
			auditor,
		)

		rec := remove(t, kind, hdl, resourceID, true)

		apitest.RequireStatus(t, rec, http.StatusAccepted)

		if disp.Calls != 1 {
			t.Fatalf("dispatched %d times, want 1", disp.Calls)
		}

		events := auditor.Events()
		if len(events) != 1 {
			t.Fatalf("recorded %d events, want exactly one prune.protect_override", len(events))
		}

		if events[0].Action != overrideAction {
			t.Errorf("action = %q, want prune.protect_override", events[0].Action)
		}

		wantTarget := resourceID
		if kind.AuditTargetID != nil {
			wantTarget = kind.AuditTargetID(resourceID)
		}

		if events[0].TargetID != wantTarget {
			t.Errorf("targetId = %q, want %q", events[0].TargetID, wantTarget)
		}
	}
}

// seed inserts the owning agent as an online manager, then the resource itself.
func seed[H Handler](
	tb testing.TB,
	queries *db.Queries,
	kind *Kind[H],
	resourceID string,
	labels sql.NullString,
) {
	tb.Helper()

	apitest.SeedAgent(tb, queries, &db.InsertAgentParams{AgentID: AgentID, SwarmRole: "manager"})
	apitest.SetAgentStatus(tb, queries, AgentID, "online")

	kind.Seed(tb, queries, resourceID, labels)
}

func remove[H Handler](
	tb testing.TB,
	kind *Kind[H],
	hdl H,
	resourceID string,
	override bool,
) *httptest.ResponseRecorder {
	tb.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodDelete,
		"/api/"+kind.Resource+"/"+resourceID+kind.RemoveQuery,
		http.NoBody,
	)
	if override {
		req.Header.Set(overrideHeader, "true")
	}

	req = apitest.WithChiParam(req, kind.ParamKey, resourceID)

	rec := httptest.NewRecorder()
	hdl.Remove(rec, req)

	return rec
}

func errorCode(tb testing.TB, rec *httptest.ResponseRecorder) string {
	tb.Helper()

	return apitest.Decode[struct {
		Code string `json:"code"`
	}](tb, rec).Code
}
