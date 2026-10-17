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

/**
 * What a failed HTTP response says about the controller, decided here and nowhere else.
 *
 *   - `auth-required`: a 401, or a redirect the browser was told not to follow (a proxy sending the
 *     console to its login page). The controller, or the proxy in front of it, answered; the
 *     console needs a sign-in, which is not a health problem.
 *   - `rejected`: any other 4xx. The request was wrong for the state it met — a missing workload,
 *     a conflict, a role that may not do this — and the controller answered it.
 *   - `controller-error`: a 5xx carrying the envelope code `internal_error`, which only
 *     `apierr.WriteInternal` writes. The controller answered, and something inside it is broken.
 *   - `downstream-error`: a 5xx carrying any other envelope code. The controller answered and
 *     reported trouble beyond it — no agent, an agent that refused, a dispatch that timed out. The
 *     agent banner owns that, and the pill stays as it was.
 *   - `unstructured`: a 5xx with no envelope — a proxy's 502/503/504, an `http.Error` plain-text
 *     body. It degrades the console, and it is not proof the controller answered: behind a proxy, a
 *     dead controller answers every request this way.
 */
export type FailureClass =
  | 'auth-required'
  | 'rejected'
  | 'controller-error'
  | 'downstream-error'
  | 'unstructured'

// The controller's own failure has a single writer, so this one code is a complete allowlist.
// Every other envelope code is downstream, including the codes this console has never seen: the
// agent's wire codes pass straight through to the response, and an agent newer than the console
// sends codes the console cannot know. Degrading on an unknown code would degrade on all of them.
const CONTROLLER_FAILURE_CODE = 'internal_error'

// fetch reports a response it was told not to follow (`redirect: 'manual'`) as an opaqueredirect,
// whose status is 0; a same-origin request has no other way to see one.
const OPAQUE_REDIRECT_STATUS = 0
const UNAUTHORIZED = 401
const FIRST_SERVER_ERROR = 500

/** A controller error envelope: JSON whose `code` and `message` are both strings. */
interface ErrorEnvelope {
  code: string
  message: string
  operationId?: string
}

function isErrorEnvelope(body: unknown): body is ErrorEnvelope {
  if (typeof body !== 'object' || body === null) return false

  const { code, message } = body as Record<string, unknown>

  return typeof code === 'string' && typeof message === 'string'
}

/**
 * classifyFailure takes a failed response's status and its parsed body (undefined when the body was
 * not JSON) and says what the response means for the console's connection state.
 */
export function classifyFailure(status: number, body: unknown): FailureClass {
  if (status === OPAQUE_REDIRECT_STATUS || status === UNAUTHORIZED) return 'auth-required'

  if (status < FIRST_SERVER_ERROR) return 'rejected'

  if (!isErrorEnvelope(body)) return 'unstructured'

  return body.code === CONTROLLER_FAILURE_CODE ? 'controller-error' : 'downstream-error'
}
