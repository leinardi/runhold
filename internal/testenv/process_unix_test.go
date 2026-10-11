//go:build unix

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

package testenv

import (
	"math"
	"os"
	"testing"
)

// TestProcessAlive runs on unix only: elsewhere ProcessAlive treats every process as alive, so the
// sweep keeps what it cannot prove dead.
func TestProcessAlive(t *testing.T) {
	t.Parallel()

	if !ProcessAlive(os.Getpid()) {
		t.Error("this process is not alive")
	}

	// Far above any pid_max, so no process can hold it.
	if ProcessAlive(math.MaxInt32) {
		t.Error("an impossible PID is alive")
	}
}
