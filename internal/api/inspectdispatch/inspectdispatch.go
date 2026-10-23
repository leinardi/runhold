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

// Package inspectdispatch runs a read-only inspect on an agent and writes the Docker document back
// to the caller, its environment values and log-driver secrets redacted.
//
// Every /inspect endpoint answers the same shape of question — dispatch one read, hand back what
// the daemon said — and the ways it can fail are identical: the agent may not answer, the daemon
// may refuse, or the agent may answer with nothing at all. That last case matters: an empty body
// is not an empty object, and returning "{}" for it would present "the agent told us nothing" as
// "the daemon says there is nothing here".
//
// Inspects are reads. They go through dispatcher.Call, which takes no target lease and records no
// audit event, because nothing about the runtime changes. The package holds only a
// dispatcher.Caller, so it cannot reach an audited dispatch even by mistake.
package inspectdispatch

import (
	"net/http"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/redact"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const contentTypeJSON = "application/json"

// Redactor removes what one kind of document must not carry beyond what Fetch already redacts.
type Redactor func(document []byte) ([]byte, error)

// Write dispatches the inspect described by opts and writes its redacted JSON payload to resp,
// after Fetch's redaction and then each of extra in turn.
func Write(
	resp http.ResponseWriter,
	disp dispatcher.Caller,
	req *http.Request,
	opts *dispatcher.CallOptions,
	extra ...Redactor,
) {
	payload, ok := Fetch(resp, disp, req, opts)
	if !ok {
		return
	}

	for _, redactor := range extra {
		var err error

		payload, err = redactor(payload)
		if err != nil {
			// Unreachable for a document Fetch could parse, and still refused rather than sent: a
			// redaction that did not run is a document nobody checked.
			apierr.WriteError(resp, http.StatusBadGateway, "bad_agent_output",
				"agent returned an inspect payload that could not be redacted")

			return
		}
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	_, _ = resp.Write(payload) //nolint:gosec // daemon JSON served as JSON
}

// Fetch dispatches the inspect described by opts and returns the agent's document, with every
// environment value and every log-driver option that is not known to be safe redacted
// (redact.InspectEnv). When it returns false it has already written the error response, and the
// caller must write nothing more.
//
// It exists apart from Write for a caller that decorates the document before answering.
func Fetch(
	resp http.ResponseWriter,
	disp dispatcher.Caller,
	req *http.Request,
	opts *dispatcher.CallOptions,
) ([]byte, bool) {
	result, err := disp.Call(req.Context(), opts)
	if err != nil {
		apierr.WriteDispatchError(resp, "dispatch "+string(opts.Action), err)

		return nil, false
	}

	if result.Status == wire.ActionStatusFailure {
		code := "action_failed"
		msg := "action failed"

		if result.Error != nil {
			code = string(result.Error.Code)
			msg = result.Error.Message
		}

		apierr.WriteError(resp, http.StatusInternalServerError, code, msg)

		return nil, false
	}

	if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_output",
			"agent returned empty inspect payload",
		)

		return nil, false
	}

	// Never the raw document: environment values and log-driver options are as secret as anything
	// Runhold holds. One that cannot be read cannot be redacted either, so it is not sent at all.
	redacted, err := redact.InspectEnv(result.OutputRef.Inline)
	if err != nil {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"bad_agent_output",
			"agent returned an inspect payload that is not a JSON document",
		)

		return nil, false
	}

	return redacted, true
}
