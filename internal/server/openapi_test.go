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

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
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

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	queries := db.New(sqlDB)
	srv := server.New(
		config.ServerConfig{Addr: ":0"},
		config.AuthConfig{},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.NotificationsConfig{},
		config.MetricsConfig{Prometheus: config.PrometheusConfig{Enabled: true}},
		nil,
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}

func newOpenAPIRouteTestHandler(t *testing.T) http.Handler {
	t.Helper()

	queries := db.New(&sql.DB{})
	srv := server.New(
		config.ServerConfig{Addr: ":0"},
		config.AuthConfig{},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.NotificationsConfig{},
		config.MetricsConfig{Prometheus: config.PrometheusConfig{Enabled: true}},
		nil,
		noopAuditor{},
		queries,
		registry.New(nil, 0),
	)

	return srv.Handler()
}

func normalizeRoutePath(path string) string {
	path = pathParamPattern.ReplaceAllString(path, "{}")
	// chi wildcard segments (e.g. /images/*) map to {ref} in the OpenAPI spec.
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
