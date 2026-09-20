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
	"net/http"
	"strconv"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const (
	errorSchemaRef            = "#/components/schemas/Error"
	incompleteRecordSchemaRef = "#/components/schemas/IncompleteRecord"
)

// TestOpenAPIErrorResponsesUseErrorSchema holds every failure response in the spec to one shape.
//
// The console reads a failure through internal/api/apierr, which writes exactly one envelope, so a
// response declaring its own inline object would describe a body the server never sends. Every
// failure response satisfies this today — the audit that produced this test found nothing to
// repair — and the point of writing it down is that the next one added has to as well, whether it
// is written as a $ref to components/responses or inline beside the operation.
func TestOpenAPIErrorResponsesUseErrorSchema(t *testing.T) {
	doc := loadOpenAPIDocument(t)

	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.Responses == nil {
				continue
			}

			for code, responseRef := range operation.Responses.Map() {
				status, err := strconv.Atoi(code)
				if err != nil || status < http.StatusBadRequest {
					continue
				}

				checkErrorResponse(t, method+" "+path, code, responseRef)
			}
		}
	}
}

func checkErrorResponse(t *testing.T, route, code string, responseRef *openapi3.ResponseRef) {
	t.Helper()

	if responseRef == nil || responseRef.Value == nil {
		t.Errorf("%s response %s has no body declaration", route, code)

		return
	}

	media := responseRef.Value.Content.Get("application/json")
	if media == nil {
		t.Errorf("%s response %s declares no application/json body", route, code)

		return
	}

	if media.Schema == nil || media.Schema.Ref != errorSchemaRef {
		t.Errorf(
			"%s response %s must answer with %s, not a schema of its own",
			route, code, errorSchemaRef,
		)
	}
}

// TestOpenAPIIncompleteRecordIsTheOneException records why 207 does not answer with Error.
//
// A mutation whose audit record could not be written is neither a success nor a failure, and the
// one thing a client must not do with it is retry. mutationPerformed is what says so, and it is a
// field Error does not have — so the exception is the field, and a 207 that lost it would be an
// Error response wearing a different name.
func TestOpenAPIIncompleteRecordIsTheOneException(t *testing.T) {
	doc := loadOpenAPIDocument(t)

	found := 0

	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.Responses == nil {
				continue
			}

			responseRef := operation.Responses.Value(strconv.Itoa(http.StatusMultiStatus))
			if responseRef == nil {
				continue
			}

			found++

			media := responseRef.Value.Content.Get("application/json")
			if media == nil || media.Schema == nil ||
				media.Schema.Ref != incompleteRecordSchemaRef {
				t.Errorf(
					"%s %s response 207 must answer with %s",
					method,
					path,
					incompleteRecordSchemaRef,
				)
			}
		}
	}

	if found == 0 {
		t.Fatal(
			"no 207 response found: the IncompleteRecord contract has no operation left to describe",
		)
	}

	schema, ok := doc.Components.Schemas["IncompleteRecord"]
	if !ok || schema.Value == nil {
		t.Fatal("components.schemas.IncompleteRecord missing from the OpenAPI document")
	}

	required := make(map[string]bool, len(schema.Value.Required))
	for _, field := range schema.Value.Required {
		required[field] = true
	}

	for _, field := range []string{"mutationPerformed", "operationId", "code", "message"} {
		if !required[field] {
			t.Errorf(
				"IncompleteRecord must require %q: a client reads it to decide not to retry",
				field,
			)
		}
	}
}
