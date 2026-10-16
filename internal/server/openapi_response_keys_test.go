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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// TestOpenAPIResponseKeys holds every key a live response carries to a property its schema
// declares. ValidateResponse cannot: the spec's object schemas are open, so a key the spec never
// names passes it — which is how the containers list shipped swarmServiceId and swarmTaskId while
// the spec, and every console consumer, read serviceId and taskId. An object schema that declares
// no properties, or says anything about additionalProperties, is a map rather than a record, and
// its keys are not checked.
func TestOpenAPIResponseKeys(t *testing.T) {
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

			route, _, findErr := router.FindRoute(req)
			if findErr != nil {
				t.Fatalf("find OpenAPI route: %v", findErr)
			}

			schema := responseSchema(t, route.Operation, rec.Code)
			if schema == nil {
				return
			}

			var body any

			decodeErr := json.Unmarshal(rec.Body.Bytes(), &body)
			if decodeErr != nil {
				// Not JSON (the metrics and health endpoints answer text); ValidateResponse
				// is what holds those to their content type.
				return
			}

			undeclared := undeclaredKeys(schema, body, "$")
			sort.Strings(undeclared)

			for _, key := range undeclared {
				t.Errorf("response carries %s, which its schema does not declare", key)
			}
		})
	}
}

func responseSchema(t *testing.T, operation *openapi3.Operation, status int) *openapi3.Schema {
	t.Helper()

	response := operation.Responses.Status(status)
	if response == nil {
		response = operation.Responses.Default()
	}

	if response == nil || response.Value == nil {
		t.Fatalf("no OpenAPI response for status %d", status)
	}

	media := response.Value.Content.Get("application/json")
	if media == nil || media.Schema == nil {
		return nil
	}

	return media.Schema.Value
}

// undeclaredKeys walks value against schema and returns the JSON path of every object key the
// schema does not declare. allOf, oneOf and anyOf branches are read as one record: which branch a
// body matches is ValidateResponse's question, and this test asks only whether a key is named at
// all.
func undeclaredKeys(schema *openapi3.Schema, value any, path string) []string {
	if schema == nil {
		return nil
	}

	switch typed := value.(type) {
	case map[string]any:
		return undeclaredObjectKeys(schema, typed, path)
	case []any:
		var found []string

		for index, item := range typed {
			for _, branch := range schemaBranches(schema) {
				if branch.Items != nil {
					found = append(
						found,
						undeclaredKeys(
							branch.Items.Value,
							item,
							path+"["+strconv.Itoa(index)+"]",
						)...,
					)
				}
			}
		}

		return found
	default:
		return nil
	}
}

func undeclaredObjectKeys(schema *openapi3.Schema, object map[string]any, path string) []string {
	branches := schemaBranches(schema)
	properties := make(map[string]*openapi3.Schema)
	isMap := true

	for _, branch := range branches {
		if branch.AdditionalProperties.Has != nil || branch.AdditionalProperties.Schema != nil {
			return nil
		}

		for name, property := range branch.Properties {
			isMap = false

			if property != nil && properties[name] == nil {
				properties[name] = property.Value
			}
		}
	}

	if isMap {
		return nil
	}

	var found []string

	for key, child := range object {
		property, declared := properties[key]
		if !declared {
			found = append(found, path+"."+key)

			continue
		}

		found = append(found, undeclaredKeys(property, child, path+"."+key)...)
	}

	return found
}

// schemaBranches flattens schema and every allOf, oneOf and anyOf branch under it into one list.
func schemaBranches(schema *openapi3.Schema) []*openapi3.Schema {
	branches := []*openapi3.Schema{schema}

	for _, refs := range []openapi3.SchemaRefs{schema.AllOf, schema.OneOf, schema.AnyOf} {
		for _, ref := range refs {
			if ref != nil && ref.Value != nil {
				branches = append(branches, schemaBranches(ref.Value)...)
			}
		}
	}

	return branches
}
