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

// Package removal decides whether Runhold supports removing a given resource at all.
//
// This is a different question from whether anything is currently using it, which
// internal/consumers answers. An unused `global`-scope or plugin-driver resource is genuinely
// consumer-safe and still not removable in v0.6, and one enum cannot say both without lying — so
// the API carries `safeToRemove` and `removalEligible` as separate fields, and this package owns
// the second.
//
// The policy is an explicit **allowlist**, never an exclusion list. An unrecognized driver is a
// driver whose removal semantics Runhold has not reasoned about, so it is refused by default rather
// than removed on the assumption that it behaves like the ones that were considered. Everything
// refused stays fully observable — only the removal action is disabled, with the reason shown.
//
// The API surfaces these answers in v0.6 Phase 2.3; the DELETE endpoints that act on them arrive in
// Phase 3, which re-validates through this same package server-side at execution time.
package removal

import "fmt"

// Docker scope values.
const (
	ScopeLocal  = "local"
	ScopeSwarm  = "swarm"
	ScopeGlobal = "global"
)

// driverLocal is Docker's built-in volume driver. Spelled the same as ScopeLocal today, but a
// driver and a scope are different vocabularies — sharing one constant would let a future edit to
// the scope values silently change which drivers are removable.
const driverLocal = "local"

// Verdict is one resource's removal-support answer.
type Verdict struct {
	// Eligible reports whether Runhold supports removing this resource.
	Eligible bool
	// BlockedReason explains why not, for the UI to render verbatim. Empty when Eligible.
	BlockedReason string
}

var eligible = Verdict{Eligible: true}

func blocked(format string, args ...any) Verdict {
	return Verdict{BlockedReason: fmt.Sprintf(format, args...)}
}

// removableNetworkDrivers is the allowlist of network drivers whose removal semantics Runhold
// supports. Deliberately the built-ins only: driver names are arbitrary strings and a plugin driver
// can do anything on removal, so one Runhold has never seen is refused rather than attempted.
var removableNetworkDrivers = map[string]bool{
	"bridge":  true,
	"overlay": true,
	"macvlan": true,
	"ipvlan":  true,
}

// predefinedNetworkNames are Docker's own built-in networks. They are not user-created objects and
// the daemon refuses to remove them, so offering the action would only produce a failed operation.
var predefinedNetworkNames = map[string]bool{
	"bridge": true,
	"host":   true,
	"none":   true,
}

// swarmGatewayBridge is the bridge Swarm creates on every node to connect overlay-network containers
// to the host. Docker manages it as it manages ingress: it carries the gateway_* endpoints of every
// task on the node, and those are not containers in any inventory, so a consumer check reads it as
// unused while removing it would cut every Swarm task on the node off from the outside.
const swarmGatewayBridge = "docker_gwbridge"

// Network decides removal support for one network.
//
// Routing is by **scope**, not driver: scope is one of local, swarm or global, while drivers are
// arbitrary and plugin-supplied, so "local versus overlay" does not partition the space. A
// `global`-scope network has no single place to remove it from, and an unrecognized scope is not a
// space Runhold has reasoned about at all.
func Network(name, driver, scope string, ingress bool) Verdict {
	if predefinedNetworkNames[name] {
		return blocked(
			"%q is one of Docker's predefined networks and cannot be removed",
			name,
		)
	}

	if ingress {
		return blocked(
			"the Swarm ingress network is managed by Docker and is not removable through Runhold",
		)
	}

	if name == swarmGatewayBridge {
		return blocked(
			"%q is the Swarm gateway bridge, managed by Docker, and is not removable through Runhold",
			name,
		)
	}

	if !removableNetworkDrivers[driver] {
		return blocked(
			"network driver %q is not one Runhold supports removing (%s)",
			driver, "bridge, overlay, macvlan, ipvlan",
		)
	}

	if scope != ScopeLocal && scope != ScopeSwarm {
		return blocked("networks of scope %q are not removable through Runhold", scope)
	}

	return eligible
}

// Volume decides removal support for one volume.
//
// Only the `local` driver at `local` scope: a volume on a plugin driver may live in storage Runhold
// knows nothing about, and removing it could destroy data whose lifecycle the plugin owns.
func Volume(driver, scope string) Verdict {
	if driver != driverLocal {
		return blocked(
			"volume driver %q is not one Runhold supports removing (local only)",
			driver,
		)
	}

	if scope != ScopeLocal {
		return blocked("volumes of scope %q are not removable through Runhold", scope)
	}

	return eligible
}

// SwarmObject decides removal support for a Swarm config or secret.
//
// Both are Swarm-only objects with no driver or scope dimension: if the row exists, the object is
// Swarm-scoped, and removal goes through a manager. There is nothing here to refuse — the function
// exists so the handlers and Phase 3's execution-time re-validation ask one package rather than
// each open-coding "always true", which would quietly diverge the day that stops being so.
func SwarmObject() Verdict {
	return eligible
}
