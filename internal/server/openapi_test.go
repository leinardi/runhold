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
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

const openAPIPath = "../../api/openapi.yaml"

var pathParamPattern = regexp.MustCompile(`\{[^}]+}`)

type routeKey struct {
	method string
	path   string
}

func (key routeKey) String() string {
	return key.method + " " + key.path
}

func loadOpenAPIDocument(t *testing.T) *openapi3.T {
	t.Helper()

	loader := openapi3.NewLoader()

	doc, err := loader.LoadFromFile(filepath.Clean(openAPIPath))
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}

	err = doc.Validate(context.Background())
	if err != nil {
		t.Fatalf("validate OpenAPI document: %v", err)
	}

	return doc
}

func newOpenAPITestHandler(t *testing.T) http.Handler {
	t.Helper()

	queries := dbtest.Queries(t)

	seedOpenAPIFixtures(t, queries)

	srv := server.New(
		&config.Config{
			Auth:      config.AuthConfig{Mode: config.AuthModeNone},
			Server:    config.ServerConfig{Addr: ":0"},
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
			Metrics:   config.MetricsConfig{Prometheus: config.PrometheusConfig{Enabled: true}},
		},
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}

// seedOpenAPIFixtures puts one row behind every list endpoint TestOpenAPIResponses exercises.
//
// Without it every list endpoint answers `{"items":[],"total":0}`, which satisfies the envelope
// while validating no item schema at all — so a handler could disagree with the spec about a field
// name indefinitely and this test would still pass. It did: Volume.mountPoint was serialized as
// `mountpoint` and nothing caught it. One row per kind is enough to schema-check every property the
// handler actually emits.
func seedOpenAPIFixtures(t *testing.T, queries *db.Queries) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	// Pre-computed bcrypt hash at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	const agentID = "11111111-1111-4111-8111-111111111111"

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "fixture-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		// "none" on purpose: it is what every standalone host reports, and it is the value a
		// Swarm-flavored fixture would never exercise — see the swarmRole enum in the spec.
		SwarmRole:  "none",
		EnrolledAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	agentRef := sql.NullString{String: agentID, Valid: true}

	err = queries.UpsertNetwork(ctx, &db.UpsertNetworkParams{
		NetworkID:   "net-fixture",
		AgentID:     agentRef,
		Name:        "fixture_backend",
		Driver:      "overlay",
		Scope:       "swarm",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("seed network: %v", err)
	}

	err = queries.UpsertVolume(ctx, &db.UpsertVolumeParams{
		VolumeName:  "vol-fixture",
		AgentID:     agentRef,
		Driver:      "local",
		Scope:       "local",
		Mountpoint:  sql.NullString{String: "/var/lib/docker/volumes/vol-fixture", Valid: true},
		CollectedAt: now,
		FirstSeenAt: sql.NullString{String: now, Valid: true},
	})
	if err != nil {
		t.Fatalf("seed volume: %v", err)
	}

	err = queries.UpsertConfig(ctx, &db.UpsertConfigParams{
		ConfigID:    "cfg-fixture",
		AgentID:     agentRef,
		Name:        "fixture-conf",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("seed config: %v", err)
	}

	err = queries.UpsertSecret(ctx, &db.UpsertSecretParams{
		SecretID:    "sec-fixture",
		AgentID:     agentRef,
		Name:        "fixture-secret",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("seed secret: %v", err)
	}

	// An audit row carrying an outcome. Without one the AuditEvent schema is validated vacuously
	// for the field the whole Detail column is built from: a response that never emits an outcome
	// satisfies the schema whatever the schema says about it.
	err = queries.InsertAuditEvent(ctx, &db.InsertAuditEventParams{
		OperationID: "22222222-2222-4222-8222-222222222222",
		Trigger:     "manual",
		Actor:       "fixture-admin",
		TargetType:  "container",
		TargetID:    "ctr-fixture",
		Action:      "container.remove",
		Result:      "success",
		StartedAt:   time.Now().UTC(),
		Outcome: sql.NullString{
			String: `{"kind":"lifecycle","lifecycle":` +
				`{"op":"remove","objectKind":"container","priorState":"exited"}}`,
			Valid: true,
		},
	})
	if err != nil {
		t.Fatalf("seed audit event: %v", err)
	}

	seedOpenAPIWorkloadFixtures(t, queries, agentRef, now)
}

// seedOpenAPIWorkloadFixtures covers the remaining list endpoints TestOpenAPIResponses exercises.
// Split out only to keep each function readable; the reason is the same as seedOpenAPIFixtures'.
func seedOpenAPIWorkloadFixtures(
	t *testing.T,
	queries *db.Queries,
	agentRef sql.NullString,
	now string,
) {
	t.Helper()

	ctx := context.Background()

	err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
		NodeID:        "node-fixture",
		Hostname:      "fixture-node.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   now,
	})
	if err != nil {
		t.Fatalf("seed node: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-fixture",
		AgentID:     agentRef,
		Name:        "fixture-svc",
		Mode:        "replicated",
		ImageRef:    "nginx:1.27",
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("seed service: %v", err)
	}

	// A replicated service scaled to zero, so the Workload list carries the scaled-down status and
	// the enum is held to it (QA-132).
	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:       "svc-fixture-zero",
		AgentID:         agentRef,
		Name:            "fixture-zero",
		Mode:            "replicated",
		ImageRef:        "nginx:1.27",
		ReplicasDesired: sql.NullInt64{Int64: 0, Valid: true},
		ReplicasRunning: sql.NullInt64{Int64: 0, Valid: true},
		CollectedAt:     now,
	})
	if err != nil {
		t.Fatalf("seed scaled-to-zero service: %v", err)
	}

	// A release row for the fixture service's reference, so the release object on Service and
	// Workload is actually validated against ReleaseInfo rather than being absent from every
	// response this test looks at.
	err = queries.UpsertImageReleaseCheck(ctx, &db.UpsertImageReleaseCheckParams{
		ImageRef:       "nginx:1.27",
		Repository:     "index.docker.io/library/nginx",
		RunningTag:     "1.27",
		Status:         "major-available",
		LatestMajor:    sql.NullString{String: "2.0.0", Valid: true},
		CandidatesJSON: `[{"tag":"2.0.0","kind":"major"}]`,
		CheckedAt:      time.Now().UTC().Unix(),
		LastSuccessAt:  sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
	})
	if err != nil {
		t.Fatalf("seed image release check: %v", err)
	}

	err = queries.UpsertTask(ctx, &db.UpsertTaskParams{
		TaskID:       "task-fixture",
		ServiceID:    sql.NullString{String: "svc-fixture", Valid: true},
		NodeID:       sql.NullString{String: "node-fixture", Valid: true},
		AgentID:      agentRef,
		ImageRef:     "nginx:1.27",
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  now,
	})
	if err != nil {
		t.Fatalf("seed task: %v", err)
	}

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: "ctr-fixture",
		AgentID:     agentRef,
		Name:        "fixture-ctr",
		ImageRef:    "nginx:1.27",
		Status:      "running",
		CollectedAt: now,
		// A running container that has stopped before keeps its last FinishedAt.
		StartedAt:  sql.NullString{String: now, Valid: true},
		FinishedAt: sql.NullString{String: "2026-01-02T15:04:30Z", Valid: true},
		ExitCode:   sql.NullInt64{Int64: 137, Valid: true},
		OOMKilled:  sql.NullInt64{Int64: 1, Valid: true},
		Error:      sql.NullString{String: "fixture error", Valid: true},
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	// A Swarm task container, so the Swarm ownership fields carry values in the validated
	// response: a null satisfies a nullable property of any name, and the containers list shipped
	// swarmServiceId and swarmTaskId against the spec's serviceId and taskId for exactly that
	// reason.
	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID:    "ctr-task-fixture",
		AgentID:        agentRef,
		NodeID:         sql.NullString{String: "node-fixture", Valid: true},
		Name:           "fixture-svc.1.task-fixture",
		ImageRef:       "nginx:1.27",
		Status:         "running",
		SwarmTaskID:    sql.NullString{String: "task-fixture", Valid: true},
		SwarmServiceID: sql.NullString{String: "svc-fixture", Valid: true},
		CollectedAt:    now,
	})
	if err != nil {
		t.Fatalf("seed swarm task container: %v", err)
	}

	// A standalone container stopped the way docker stop ends one, so a workload whose status is
	// stopped is held to the Workload status enum.
	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: "ctr-stopped-fixture",
		AgentID:     agentRef,
		Name:        "fixture-stopped",
		ImageRef:    "nginx:1.27",
		Status:      "exited",
		CollectedAt: now,
		ExitCode:    sql.NullInt64{Int64: 143, Valid: true},
		OOMKilled:   sql.NullInt64{Int64: 0, Valid: true},
	})
	if err != nil {
		t.Fatalf("seed stopped container: %v", err)
	}

	seedOpenAPITelemetryFixtures(t, queries, agentRef.String, now)
}

