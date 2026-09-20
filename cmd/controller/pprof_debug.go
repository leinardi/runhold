//go:build pprof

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

package main

import (
	"context"
	"fmt"

	"github.com/leinardi/runhold/internal/pprofserve"
)

// startPprof starts the profiling listener when RUNHOLD_PPROF_ADDR names a loopback address, and
// is a no-op when it is unset. The twin in pprof_off.go is what a release build compiles, so no
// release controller opens a profiling port however the variable is set.
func startPprof(ctx context.Context) error {
	err := pprofserve.StartFromEnv(ctx)
	if err != nil {
		return fmt.Errorf("start pprof listener: %w", err)
	}

	return nil
}
