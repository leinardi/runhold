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

import { describe, expect, it } from 'vitest'

import { classifyFailure, type FailureClass } from './responseClass'

function envelope(code: string): unknown {
  return { code, message: `${code} happened` }
}

// The structured 5xx codes the controller emits today besides its own internal_error, by where they
// come from. Each one is an answer about something beyond the controller, so none degrades the pill.
const DOWNSTREAM_CODES: Array<[string, number]> = [
  // Routing: no agent, or none that can take the request.
  ['no_agent', 502],
  ['agent_unavailable', 502],
  ['agent_offline', 502],
  ['no_manager', 502],
  ['no_dispatcher', 503],
  // Dispatch.
  ['timeout', 504],
  // Agent output the controller could not use.
  ['bad_agent_output', 502],
  ['no_output', 502],
  // Agent-refused actions: the fallback, then every wire.ErrorCode.
  ['action_failed', 500],
  ['docker_unavailable', 500],
  ['not_found', 500],
  ['conflict', 500],
  ['internal', 500],
  ['internal', 502],
  ['log_driver_unsupported', 500],
  ['too_large', 500],
  ['timeout', 500],
  ['too_many_streams', 500],
  ['shell_not_found', 500],
  ['terminal_disabled', 500],
  ['removal_unsupported', 500],
  ['service_logs_unsupported', 500],
  ['service_update_unsupported', 500],
  // A code no console release has seen: an agent newer than the console can send one.
  ['some_future_code', 500],
]

describe('classifyFailure', () => {
  it.each<[string, number, unknown, FailureClass]>([
    // A redirect the browser was told not to follow: a proxy sending the console to its login page.
    ['an opaqueredirect', 0, undefined, 'auth-required'],
    ['a 401 with an envelope', 401, envelope('unauthorized'), 'auth-required'],
    ['a 401 with a plain-text body', 401, undefined, 'auth-required'],
    ['a 400', 400, envelope('bad_request'), 'rejected'],
    ['a 403', 403, envelope('forbidden'), 'rejected'],
    ['a 404', 404, envelope('not_found'), 'rejected'],
    ['a 409', 409, envelope('conflict'), 'rejected'],
    ['a 422', 422, envelope('invalid'), 'rejected'],
    ['a 429', 429, envelope('rate_limited'), 'rejected'],
    ['a 4xx without an envelope', 418, undefined, 'rejected'],
    ['the controller\'s own internal_error', 500, envelope('internal_error'), 'controller-error'],
    ['a non-JSON 502', 502, undefined, 'unstructured'],
    ['a proxy 503', 503, undefined, 'unstructured'],
    ['a proxy 504', 504, undefined, 'unstructured'],
    ['JSON without a code', 502, { message: 'bad gateway' }, 'unstructured'],
    ['a code that is not a string', 500, { code: 500, message: 'boom' }, 'unstructured'],
    ['a code without a message', 500, { code: 'internal_error' }, 'unstructured'],
    ['a JSON array', 500, ['internal_error'], 'unstructured'],
    ['JSON null', 500, null, 'unstructured'],
  ])('classifies %s', (_name, status, body, expected) => {
    expect(classifyFailure(status, body)).toBe(expected)
  })

  it.each(DOWNSTREAM_CODES)('does not degrade on %s at %d', (code, status) => {
    expect(classifyFailure(status, envelope(code))).toBe('downstream-error')
  })
})
