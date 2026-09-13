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

package imagecheck

import (
	"errors"

	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/registry"
)

func classifyFailure(err error) string {
	switch {
	case errors.Is(err, registry.ErrNoCredential):
		return checkmodel.FailureClassNoCredential
	case errors.Is(err, registry.ErrAuthFailed):
		return checkmodel.FailureClassAuth
	case errors.Is(err, registry.ErrForbidden):
		return checkmodel.FailureClassForbidden
	case errors.Is(err, registry.ErrNotFound):
		return checkmodel.FailureClassNotFound
	case errors.Is(err, registry.ErrRateLimited):
		return checkmodel.FailureClassRateLimited
	case errors.Is(err, registry.ErrTLS):
		return checkmodel.FailureClassTLS
	case errors.Is(err, registry.ErrManifestMismatch):
		return checkmodel.FailureClassManifestMismatch
	default:
		return checkmodel.FailureClassTransport
	}
}
