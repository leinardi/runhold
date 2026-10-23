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

// Package bearer reads a credential presented in the HTTP Bearer authentication scheme.
package bearer

import "strings"

const scheme = "Bearer"

// Token returns the credential an Authorization header value carries in the Bearer scheme, with
// surrounding whitespace trimmed. The scheme name is matched case-insensitively, as RFC 9110 §11.1
// requires of every auth scheme: a client that writes "bearer" is presenting the same credential,
// and refusing it would be a compatibility failure, not a security property. ok is false when the
// value names another scheme or carries no credential at all.
func Token(authorization string) (token string, ok bool) {
	name, credential, found := strings.Cut(authorization, " ")
	if !found || !strings.EqualFold(name, scheme) {
		return "", false
	}

	token = strings.TrimSpace(credential)

	return token, token != ""
}
