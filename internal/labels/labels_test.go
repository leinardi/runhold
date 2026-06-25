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

package labels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/labels"
)

func TestRead_UpdatePolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		lbls        map[string]string
		defaults    labels.Defaults
		wantUpdate  labels.UpdatePolicy
		wantSource  labels.PolicySource
		wantManaged bool
		wantProtect bool
	}{
		{
			name: "explicit digest-refresh label",
			lbls: map[string]string{
				labels.KeyManaged: "true",
				labels.KeyUpdate:  "digest-refresh",
			},
			wantManaged: true,
			wantUpdate:  labels.UpdateDigestRefresh,
			wantSource:  labels.SourceLabel,
		},
		{
			name:       "explicit monitor-only label",
			lbls:       map[string]string{labels.KeyUpdate: "monitor-only"},
			wantUpdate: labels.UpdateMonitorOnly,
			wantSource: labels.SourceLabel,
		},
		{
			name:       "explicit disabled label",
			lbls:       map[string]string{labels.KeyUpdate: "disabled"},
			wantUpdate: labels.UpdateDisabled,
			wantSource: labels.SourceLabel,
		},
		{
			name:       "no label, config default digest-refresh",
			lbls:       map[string]string{},
			defaults:   labels.Defaults{Update: labels.UpdateDigestRefresh},
			wantUpdate: labels.UpdateDigestRefresh,
			wantSource: labels.SourceConfig,
		},
		{
			name:       "no label, no config default — built-in default",
			lbls:       map[string]string{},
			wantUpdate: labels.UpdateUnspecified,
			wantSource: labels.SourceDefault,
		},
		{
			name: "prune-protect label",
			lbls: map[string]string{
				labels.KeyPruneProtect: "true",
				labels.KeyUpdate:       "monitor-only",
			},
			wantUpdate:  labels.UpdateMonitorOnly,
			wantSource:  labels.SourceLabel,
			wantProtect: true,
		},
		{
			name:       "label beats config default",
			lbls:       map[string]string{labels.KeyUpdate: "monitor-only"},
			defaults:   labels.Defaults{Update: labels.UpdateDigestRefresh},
			wantUpdate: labels.UpdateMonitorOnly,
			wantSource: labels.SourceLabel,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pol := labels.Read(tc.lbls, tc.defaults)
			assert.Equal(t, tc.wantUpdate, pol.Update)
			assert.Equal(t, tc.wantSource, pol.UpdateSource)
			assert.Equal(t, tc.wantManaged, pol.Managed)
			assert.Equal(t, tc.wantProtect, pol.PruneProtected)
		})
	}
}

func TestRead_OptionalFields(t *testing.T) {
	t.Parallel()

	pol := labels.Read(map[string]string{
		labels.KeyScope:         "core",
		labels.KeyDeclaredImage: "ghcr.io/myorg/app:3",
		labels.KeyUpdate:        "digest-refresh",
	}, labels.Defaults{})

	assert.Equal(t, "core", pol.Scope)
	assert.Equal(t, "ghcr.io/myorg/app:3", pol.DeclaredImage)
}

func TestIsProtected(t *testing.T) {
	t.Parallel()

	assert.True(t, labels.IsProtected(map[string]string{labels.KeyPruneProtect: "true"}))
	assert.False(t, labels.IsProtected(map[string]string{labels.KeyPruneProtect: "false"}))
	assert.False(t, labels.IsProtected(map[string]string{}))
	assert.False(t, labels.IsProtected(nil))
}