// seedOpenAPITelemetryFixtures binds the fixture agent to the fixture node and gives it a host
// reading, so Node.telemetry is a real object in the validated response rather than absent — an
// absent optional property satisfies the schema without checking a single one of its fields.
//
// The fixture agent enrolls offline (agents.sql InsertAgent), which is also what puts one row in
// /api/problems: the same reasoning as seedOpenAPIFixtures', for the same reason.
func seedOpenAPITelemetryFixtures(t *testing.T, queries *db.Queries, agentID, now string) {
	t.Helper()

	ctx := context.Background()

	_, err := queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    agentID,
		State:      db.AgentNodeBindingStateSwarmNode,
		NodeID:     "node-fixture",
		SessionID:  "session-fixture",
		ObservedAt: now,
	})
	if err != nil {
		t.Fatalf("seed agent node binding: %v", err)
	}

	const (
		diskTotal   = 100 * 1024 * 1024 * 1024
		diskUsed    = 40 * 1024 * 1024 * 1024
		reclaimable = 4 * 1024 * 1024 * 1024
	)

	err = queries.UpsertAgentTelemetry(ctx, &db.UpsertAgentTelemetryParams{
		AgentID:                agentID,
		DiskAvailable:          true,
		DockerRootDir:          "/var/lib/docker",
		DiskTotalBytes:         sql.NullInt64{Int64: diskTotal, Valid: true},
		DiskUsedBytes:          sql.NullInt64{Int64: diskUsed, Valid: true},
		ReclaimableBytes:       sql.NullInt64{Int64: reclaimable, Valid: true},
		ImagesReclaimableBytes: sql.NullInt64{Int64: reclaimable, Valid: true},
		CollectedAt:            now,
	})
	if err != nil {
		t.Fatalf("seed agent telemetry: %v", err)
	}
}

