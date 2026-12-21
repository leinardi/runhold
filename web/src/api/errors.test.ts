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
import { inLocale } from '@/test/inLocale'
import { ApiError, errorMessage } from './errors'

describe('errorMessage', () => {
  // QA-156: a console whose proxy now forwards a viewer is refused with the API's
  // "insufficient permissions"; the toast says it in the console's words.
  it('words a role refusal for the operator', () => {
    const refusal = new ApiError(403, 'forbidden', 'insufficient permissions')

    expect(errorMessage(refusal, 'Restart failed')).toBe('Admin role required: your role cannot make this change.')
  })

  // The CSRF refusal is the console's own request at fault, not the role.
  it('leaves any other refusal as the API words it', () => {
    expect(errorMessage(new ApiError(403, 'csrf_header_required', 'missing header'), 'x')).toBe('missing header')
    expect(errorMessage(new Error('boom'), 'x')).toBe('boom')
    expect(errorMessage(undefined, 'fallback')).toBe('fallback')
  })

  it('words a code that says it all in the UI language, and changes no English', () => {
    const inUse = new ApiError(409, 'in_use', 'the resource is still in use; remove or detach its consumers first')

    expect(errorMessage(inUse, 'x')).toBe(inUse.message)
    expect(inLocale('it', () => errorMessage(inUse, 'x'))).toBe('la risorsa è ancora in uso; prima rimuovi o scollega i suoi utilizzatori')
  })

  // The message names the operation holding the target, which no code carries.
  it('keeps the controller text of a code whose message says more', () => {
    const busy = new ApiError(409, 'target_busy', 'target already has an action in flight: operation op-1')

    expect(inLocale('it', () => errorMessage(busy, 'x'))).toBe(busy.message)
  })
})
