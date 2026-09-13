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

package workloads

import (
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
)

// TestRefreshBlockedReason_MajorAvailable: a workload with a newer major is not being refused
// something it could otherwise have. It is already current on its own reference, and the newer
// major is a different reference — one only the deployment that declares the image can move to.
//
// The endpoint answers this string verbatim on a 409, so it has to explain that rather than read
// as a refusal Runhold could reconsider.
func TestRefreshBlockedReason_MajorAvailable(t *testing.T) {
	t.Parallel()

	wkl := &workload{
		Type:        typeSwarm,
		ImageState:  imageUniform,
		UpdateState: checkmodel.StateMajorAvailable,
	}

	reason := refreshBlockedReason(wkl, &lookups{})

	if !strings.Contains(reason, "already current on its reference") {
		t.Errorf("reason = %q, want it to say the workload is already current", reason)
	}

	if !strings.Contains(reason, "IaC change") {
		t.Errorf("reason = %q, want it to say adopting the major is an IaC change", reason)
	}
}

// TestRefreshBlockedReason_CurrentIsNotBlocked is the control: the overlay adds a reason where
// there was none, so the state it overlays must still have none.
func TestRefreshBlockedReason_CurrentIsNotBlocked(t *testing.T) {
	t.Parallel()

	wkl := &workload{
		Type:        typeSwarm,
		ImageState:  imageUniform,
		UpdateState: checkmodel.StateCurrent,
	}

	reason := refreshBlockedReason(wkl, &lookups{})
	if reason != "" {
		t.Errorf("reason = %q, want none for a current Swarm workload", reason)
	}
}
