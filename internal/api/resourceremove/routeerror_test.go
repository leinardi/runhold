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

package resourceremove_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/resourceremove"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logtest"
)

// errUnclassifiedRoute stands in for a routing failure nobody has given a meaning to yet.
var errUnclassifiedRoute = errors.New("routing table is on fire")

// TestWriteRouteError_DefaultBranchNamesTheAction: the four recognized routing failures say what
// is missing and where, so the default branch -- one nobody has classified -- is the only one that
// has to name the routing that produced it, and the only one that reads the action.
//
// Not parallel: it swaps the process-global logger.
func TestWriteRouteError_DefaultBranchNamesTheAction(t *testing.T) {
	capture := logtest.Install(t)
	rec := httptest.NewRecorder()

	resourceremove.WriteRouteError(rec, "route volume removal", errUnclassifiedRoute)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d want 500", rec.Code)
	}

	messages := capture.Messages()
	if len(messages) != 1 || messages[0] != "route volume removal" {
		t.Errorf("logged %v, want one line naming the routing", messages)
	}
}

// TestWriteRouteError_RecognizedFailureIsNotAControllerFault: an agent that is not connected is a
// 502 about the cluster, not a 500 about Runhold, and it writes no log line an operator has to
// triage.
//
// Not parallel: it swaps the process-global logger.
func TestWriteRouteError_RecognizedFailureIsNotAControllerFault(t *testing.T) {
	capture := logtest.Install(t)
	rec := httptest.NewRecorder()

	resourceremove.WriteRouteError(rec, "route volume removal",
		fmt.Errorf("route: %w", dispatcher.ErrOwnerOffline))

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status: got %d want 502", rec.Code)
	}

	if messages := capture.Messages(); len(messages) != 0 {
		t.Errorf("logged %v, want nothing: an offline agent is not a controller failure", messages)
	}
}
