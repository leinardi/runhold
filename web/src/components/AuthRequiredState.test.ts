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

import { afterEach, describe, expect, it, vi } from 'vitest'
import AuthRequiredState from './AuthRequiredState.vue'
import { mountWithI18n } from '@/test/mount'
import { clearAuthRequired, recordAuthRequired } from '@/composables/useConnectionState'

const recoverSession = vi.hoisted(() => vi.fn())

vi.mock('@/composables/useSession', () => ({ recoverSession }))

describe('AuthRequiredState', () => {
  afterEach(() => {
    clearAuthRequired()
    recoverSession.mockClear()
  })

  // Basic is answered by the browser's own prompt, which the 401 challenge on /api/me brings back.
  it('offers Sign in for Basic, which asks /api/me again', async () => {
    recordAuthRequired('basic')
    const wrapper = mountWithI18n(AuthRequiredState)

    expect(wrapper.text()).toContain('Sign-in required')
    await wrapper.get('button').trigger('click')

    expect(wrapper.get('button').text()).toBe('Sign in')
    expect(recoverSession).toHaveBeenCalledTimes(1)
  })

  it('sends a proxy user to the proxy and says the page reconnects by itself', () => {
    recordAuthRequired('proxy')
    const wrapper = mountWithI18n(AuthRequiredState)

    expect(wrapper.text()).toContain('Sign in through your proxy; this page reconnects by itself.')
    expect(wrapper.get('button').text()).toBe('Check again')
  })

  // D-4: an api_tokens controller cannot be signed into from the console, so nothing offers to.
  it('offers nothing for a Bearer-only controller', () => {
    recordAuthRequired('bearer')
    const wrapper = mountWithI18n(AuthRequiredState)

    expect(wrapper.text()).toContain('API tokens only')
    expect(wrapper.find('button').exists()).toBe(false)
  })
})
