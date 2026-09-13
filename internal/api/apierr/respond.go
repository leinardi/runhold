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

package apierr

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/leinardi/runhold/internal/logger"
)

// ListJSON is the envelope every list endpoint answers with (api/openapi.yaml): the page of items
// and the total the page was cut from.
type ListJSON[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

// WriteJSON answers 200 with body encoded as JSON.
//
// No status is written ahead of the body, so an encode failure still becomes a 500 through
// WriteInternal, logged under action.
func WriteJSON(resp http.ResponseWriter, action string, body any) {
	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(body)
	if encErr != nil {
		WriteInternal(resp, action, encErr)
	}
}

// WriteList answers 200 with the {items, total} list envelope, the same way WriteJSON does.
func WriteList[T any](resp http.ResponseWriter, action string, items []T, total int) {
	WriteJSON(resp, action, ListJSON[T]{Items: items, Total: total})
}

// WriteJSONStatus answers status with body encoded as JSON.
//
// The status line is sent before the body is encoded, so an encode failure has nothing left to
// change on the wire and is only logged, at error level under action.
func WriteJSONStatus(resp http.ResponseWriter, status int, action string, body any) {
	encErr := EncodeJSON(resp, status, body)
	if encErr != nil {
		logger.L().Error(action, slog.String("err", encErr.Error()))
	}
}

// EncodeJSON sends status and body encoded as JSON, returning the encode error to a caller that
// logs it its own way. Like WriteJSONStatus, the status line is already out when that error occurs.
func EncodeJSON(resp http.ResponseWriter, status int, body any) error {
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(status)

	//nolint:wrapcheck // returned unwrapped so a caller logs the same error text it did before
	return json.NewEncoder(resp).Encode(body)
}

// WriteAccepted answers 202 for an action accepted for dispatch, with Location pointing at the
// audit event the operation will settle into. The body is marshaled whole before it is written, so
// it carries no trailing newline; a body that cannot be marshaled leaves the 202 without one.
func WriteAccepted(resp http.ResponseWriter, operationID string, body any) {
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.Header().Set("Location", "/api/audit/"+operationID)
	resp.WriteHeader(http.StatusAccepted)

	data, err := json.Marshal(body)
	if err != nil {
		return
	}

	_, _ = resp.Write(data)
}
