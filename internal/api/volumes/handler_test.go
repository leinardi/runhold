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

package volumes_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/api/volumes"
)

// TestVolumes_Conformance runs the handler cases shared by every removable resource kind. A volume
// name is not an identity, so every removal names the node, and the override event's target is
// node-qualified: a bare volume name in it would say a protected volume called "data" was removed,
// in a cluster where that names different data on every node.
func TestVolumes_Conformance(t *testing.T) {
	resourceremovetest.Run(t, &resourceremovetest.Kind[*volumes.Handler]{
		New:  volumes.New,
		Seed: seedVolume,
		AuditTargetID: func(volumeName string) string {
			return coveredAgent + ":" + volumeName
		},
		Resource:    "volumes",
		IDPrefix:    "vol",
		ParamKey:    "name",
		IDField:     "volumeName",
		RemoveQuery: "?agentId=" + coveredAgent,
	})
}