func newOpenAPIRouteTestHandler(t *testing.T) http.Handler {
	t.Helper()

	queries := db.New(&sql.DB{})
	srv := server.New(
		&config.Config{
			Auth:      config.AuthConfig{Mode: config.AuthModeNone},
			Server:    config.ServerConfig{Addr: ":0"},
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
			Metrics:   config.MetricsConfig{Prometheus: config.PrometheusConfig{Enabled: true}},
		},
		noopAuditor{},
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}

func normalizeRoutePath(path string) string {
	path = pathParamPattern.ReplaceAllString(path, "{}")
	// chi wildcard segments (e.g. /images/*) map to {imageRef} in the OpenAPI spec. Collapsing
	// every parameter to {} is what lets a wildcard and a named segment compare equal, and it is
	// also why this test says nothing about what the parameter is called: TestImageRefRoutes is
	// where the two spellings of an image reference are held to the routes that serve them.
	path = strings.ReplaceAll(path, "/*", "/{}")

	return path
}

func routeKeyDiff(left, right map[routeKey]struct{}) []string {
	missing := make([]string, 0)

	for route := range left {
		_, ok := right[route]
		if !ok {
			missing = append(missing, route.String())
		}
	}

	sort.Strings(missing)

	return missing
}

func joinRouteKeys(keys []string) string {
	if len(keys) == 0 {
		return "  (none)"
	}

	return "  " + strings.Join(keys, "\n  ")
}

func collectOpenAPIRoutes(doc *openapi3.T) map[routeKey]struct{} {
	routes := make(map[routeKey]struct{})

	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			key := routeKey{method: strings.ToUpper(method), path: normalizeRoutePath(path)}
			routes[key] = struct{}{}
		}
	}

	return routes
}

func collectChiRoutes(t *testing.T, handler http.Handler) map[routeKey]struct{} {
	t.Helper()

	routes, ok := handler.(chi.Routes)
	if !ok {
		t.Fatalf("handler %T does not expose chi routes", handler)
	}

	actual := make(map[routeKey]struct{})

	walkErr := chi.Walk(
		routes,
		func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if shouldSkipImplementationRoute(method, path) {
				return nil
			}

			key := routeKey{method: method, path: normalizeRoutePath(path)}
			actual[key] = struct{}{}

			return nil
		},
	)
	if walkErr != nil {
		t.Fatalf("walk chi routes: %v", walkErr)
	}

	return actual
}

func shouldSkipImplementationRoute(method, path string) bool {
	return method == "*" || path == "/*" || path == "/api/_debug/audit"
}

func formatRouteParityError(undocumented, unimplemented []string) string {
	return fmt.Sprintf(
		"OpenAPI route drift:\nundocumented implementation routes:\n%s\n\ndocumented but unimplemented routes:\n%s",
		joinRouteKeys(undocumented),
		joinRouteKeys(unimplemented),
	)
}
