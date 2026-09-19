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

// Package apierr provides shared HTTP error response helpers for API handlers.
package apierr

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/leinardi/runhold/internal/logger"
)

const (
	contentTypeJSON = "application/json"
	defaultLimit    = 100
	maxLimit        = 500
)

type errJSON struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// IsNotFound reports whether err is a sql.ErrNoRows (resource not found).
func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

// WriteUnauthenticated writes a 401 JSON error response.
func WriteUnauthenticated(resp http.ResponseWriter) {
	writeErr(resp, http.StatusUnauthorized, "unauthenticated", "authentication required")
}

// WriteForbidden writes a 403 JSON error response.
func WriteForbidden(resp http.ResponseWriter) {
	writeErr(resp, http.StatusForbidden, "forbidden", "insufficient permissions")
}

// WriteNotFound writes a 404 JSON error response.
func WriteNotFound(resp http.ResponseWriter) {
	writeErr(resp, http.StatusNotFound, "not_found", "resource not found")
}

// IsCanceled reports whether err came from the caller going away rather than from anything this
// side got wrong. A browser that navigates off a page aborts its in-flight fetches, and every read
// still running for that request fails with context.Canceled on the way out.
func IsCanceled(err error) bool {
	return errors.Is(err, context.Canceled)
}

// WriteInternal logs the error and writes a 500 JSON error response.
//
// A canceled request is logged at debug, not error: the client hung up, nothing failed on this
// side, and nobody is left to read the 500 either. Logging those at error level turns ordinary page
// navigation into a wall of ERROR lines that buries the faults worth looking at.
func WriteInternal(resp http.ResponseWriter, action string, err error) {
	LogFailure(action, err)
	writeErr(resp, http.StatusInternalServerError, "internal_error", "internal server error")
}

// LogFailure logs a request-fatal error, for the handlers that write their own response body and so
// cannot go through WriteInternal. Same level rule as WriteInternal.
func LogFailure(action string, err error) {
	if IsCanceled(err) {
		logger.L().Debug(action, slog.String("err", err.Error()))

		return
	}

	logger.L().Error(action, slog.String("err", err.Error()))
}

// LogDegraded records a best-effort read that failed and was skipped rather than failing the
// request. Same level rule as WriteInternal: a caller that hung up is debug, anything else warns.
// attrs carry the read's own context (which service, which node) ahead of the error.
//
// It is for reads on the request context only. Its cancel detection is context.Canceled, so it is
// the wrong tool for a failed response write (a hung-up socket fails with a stream error that does
// not wrap it) and pointless on the detached operation context, which a client cannot cancel.
func LogDegraded(action string, err error, attrs ...slog.Attr) {
	args := make([]any, 0, len(attrs)+1)
	for _, attr := range attrs {
		args = append(args, attr)
	}

	args = append(args, slog.String("err", err.Error()))

	if IsCanceled(err) {
		logger.L().Debug(action, args...)

		return
	}

	logger.L().Warn(action, args...)
}

// WriteInternalError logs err and writes a 500 JSON error response.
func WriteInternalError(resp http.ResponseWriter, err error) {
	WriteInternal(resp, "internal error", err)
}

// WriteError writes a JSON error response with the given HTTP status, code, and message.
func WriteError(resp http.ResponseWriter, status int, code, message string) {
	writeErr(resp, status, code, message)
}

func writeErr(resp http.ResponseWriter, status int, code, message string) {
	WriteJSONStatus(resp, status, "encode error response", errJSON{Code: code, Message: message})
}

// ParsePagination extracts limit and offset from query params.
// limit defaults to 100, max 500. offset defaults to 0.
func ParsePagination(req *http.Request) (limit, offset int) {
	limit = defaultLimit
	offset = 0

	if raw := req.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err == nil && parsed > 0 {
			limit = min(parsed, maxLimit)
		}
	}

	if raw := req.URL.Query().Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	return limit, offset
}

// Paginate slices items applying offset and limit. Returns nil for empty results.
func Paginate[T any](items []T, offset, limit int) []T {
	if offset >= len(items) {
		return nil
	}

	end := min(offset+limit, len(items))

	return items[offset:end]
}
