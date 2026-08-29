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

package consumers

import "time"

// SetNowForTest overrides the projector's clock. Test-only (this file is _test.go, so it does not
// exist in a production build): the freshness window and the 30-day observation-age gate both need
// exercising at their boundaries, and neither is reachable in a unit test that waits for real time.
func (prj *Projector) SetNowForTest(now func() time.Time) {
	prj.now = now
}
