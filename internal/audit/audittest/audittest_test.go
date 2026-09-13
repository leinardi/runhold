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

package audittest_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
)

var errStoreDown = errors.New("store down")

func TestRecorder_KeepsCopiesAndPointers(t *testing.T) {
	t.Parallel()

	rec := &audittest.Recorder{}
	evt := &audit.Event{Action: "first"}

	require.NoError(t, rec.Record(t.Context(), evt))
	rec.PublishAudit(&audit.Event{Action: "second"})

	evt.Action = "changed after recording"

	events := rec.Events()
	assert.Equal(t, "first", events[0].Action, "Events is what was recorded at the time")
	assert.Equal(t, "second", events[1].Action)
	assert.Same(t, evt, rec.Pointers()[0], "Pointers is what was handed over")
}

func TestRecorder_FailWith(t *testing.T) {
	t.Parallel()

	rec := &audittest.Recorder{FailWith: errStoreDown}

	require.ErrorIs(t, rec.Record(t.Context(), &audit.Event{}), errStoreDown)
	assert.Empty(t, rec.Events())
}
