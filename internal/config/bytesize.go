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

package config

import (
	"fmt"
	"strconv"
	"strings"
)

// byteSizeUnits are the decimal (1000-based) suffixes accepted by ParseByteSize, longest first so
// e.g. "GB" is matched before a hypothetical shorter prefix.
var byteSizeUnits = []struct {
	suffix     string
	multiplier float64
}{
	{"PB", 1e15},
	{"TB", 1e12},
	{"GB", 1e9},
	{"MB", 1e6},
	{"KB", 1e3},
	{"B", 1},
}

// ParseByteSize parses a decimal-unit byte-size string (e.g. "5GB", "512MB", "1.5TB") as used by
// maintenance.prune.notify.on_reclaimed_space_over. Suffixes are case-insensitive; a bare number
// is bytes. Units are decimal (1000-based), matching the human-readable size formatting used
// elsewhere in maintenance run reports.
func ParseByteSize(value string) (uint64, error) {
	trimmed := strings.TrimSpace(value)

	plainAmount, plainErr := strconv.ParseFloat(trimmed, 64)
	if plainErr == nil {
		if plainAmount < 0 {
			return 0, fmt.Errorf( //nolint:err113 // dynamic value from user config
				"byte size %q: must not be negative", value,
			)
		}

		return uint64(plainAmount), nil
	}

	upper := strings.ToUpper(trimmed)

	for _, unit := range byteSizeUnits {
		if !strings.HasSuffix(upper, unit.suffix) {
			continue
		}

		numPart := strings.TrimSpace(trimmed[:len(trimmed)-len(unit.suffix)])

		unitAmount, unitErr := strconv.ParseFloat(numPart, 64)
		if unitErr != nil {
			return 0, fmt.Errorf("parse byte size %q: %w", value, unitErr)
		}

		if unitAmount < 0 {
			return 0, fmt.Errorf( //nolint:err113 // dynamic value from user config
				"byte size %q: must not be negative", value,
			)
		}

		return uint64(unitAmount * unit.multiplier), nil
	}

	return 0, fmt.Errorf( //nolint:err113 // dynamic value from user config
		"byte size %q: unrecognized unit", value,
	)
}
