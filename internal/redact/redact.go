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

// Package redact removes credentials from free text before it is stored or exported.
package redact

import "regexp"

// urlUserinfo matches the userinfo part of any URL embedded in a string. It runs up to the last "@"
// before the next whitespace or quote, so a malformed password carrying an unescaped "@" or "/" is
// still removed whole. That errs toward redacting too much: an "@" later in the same URL takes the
// host and path with it, which costs some evidence but never leaks a secret.
//
//nolint:gochecknoglobals // compiled once, never mutated
var urlUserinfo = regexp.MustCompile(`://[^\s"']*@`)

// URLUserinfo replaces the userinfo of every URL in text with "***", keeping the scheme and host:
// "tcp://user:secret@host:2376" becomes "tcp://***@host:2376". Docker errors embed DOCKER_HOST
// verbatim, and a DOCKER_HOST can carry credentials.
func URLUserinfo(text string) string {
	return urlUserinfo.ReplaceAllString(text, "://***@")
}
