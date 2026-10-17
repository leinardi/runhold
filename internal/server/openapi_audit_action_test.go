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
	"slices"
	"testing"

	"github.com/leinardi/runhold/internal/api/agents"
	"github.com/leinardi/runhold/internal/api/quarantines"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestOpenAPIAuditActionParity holds the AuditAction enum in api/openapi.yaml equal to
// audit.AllActions(), in both directions. The console types its Activity icon map by that enum, so
// this is what turns "an action the log records" into "an action the console has an icon for": a
// name missing from either side would render as a bare dot, as most of them once did.
func TestOpenAPIAuditActionParity(t *testing.T) {
	doc := loadOpenAPIDocument(t)

	schema, ok := doc.Components.Schemas["AuditAction"]
	if !ok || schema.Value == nil {
		t.Fatal("components.schemas.AuditAction missing from the OpenAPI document")
	}

	inSpec := make(map[string]bool, len(schema.Value.Enum))

	for _, value := range schema.Value.Enum {
		action, isString := value.(string)
		if !isString {
			t.Fatalf("AuditAction enum value %v is not a string", value)
		}

		inSpec[action] = true
	}

	inGo := make(map[string]bool)
	for _, action := range audit.AllActions() {
		if inGo[action] {
			t.Errorf("audit action %q is listed twice in audit.AllActions()", action)
		}

		inGo[action] = true
	}

	for action := range inGo {
		if !inSpec[action] {
			t.Errorf(
				"audit action %q is in audit.AllActions() but missing from the OpenAPI enum",
				action,
			)
		}
	}

	for action := range inSpec {
		if !inGo[action] {
			t.Errorf(
				"audit action %q is in the OpenAPI enum but missing from audit.AllActions()",
				action,
			)
		}
	}
}

// TestAuditActionsCoverWhatIsRecorded checks the registry against the names the recording code
// uses: every action a mutating route is proven to record (auditCoverageCases), and the named
// constants of the writers that are not routes — the maintenance runner, the terminal lifecycle,
// the protect override. A writer that gains an action the registry lacks fails here rather than in
// the console.
func TestAuditActionsCoverWhatIsRecorded(t *testing.T) {
	registered := audit.AllActions()

	named := []string{
		agents.ActionAgentRevoke,
		quarantines.ActionQuarantineAcknowledge,
		protectoverride.Action,
		string(maintenance.DigestRefreshAction),
		string(wire.ActionComposeDigestRefresh),
		string(wire.ActionNodePrune),
		"job.run",
		"job.dry_run",
		"job.skip",
		"refresh.skipped",
		"terminal.start",
		"terminal.attach",
		"terminal.detach",
		"terminal.end_requested",
		"terminal.end",
	}

	recorded := make([]string, 0, len(named)+len(auditCoverageCases))
	recorded = append(recorded, named...)

	for idx := range auditCoverageCases {
		recorded = append(recorded, auditCoverageCases[idx].wantAction)
	}

	for _, action := range recorded {
		if !slices.Contains(registered, action) {
			t.Errorf("recorded audit action %q is missing from audit.AllActions()", action)
		}
	}
}
