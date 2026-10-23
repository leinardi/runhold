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

package dockerclient

import (
	"encoding/json"
	"testing"
)

// TestInspectConfigJSON_RedactsThePayload: a config's payload never leaves the node, whichever
// controller this agent answers. The rest of the document is what the daemon sent.
func TestInspectConfigJSON_RedactsThePayload(t *testing.T) {
	t.Parallel()

	const body = `{"ID":"cfg-1","Version":{"Index":4},` +
		`"Spec":{"Name":"app.conf","Labels":{"team":"a"},"Data":"cGFzc3dvcmQ9aHVudGVyMg=="}}`

	cli, _ := newRecordingClient(
		t,
		map[string]cannedResponse{"GET /configs/cfg-1": jsonResponse(body)},
	)

	raw, err := cli.InspectConfigJSON(t.Context(), "cfg-1")
	if err != nil {
		t.Fatalf("inspect config: %v", err)
	}

	// Docker's own field names, decoded generically rather than re-declared in camelCase.
	var doc map[string]any

	err = json.Unmarshal(raw, &doc)
	if err != nil {
		t.Fatalf("decode inspect: %v", err)
	}

	spec, _ := doc["Spec"].(map[string]any)
	labels, _ := spec["Labels"].(map[string]any)

	if spec["Data"] != "[redacted]" {
		t.Errorf("Spec.Data = %v, want the payload redacted at the source", spec["Data"])
	}

	if doc["ID"] != "cfg-1" || spec["Name"] != "app.conf" || labels["team"] != "a" {
		t.Errorf("document = %v, want the metadata as the daemon sent it", doc)
	}
}
