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
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestOpenAPIDeclaresNullWithTypesNotNullable keeps the 3.0 `nullable` keyword out of a 3.1
// document. JSON Schema 2020-12 has no such keyword, so a 3.1 validator ignores it and rejects the
// null it was meant to allow; kin-openapi applies exactly that reading from v0.152. A null is
// declared as a `"null"` member of `type`, or as a `oneOf` branch beside a `$ref`.
func TestOpenAPIDeclaresNullWithTypesNotNullable(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Clean(openAPIPath))
	if err != nil {
		t.Fatalf("read %s: %v", openAPIPath, err)
	}

	var root yaml.Node

	err = yaml.Unmarshal(data, &root)
	if err != nil {
		t.Fatalf("parse %s: %v", openAPIPath, err)
	}

	for _, line := range nullableKeywordLines(&root) {
		t.Errorf("%s:%d uses `nullable`; declare the null in `type` (or a oneOf branch) instead",
			openAPIPath, line)
	}
}

// nullableKeywordLines returns the line of every `nullable` key in a schema position. A property
// that is itself named `nullable` is a key of a `properties` map, not a keyword, and is skipped.
func nullableKeywordLines(node *yaml.Node) []int {
	var lines []int

	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]

			if key.Value == "nullable" {
				lines = append(lines, key.Line)
			}

			if key.Value == "properties" && value.Kind == yaml.MappingNode {
				for j := 1; j < len(value.Content); j += 2 {
					lines = append(lines, nullableKeywordLines(value.Content[j])...)
				}

				continue
			}

			lines = append(lines, nullableKeywordLines(value)...)
		}

		return lines
	}

	for _, child := range node.Content {
		lines = append(lines, nullableKeywordLines(child)...)
	}

	return lines
}
