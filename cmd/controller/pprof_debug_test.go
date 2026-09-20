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
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/pprofserve"
)

// The address table itself is tested in internal/pprofserve; what is proved here is the wiring —
// that the controller's run() reads the environment variable and hands a refusal back as a startup
// error rather than starting without a listener.
func TestStartPprofDoesNothingWhenTheAddressIsUnset(t *testing.T) {
	t.Setenv(pprofserve.AddrEnv, "")

	require.NoError(t, startPprof(t.Context()))
}

func TestStartPprofRefusesANonLoopbackAddress(t *testing.T) {
	t.Setenv(pprofserve.AddrEnv, "0.0.0.0:6060")

	require.ErrorIs(t, startPprof(t.Context()), pprofserve.ErrHostNotLoopback)
}
