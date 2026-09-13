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

package logtest_test

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/logtest"
)

// Not parallel: it swaps the global logger.
func TestInstall_CapturesAndRestores(t *testing.T) {
	original := logger.L()

	t.Run("capture", func(t *testing.T) {
		capture := logtest.Install(t)

		logger.L().Warn("something happened", slog.String("host", "ghcr.io"))

		assert.Equal(t, []string{"something happened"}, capture.Messages())
		assert.Equal(t, []string{"something happened host=ghcr.io"}, capture.Lines())
	})

	assert.Same(t, original, logger.L())
}
