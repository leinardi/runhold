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

package audit

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
)

// Export formats, and the batch the export pages the log in: large enough that a long log is few
// queries, small enough that memory stays bounded however long the log is.
const (
	formatCSV    = "csv"
	formatNDJSON = "ndjson"
	exportBatch  = 500
)

// exportColumns is the CSV header, in the order every row writes its cells.
var exportColumns = []string{
	"startedAt", "endedAt", "operationId", "runId", "trigger", "actor", "action", "result",
	"targetType", "targetId", "targetName", "nodeId", "errorDetails", "outcome",
}

// Export handles GET /api/audit/export: every event List's filters match, in List's order, as one
// download. Nothing is paged, so the file is the whole answer rather than one page of it.
func (hdl *Handler) Export(resp http.ResponseWriter, req *http.Request) {
	queryParams := req.URL.Query()

	format := queryParams.Get("format")
	if format == "" {
		format = formatCSV
	}

	if format != formatCSV && format != formatNDJSON {
		apierr.WriteError(
			resp,
			http.StatusBadRequest,
			"invalid_param",
			"format must be csv or ndjson",
		)

		return
	}

	filterParams, invalid := parseFilters(queryParams)
	if invalid != "" {
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_param", invalid)

		return
	}

	// Pinned to the moment the export starts: an event recorded while the batches are read would
	// otherwise shift every later offset of a newest-first export, repeating a row.
	now := time.Now().UTC()
	if filterParams.Until.IsZero() || filterParams.Until.After(now) {
		filterParams.Until = now
	}

	filterParams.Limit = exportBatch

	// The first batch is read before anything is written, so a failing database still answers with
	// an error rather than an empty file.
	rows, err := hdl.queries.ListAuditEventsFiltered(req.Context(), &filterParams)
	if err != nil {
		apierr.WriteInternal(resp, "list audit events for export", err)

		return
	}

	writer := startExport(resp, format, now)

	hdl.streamExport(req, writer, &filterParams, rows)
}

// startExport writes the download's headers and returns the writer for its body.
func startExport(resp http.ResponseWriter, format string, now time.Time) *exportWriter {
	name := "runhold-audit-" + now.Format("20060102T150405Z") + "." + format

	resp.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	resp.Header().Set("Cache-Control", "no-store")

	if format == formatNDJSON {
		resp.Header().Set("Content-Type", "application/x-ndjson")
		resp.WriteHeader(http.StatusOK)

		return &exportWriter{ndjson: json.NewEncoder(resp)}
	}

	resp.Header().Set("Content-Type", "text/csv; charset=utf-8")
	resp.WriteHeader(http.StatusOK)

	writer := &exportWriter{csv: csv.NewWriter(resp)}
	_ = writer.csv.Write(exportColumns)

	return writer
}

// streamExport writes the first batch and every one after it. A failure once the body has started
// aborts the response: the client then sees a broken download, never a file that looks complete
// and silently stops partway.
func (hdl *Handler) streamExport(
	req *http.Request,
	writer *exportWriter,
	filterParams *db.AuditFilterParams,
	rows []db.AuditEvent,
) {
	for {
		for idx := range rows {
			evt := auditEventToJSON(&rows[idx])

			err := writer.write(&evt)
			if err != nil {
				panic(http.ErrAbortHandler)
			}
		}

		if len(rows) < exportBatch {
			break
		}

		filterParams.Offset += exportBatch

		var err error

		rows, err = hdl.queries.ListAuditEventsFiltered(req.Context(), filterParams)
		if err != nil {
			panic(http.ErrAbortHandler)
		}
	}

	err := writer.flush()
	if err != nil {
		panic(http.ErrAbortHandler)
	}
}

// exportWriter writes events in one of the two formats: as the AuditEvent object GET /api/audit
// returns, one per line, or as one CSV row of flat cells with the structured outcome as a JSON cell.
type exportWriter struct {
	csv    *csv.Writer
	ndjson *json.Encoder
}

func (wrt *exportWriter) write(evt *auditEventJSON) error {
	if wrt.ndjson != nil {
		err := wrt.ndjson.Encode(evt)
		if err != nil {
			return fmt.Errorf("encode audit event: %w", err)
		}

		return nil
	}

	outcome := ""

	if evt.Outcome != nil {
		encoded, err := json.Marshal(evt.Outcome)
		if err != nil {
			return fmt.Errorf("encode audit outcome: %w", err)
		}

		outcome = string(encoded)
	}

	cells := []string{
		evt.StartedAt,
		deref(evt.EndedAt),
		evt.OperationID,
		deref(evt.RunID),
		evt.Trigger,
		cell(evt.Actor),
		evt.Action,
		evt.Result,
		evt.TargetType,
		cell(evt.TargetID),
		cell(
			deref(evt.TargetName),
		),
		cell(deref(evt.NodeID)),
		cell(deref(evt.ErrorDetails)),
		outcome,
	}

	err := wrt.csv.Write(cells)
	if err != nil {
		return fmt.Errorf("write audit row: %w", err)
	}

	return nil
}

func (wrt *exportWriter) flush() error {
	if wrt.csv == nil {
		return nil
	}

	wrt.csv.Flush()

	err := wrt.csv.Error()
	if err != nil {
		return fmt.Errorf("flush audit export: %w", err)
	}

	return nil
}

func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

// cell keeps a free-text value from being read as a formula. Actors, container names and error text
// come from outside the controller, and a spreadsheet evaluates a cell that starts with one of
// these; a leading apostrophe makes it text again (OWASP, CSV injection).
func cell(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}

	return value
}
