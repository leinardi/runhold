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

package labels

import (
	"database/sql"
	"encoding/json"
)

// DecodeJSON reads a stored label blob (a JSON object of string values). Empty input yields nil.
//
// A blob that does not decode cleanly yields whatever json.Unmarshal managed to fill before it
// gave up: nil for malformed JSON, every key of an object carrying a non-string value (that value
// read as empty). The labels are the engine's, Runhold only reads them, and one unreadable blob must not
// take a whole projection down with it; nil means the controller-wide defaults apply, the same
// answer as a target carrying none. Use DecodeJSONStrict where a partial set must not count.
func DecodeJSON(raw string) map[string]string {
	if raw == "" {
		return nil
	}

	var lbls map[string]string

	_ = json.Unmarshal([]byte(raw), &lbls)

	return lbls
}

// DecodeNullJSON is DecodeJSON for a nullable column: NULL yields nil.
func DecodeNullJSON(raw sql.NullString) map[string]string {
	if !raw.Valid {
		return nil
	}

	return DecodeJSON(raw.String)
}

// DecodeJSONStrict reads a stored label blob like DecodeJSON, except that any decode error yields
// nil rather than a partial set -- for callers that ask membership questions, where an entry read
// out of a blob that failed to decode must not count.
func DecodeJSONStrict(raw string) map[string]string {
	if raw == "" {
		return nil
	}

	var lbls map[string]string

	err := json.Unmarshal([]byte(raw), &lbls)
	if err != nil {
		return nil
	}

	return lbls
}

// DecodeNullJSONStrict is DecodeJSONStrict for a nullable column: NULL yields nil.
func DecodeNullJSONStrict(raw sql.NullString) map[string]string {
	if !raw.Valid {
		return nil
	}

	return DecodeJSONStrict(raw.String)
}

// IsProtectedJSON reports whether a stored label blob marks the resource prune-protected.
//
// It is the decode-then-ask pair every removal handler needs, in one place: five of them had
// written it out by hand, two against a string column and three against a nullable one, and a
// sixth would have written a sixth. The strict decode is the deliberate half -- a blob that does
// not parse yields no labels at all rather than whatever was read before it gave up, because a
// protect label salvaged from a broken blob is not a protect label an operator set.
//
// An unreadable blob therefore reads as unprotected. That is the same reading every other label
// consumer applies, and it is not the last gate: a removal still has to pass whatever
// consumer-safety or Swarm-management check sits below it.
func IsProtectedJSON(raw string) bool {
	return IsProtected(DecodeJSONStrict(raw))
}

// IsProtectedNullJSON is IsProtectedJSON for a nullable column: NULL reads as unprotected.
func IsProtectedNullJSON(raw sql.NullString) bool {
	return IsProtected(DecodeNullJSONStrict(raw))
}
