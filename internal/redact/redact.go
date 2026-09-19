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

// queryTicket matches the value of a ticket query parameter: everything after "ticket=" up to the
// next parameter separator, fragment, whitespace, quote or backslash. The backslash matters in log
// lines: slog escapes a quote inside a value as \", and swallowing the backslash would leave an
// unescaped quote that breaks the JSON or logfmt line. A ticket never contains one.
//
//nolint:gochecknoglobals // compiled once, never mutated
var queryTicket = regexp.MustCompile(`([?&]ticket=)[^&#\s"'\\]*`)

// QueryTicket replaces the value of every ticket query parameter in text with "***":
// "/api/stream/events?ticket=abc&x=1" becomes "/api/stream/events?ticket=***&x=1". A WebSocket
// ticket is single-use and short-lived, but until it is redeemed it is a working credential, and
// an upgrade URL that lands in an error message must not carry one.
func QueryTicket(text string) string {
	return queryTicket.ReplaceAllString(text, "${1}***")
}

// Credentials applies every scrubber in this package: URL userinfo and ticket query parameters.
// It is what free text from outside the controller passes through before it is stored or
// exported.
func Credentials(text string) string {
	return QueryTicket(URLUserinfo(text))
}
