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
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { mountWithI18n } from '@/test/mount'
import ServiceRemoveDialog from './ServiceRemoveDialog.vue'

async function mountDialog(extra: Record<string, unknown> = {}): Promise<VueWrapper> {
  const wrapper = mountWithI18n(ServiceRemoveDialog, {
    props: { open: true, name: 'api', taskCount: 3, nodes: ['pollux', 'castor'], inStack: true, ...extra },
    attach: true,
  })
  await flushPromises()

  return wrapper
}

function confirmButton(): HTMLButtonElement {
  const buttons = document.querySelectorAll<HTMLButtonElement>('.modal .mf button')

  return buttons[buttons.length - 1]!
}

describe('ServiceRemoveDialog', () => {
  it('is a destructive preflight naming the tasks, nodes and stack label', async () => {
    await mountDialog({ lastSeen: '3 hours ago' })
    const modal = document.querySelector<HTMLElement>('.modal')!

    expect(modal.dataset.variant).toBe('preflight')
    expect(modal.textContent).toContain('Remove api?')
    expect(modal.textContent).toContain('3 task(s) on pollux, castor')
    expect(modal.textContent).toContain('com.docker.stack.namespace')
    expect(modal.textContent).toContain('last task started 3 hours ago')
    expect(confirmButton().getAttribute('aria-disabled')).toBeNull()
  })

  it('blocks a protected service, and lets an admin override it', async () => {
    const wrapper = await mountDialog({ protected: true, canOverride: true })

    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
    document.querySelector<HTMLInputElement>('.pf-override input')!.click()
    await flushPromises()
    confirmButton().click()
    await flushPromises()

    expect(wrapper.emitted('confirm')).toEqual([[true]])
  })

  it('offers no override without the admin role', async () => {
    await mountDialog({ protected: true })

    expect(document.querySelector('.pf-override')).toBeNull()
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
  })

  it('never offers the override against a hard block', async () => {
    await mountDialog({ protected: true, canOverride: true, blocked: { reason: 'safety unknown' } })

    expect(document.querySelector('.pf-override')).toBeNull()
    expect(confirmButton().getAttribute('aria-disabled')).toBe('true')
  })
})
