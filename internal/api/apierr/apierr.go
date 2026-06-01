/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

// Package apierr provides shared HTTP error response helpers for API handlers.
package apierr

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/leinardi/driftlock/internal/logger"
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

// WriteInternal logs the error and writes a 500 JSON error response.
func WriteInternal(resp http.ResponseWriter, action string, err error) {
	logger.L().Error(action, slog.String("err", err.Error()))
	writeErr(resp, http.StatusInternalServerError, "internal_error", "internal server error")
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
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(status)

	encErr := json.NewEncoder(resp).Encode(errJSON{Code: code, Message: message})
	if encErr != nil {
		logger.L().Error("encode error response", slog.String("err", encErr.Error()))
	}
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
