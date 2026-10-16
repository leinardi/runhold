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
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// openAPIResponseCases are the requests whose live responses are held to the spec, against the
// fixture rows seedOpenAPIFixtures writes. TestOpenAPIResponses validates each body against its
// schema; TestOpenAPIResponseKeys holds every key the body carries to a property the schema names.
var openAPIResponseCases = []struct {
	method string
	path   string
}{
	{method: http.MethodGet, path: "/healthz"},
	{method: http.MethodGet, path: "/readyz"},
	{method: http.MethodGet, path: "/api/agents"},
	{method: http.MethodGet, path: "/api/nodes"},
	{method: http.MethodGet, path: "/api/services"},
	{method: http.MethodGet, path: "/api/tasks"},
	{method: http.MethodGet, path: "/api/containers"},
	{method: http.MethodGet, path: "/api/workloads"},
	{method: http.MethodGet, path: "/api/images"},
	{method: http.MethodGet, path: "/api/networks"},
	{method: http.MethodGet, path: "/api/volumes"},
	{method: http.MethodGet, path: "/api/configs"},
	{method: http.MethodGet, path: "/api/secrets"},
	{method: http.MethodGet, path: "/api/audit"},
	{method: http.MethodGet, path: "/api/jobs"},
	{method: http.MethodGet, path: "/api/maintenance/runs"},
	{method: http.MethodGet, path: "/api/controller/status"},
	{method: http.MethodGet, path: "/api/problems"},
	{method: http.MethodGet, path: "/api/terminal/sessions"},
}

func TestOpenAPIResponses(t *testing.T) {
	doc := loadOpenAPIDocument(t)

	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatalf("create OpenAPI router: %v", err)
	}

	handler := newOpenAPITestHandler(t)

	for _, tc := range openAPIResponseCases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequestWithContext(
				context.Background(),
				tc.method,
				tc.path,
				http.NoBody,
			)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			route, pathParams, findErr := router.FindRoute(req)
			if findErr != nil {
				t.Fatalf("find OpenAPI route: %v", findErr)
			}

			input := &openapi3filter.ResponseValidationInput{
				RequestValidationInput: &openapi3filter.RequestValidationInput{
					Request:    req,
					PathParams: pathParams,
					Route:      route,
				},
				Status: rec.Code,
				Header: rec.Header(),
				Body:   io.NopCloser(bytes.NewReader(rec.Body.Bytes())),
			}

			err = openapi3filter.ValidateResponse(context.Background(), input)
			if err != nil {
				t.Fatalf(
					"validate response status=%d body=%q: %v",
					rec.Code,
					rec.Body.String(),
					err,
				)
			}
		})
	}
}
