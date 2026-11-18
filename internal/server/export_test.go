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

package server

import (
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/opctx"
)

// RequireCSRFHeaderForTest exposes the CSRF middleware to the external test package, which drives
// it directly for the methods and identity sources no route combination reaches.
var RequireCSRFHeaderForTest = requireCSRFHeader

// DispatcherForTest exposes the server's dispatcher, for tests that install its wait hook.
func (srv *Server) DispatcherForTest() *dispatcher.Dispatcher {
	return srv.dispatcher
}

// SetOperationTrackerForTest replaces the server's operation tracker, for a test that needs one
// built with an admission hook. Call it before the first request.
func (srv *Server) SetOperationTrackerForTest(tracker *opctx.Tracker) {
	srv.ops = tracker
}
