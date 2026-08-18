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

package hostnorm_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

func TestNormalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		host    string
		want    string
		wantErr bool
	}{
		{name: "empty", host: "", want: "index.docker.io"},
		{name: "docker.io", host: "docker.io", want: "index.docker.io"},
		{name: "index.docker.io", host: "index.docker.io", want: "index.docker.io"},
		{name: "registry-1.docker.io", host: "registry-1.docker.io", want: "index.docker.io"},
		{name: "legacy URL", host: "https://index.docker.io/v1/", want: "index.docker.io"},
		{name: "uppercase", host: "GHCR.IO", want: "ghcr.io"},
		{name: "scheme and trailing slash", host: "https://ghcr.io/", want: "ghcr.io"},
		{
			name: "port preserved",
			host: "registry.example.com:5000",
			want: "registry.example.com:5000",
		},
		{name: "unparseable", host: "not a host/with spaces", wantErr: true},
		// Regression: a scheme-only (or scheme+slash-only) host strips down to
		// an empty authority just like a genuinely blank host, but it is not
		// one — it must not silently alias to Docker Hub.
		{name: "scheme only", host: "https://", wantErr: true},
		{name: "scheme and empty path", host: "http:///", wantErr: true},
		{name: "bare slash", host: "/", wantErr: true},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, err := hostnorm.Normalize(testCase.host)
			if testCase.wantErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, testCase.want, got)
		})
	}
}
