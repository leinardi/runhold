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
	"testing"

	"github.com/leinardi/runhold/internal/problems"
)

// TestOpenAPIProblemKindParity holds the Problem.kind enum in api/openapi.yaml equal to the kinds the
// projection can emit, in both directions. openapi_response_test.go only catches a Go kind the spec
// lacks, and only when a fixture happens to produce it; a kind dropped from Go while the spec and
// the console still carry it would pass silently — which is how agent_degraded was lost once.
func TestOpenAPIProblemKindParity(t *testing.T) {
	doc := loadOpenAPIDocument(t)

	schema, ok := doc.Components.Schemas["Problem"]
	if !ok || schema.Value == nil {
		t.Fatal("components.schemas.Problem missing from the OpenAPI document")
	}

	kindProp, ok := schema.Value.Properties["kind"]
	if !ok || kindProp.Value == nil {
		t.Fatal("Problem.kind missing from the OpenAPI document")
	}

	inSpec := make(map[string]bool, len(kindProp.Value.Enum))

	for _, value := range kindProp.Value.Enum {
		kind, isString := value.(string)
		if !isString {
			t.Fatalf("Problem.kind enum value %v is not a string", value)
		}

		inSpec[kind] = true
	}

	inGo := make(map[string]bool)
	for _, kind := range problems.AllKinds() {
		inGo[string(kind)] = true
	}

	for kind := range inGo {
		if !inSpec[kind] {
			t.Errorf(
				"problem kind %q is emitted by internal/problems but missing from the OpenAPI enum",
				kind,
			)
		}
	}

	for kind := range inSpec {
		if !inGo[kind] {
			t.Errorf(
				"problem kind %q is in the OpenAPI enum but missing from problems.AllKinds()",
				kind,
			)
		}
	}
}
