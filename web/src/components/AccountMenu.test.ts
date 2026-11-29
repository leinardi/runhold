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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { flushPromises, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import AccountMenu from './AccountMenu.vue'
import { forgetUser, useSession } from '@/composables/useSession'
import { clearAuthRequired, recordAuthRequired } from '@/composables/useConnectionState'
import { mountWithI18n } from '@/test/mount'

const ADMIN = { subject: 'ada', displayName: 'Ada Admin', role: 'admin' as const, source: 'local_admin' }

function mountMenu(): VueWrapper {
  return mountWithI18n(AccountMenu, { stubs: { RouterLink: RouterLinkStub }, attach: true })
}

function popoverText(): string {
  return document.body.querySelector('[role="dialog"][aria-label="Account details"]')?.textContent ?? ''
}

async function openMenu(wrapper: VueWrapper) {
  await wrapper.get('.topbar__user-chip').trigger('click')
  await flushPromises()
}

describe('AccountMenu', () => {
  afterEach(() => {
    useSession().user.value = null
    clearAuthRequired()
  })

  it('names the signed-in identity, its role and its mode', async () => {
    useSession().user.value = ADMIN
    const wrapper = mountMenu()

    expect(wrapper.get('.topbar__name').text()).toBe('Ada Admin')
    expect(wrapper.get('.topbar__role').text()).toBe('admin')

    await openMenu(wrapper)

    expect(popoverText()).toContain('Ada Admin')
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(true)
  })

  // QA-177: while sign-in is required the console is signed in as nobody, and says so in words
  // rather than with a "Signed in as" over fields that are all a dash.
  it('says Not signed in while sign-in is required', async () => {
    recordAuthRequired('basic')
    const wrapper = mountMenu()

    expect(wrapper.get('.topbar__name').text()).toBe('Not signed in')
    expect(wrapper.get('.topbar__user-chip').attributes('aria-label')).toBe('Account: not signed in. Open account details.')

    await openMenu(wrapper)

    expect(popoverText()).toContain('Not signed in')
    expect(popoverText()).not.toContain('Signed in as')
    expect(popoverText()).not.toContain('—')
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(false)

    wrapper.unmount()
  })

  // A forgotten identity is nobody: no name, no role, and no admin link left over from before.
  it('names nobody once the user is forgotten', async () => {
    useSession().user.value = ADMIN
    const wrapper = mountMenu()

    forgetUser()
    await flushPromises()

    expect(wrapper.get('.topbar__name').text()).toBe('—')
    expect(wrapper.get('.topbar__role').text()).toBe('')
    expect(wrapper.get('.topbar__avatar').text()).toBe('—')
    expect(wrapper.get('.topbar__user-chip').attributes('aria-label')).not.toContain('Ada')

    await openMenu(wrapper)

    expect(popoverText()).not.toContain('Ada')
    expect(wrapper.findComponent(RouterLinkStub).exists()).toBe(false)
  })
})

// QA-103: the account chip is a 44px touch target on a phone, as every top-bar control is.
describe('AccountMenu chip on a phone', () => {
  it('is 44px wide and tall at 768 px and below', () => {
    const source = readFileSync(resolve(process.cwd(), 'src/components/AccountMenu.vue'), 'utf8')
    const phone = source.slice(source.indexOf('@media (max-width: 768px)'))

    expect(phone).toMatch(/\.topbar__user-chip \{\s*min-width: 44px;\s*height: 44px;/)
  })
})
