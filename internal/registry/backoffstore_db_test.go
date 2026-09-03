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

package registry_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
)

//nolint:ireturn // the store under test is consumed through its interface
func newDBBackoffStore(t *testing.T) registry.BackoffStore {
	t.Helper()

	ctx := context.Background()

	database, err := db.Open(ctx, ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	require.NoError(t, db.Migrate(ctx, database))

	return registry.NewDBBackoffStore(db.New(database))
}

// TestDBBackoffStore_RoundTrip proves the persisted store answers the same contract as the
// in-memory one, sub-second timestamps included: the ordering rule turns on requests that overlap
// inside one second, so a store that rounded to seconds would silently lose the distinction.
func TestDBBackoffStore_RoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newDBBackoffStore(t)

	_, found, err := store.Get(ctx, "docker.io", registry.ClassTags)
	require.NoError(t, err)
	assert.False(t, found, "an unknown host is not backed off, and that is not an error")

	setAt := time.Date(2026, time.January, 1, 0, 0, 0, 500_000_000, time.UTC)
	state := registry.BackoffState{
		Attempt:       2,
		NextAttemptAt: setAt.Add(time.Minute),
		SetAt:         setAt,
		LastError:     "registry returned 429",
	}

	require.NoError(t, store.Set(ctx, "docker.io", registry.ClassTags, state))

	got, found, err := store.Get(ctx, "docker.io", registry.ClassTags)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, state.Attempt, got.Attempt)
	assert.True(t, got.SetAt.Equal(setAt), "sub-second precision must survive the round trip")
	assert.True(t, got.NextAttemptAt.Equal(state.NextAttemptAt))
	assert.Equal(t, state.LastError, got.LastError)

	// The other class is a separate key, which is what keeps a tag-listing backoff from refusing
	// digest resolution.
	_, found, err = store.Get(ctx, "docker.io", registry.ClassManifests)
	require.NoError(t, err)
	assert.False(t, found)

	// A success that started half a second before the 429 says nothing about it.
	require.NoError(
		t,
		store.ClearOlderThan(
			ctx,
			"docker.io",
			registry.ClassTags,
			setAt.Add(-500*time.Millisecond),
		),
	)

	_, found, err = store.Get(ctx, "docker.io", registry.ClassTags)
	require.NoError(t, err)
	assert.True(t, found, "a stale success must not clear a newer backoff")

	require.NoError(
		t,
		store.ClearOlderThan(ctx, "docker.io", registry.ClassTags, setAt.Add(time.Millisecond)),
	)

	_, found, err = store.Get(ctx, "docker.io", registry.ClassTags)
	require.NoError(t, err)
	assert.False(t, found, "a success that started after the 429 clears it")
}
