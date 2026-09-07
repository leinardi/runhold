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

// Package inspectdispatch runs a read-only inspect on an agent and writes the raw Docker document
// back to the caller.
//
// Every /inspect endpoint answers the same shape of question — dispatch one read, hand back what
// the daemon said — and the ways it can fail are identical: the agent may not answer, the daemon
// may refuse, or the agent may answer with nothing at all. That last case matters: an empty body
// is not an empty object, and returning "{}" for it would present "the agent told us nothing" as
// "the daemon says there is nothing here".
//
// Inspects are reads. They take no target lease (dispatcher.Options.ReadOnly) and record no audit
// event, because nothing about the runtime changes.
package inspectdispatch

import (
	"context"
	"net/http"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Dispatcher is the one call this package makes. An interface rather than the concrete type so a
// handler test can answer an inspect without a hub, matching resourceremove.Dispatcher.
type Dispatcher interface {
	Run(ctx context.Context, opts *dispatcher.Options) (wire.ActionResultPayload, error)
}

const contentTypeJSON = "application/json"

// Write dispatches the inspect described by opts and writes its raw JSON payload to resp.
//
// opts.ReadOnly is set here rather than trusted from the caller: this package exists only for
// reads, and a lease taken by one would block the mutations the target is actually waiting on.
func Write(
	resp http.ResponseWriter,
	disp Dispatcher,
	req *http.Request,
	opts *dispatcher.Options,
) {
	opts.ReadOnly = true

	result, err := disp.Run(req.Context(), opts)
	if err != nil {
		apierr.WriteDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		code := "action_failed"
		msg := "action failed"

		if result.Error != nil {
			code = string(result.Error.Code)
			msg = result.Error.Message
		}

		apierr.WriteError(resp, http.StatusInternalServerError, code, msg)

		return
	}

	if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_output",
			"agent returned empty inspect payload",
		)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	_, _ = resp.Write(result.OutputRef.Inline)
}
