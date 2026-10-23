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
	"net/http"
	"net/url"
)

// AgentIDParam reads the agent filter from a request's query string.
//
// The contract spells it `agentId` (api/openapi.yaml), and that is what the generated TypeScript
// client and any spec-derived client will send. Several handlers only ever read `agent_id`, which
// meant a spec-conformant caller's filter was silently ignored — a filter that quietly does
// nothing is worse than one that errors, because the response still looks plausible.
//
// Both spellings are accepted, with the spec's taking precedence. `agent_id` is kept because
// existing callers (including Runhold's own older frontend code) send it and dropping it would
// break them for no benefit.
func AgentIDParam(req *http.Request) string {
	query := req.URL.Query()

	if agentID := query.Get("agentId"); agentID != "" {
		return agentID
	}

	return query.Get("agent_id")
}

// FirstParam reads the first of several spellings of a query parameter that is present.
//
// The shipped clients sent snake_case while the OpenAPI document has always declared camelCase, so
// a client generated from the spec sent filters a handler ignored and got the whole inventory
// back — a wrong answer that looks like a complete one. Both are accepted rather than either being
// renamed, because renaming breaks whichever half of the callers uses the other spelling.
func FirstParam(query url.Values, names ...string) string {
	for _, name := range names {
		value := query.Get(name)
		if value != "" {
			return value
		}
	}

	return ""
}

// RespondPage answers a list request with one page of rows: the limit and offset come from the
// request (ParsePagination), total counts every row, and only the rows on the page are mapped to
// their JSON shape before being written in the list envelope (WriteList, encode failures logged
// under action).
func RespondPage[R, J any](
	resp http.ResponseWriter,
	req *http.Request,
	action string,
	rows []R,
	mapFn func(*R) J,
) {
	limit, offset := ParsePagination(req)
	page := Paginate(rows, offset, limit)

	items := make([]J, 0, len(page))
	for idx := range page {
		items = append(items, mapFn(&page[idx]))
	}

	WriteList(resp, action, items, len(rows))
}
