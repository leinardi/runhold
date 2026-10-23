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

// Package retryafter writes and reads the HTTP Retry-After header, so every 429 the controller
// answers states its delay the same way and every client of one reads it the same way.
package retryafter

import (
	"math"
	"net/http"
	"strconv"
	"time"
)

// Header is the header's canonical name.
const Header = "Retry-After"

// Seconds is delay in the header's whole seconds, rounded up and never below one: rounding down
// would invite a client back before the limiter has a token for it, and zero reads as "now".
func Seconds(delay time.Duration) int {
	return max(1, int(math.Ceil(delay.Seconds())))
}

// Set states delay in header.
func Set(header http.Header, delay time.Duration) {
	header.Set(Header, strconv.Itoa(Seconds(delay)))
}

// Parse reads a Retry-After value in either of its two forms, seconds or an HTTP date. A missing,
// unparseable or past value yields 0, which means "no instruction from the server".
func Parse(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}

	seconds, err := strconv.Atoi(value)
	if err == nil {
		if seconds <= 0 {
			return 0
		}

		return time.Duration(seconds) * time.Second
	}

	when, err := http.ParseTime(value)
	if err != nil {
		return 0
	}

	delay := when.Sub(now)
	if delay <= 0 {
		return 0
	}

	return delay
}
