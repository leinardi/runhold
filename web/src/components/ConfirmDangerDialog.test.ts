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

import { afterEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import type { VueWrapper } from '@vue/test-utils'
import { makeTestI18n } from '@/test/i18n'
import ConfirmDangerDialog from './ConfirmDangerDialog.vue'

// The dialog teleports its content, so assertions run against the document rather than the wrapper
// — and the teleported tree only exists once the mount has settled.
let mounted: VueWrapper | null = null

async function mountDialog(props: Record<string, unknown>): Promise<VueWrapper> {
  mounted = mount(ConfirmDangerDialog, {
    props: { open: true, title: 'Remove network', description: 'Remove it?', ...props },
    global: { plugins: [makeTestI18n()] },
    attachTo: document.body,
  })

  await mounted.vm.$nextTick()
  await new Promise((resolve) => setTimeout(resolve, 0))

  return mounted
}

afterEach(() => {
  mounted?.unmount()
  mounted = null
  document.body.innerHTML = ''
})

function confirmButton(): HTMLButtonElement {
  const buttons = Array.from(document.querySelectorAll('button'))
  const action = buttons.find((btn) => btn.textContent?.trim() === 'Remove')
    ?? buttons.find((btn) => btn.textContent?.trim() === 'Confirm')

  if (!action) throw new Error('confirm button not found')

  return action as HTMLButtonElement
}

describe('ConfirmDangerDialog blocking', () => {
  it('confirms an unblocked action', async () => {
    const wrapper = await mountDialog({ confirmLabel: 'Remove' })

    confirmButton().click()
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('confirm')).toHaveLength(1)
  })

  // The point of the whole preflight: a resource nothing may remove cannot be confirmed past, and
  // the server's own reason is shown rather than a generic refusal.
  it('disables the confirm for an unsupported removal and shows the reason', async () => {
    const reason = 'network driver "weave" is not one Runhold supports removing'
    const wrapper = await mountDialog({ confirmLabel: 'Remove', blockedReason: reason })

    expect(confirmButton().disabled).toBe(true)
    expect(document.body.textContent).toContain(reason)

    confirmButton().click()
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('confirm')).toBeUndefined()
  })

  // A protect label blocks by default. With no override switch — a viewer — it stays blocked.
  it('blocks a protected resource when no override is offered', async () => {
    await mountDialog({ confirmLabel: 'Remove', protected: true })

    expect(confirmButton().disabled).toBe(true)
  })

  // With the switch, the admin has to make the decision explicitly: the confirm stays disabled
  // until it is on, and then reports that the override was chosen.
  it('unblocks a protected resource only once the override switch is on', async () => {
    const wrapper = await mountDialog({
      confirmLabel: 'Remove',
      protected: true,
      optInLabel: 'Override the protect label',
      optInDescription: 'Recorded as an audit event.',
    })

    expect(confirmButton().disabled).toBe(true)

    const toggle = document.querySelector('#confirm-opt-in') as HTMLElement
    expect(toggle).not.toBeNull()

    toggle.click()
    await wrapper.vm.$nextTick()

    expect(confirmButton().disabled).toBe(false)

    confirmButton().click()
    await wrapper.vm.$nextTick()

    expect(wrapper.emitted('confirm')?.[0]).toEqual([true])
  })

  // An unsupported removal is not overridable by anyone: the switch cannot clear it.
  it('keeps an unsupported removal blocked even with the override switch on', async () => {
    const wrapper = await mountDialog({
      confirmLabel: 'Remove',
      blockedReason: 'volumes of scope "global" are not removable through Runhold',
      optInLabel: 'Override the protect label',
      optInDescription: 'Recorded as an audit event.',
    })

    ;(document.querySelector('#confirm-opt-in') as HTMLElement).click()
    await wrapper.vm.$nextTick()

    expect(confirmButton().disabled).toBe(true)
  })
})

// Vue casts an absent Boolean-typed prop to false, so `danger` declared as a plain optional boolean
// made every caller that omitted it — container removal among them — render the *non*-dangerous
// dialog: an info icon and an ordinary confirm button, for an action that destroys a container.
describe('ConfirmDangerDialog danger default', () => {
  it('treats an omitted danger prop as dangerous', async () => {
    await mountDialog({ confirmLabel: 'Remove' })

    expect(document.body.innerHTML).toContain('danger-solid')
  })

  it('honours an explicit danger=false', async () => {
    await mountDialog({ confirmLabel: 'Remove', danger: false })

    expect(document.body.innerHTML).not.toContain('danger-solid')
  })
})
