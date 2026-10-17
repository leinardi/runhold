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

package audit

// actions is every action name the audit log can hold: the ones the controller records today, and
// the historical ones still present in a log written by an earlier release. api/openapi.yaml's
// AuditAction enum is held equal to it (internal/server/openapi_audit_action_test.go), and the
// console keys its Activity icons by that enum, so an action added here without an icon fails the
// web typecheck rather than rendering as a dot.
//
// The names are spelled out rather than taken from wire.ActionType: most audited actions are never
// dispatched to an agent, and those that are must not become audited just by gaining a wire name.
var actions = []string{
	// Container and service lifecycle, dispatched to an agent.
	"container.restart",
	"container.stop",
	"container.remove",
	"service.restart",
	"service.remove",

	// Same-reference digest refreshes, scheduled or manual.
	"service.image_digest_refresh",
	"compose.image_digest_refresh",
	"refresh.skipped",

	// Pruning and the resource removals that share its safety checks.
	"node.prune",
	"network.remove",
	"volume.remove",
	"config.remove",
	"secret.remove",
	"prune.protect_override",

	// Maintenance jobs: a run, a dry run (prune preview, image scan) and a run that never started.
	"job.run",
	"job.dry_run",
	"job.skip",

	// One terminal session's lifecycle.
	"terminal.start",
	"terminal.attach",
	"terminal.detach",
	"terminal.end_requested",
	"terminal.end",

	// Controller-local administration.
	"agent.revoke",
	"quarantine.acknowledge",

	// Historical: recorded by earlier builds, which audited every inspect and inventory refresh.
	// The rows stay in the append-only log, so the names stay readable.
	"inspect.container",
	"inspect.service",
	"inspect.node",
	"inspect.network",
	"inspect.volume",
	"inspect.config",
	"inspect.secret",
	"inventory.refresh",
}

// AllActions returns every action name the audit log can hold, in a stable order.
func AllActions() []string {
	return append([]string(nil), actions...)
}
