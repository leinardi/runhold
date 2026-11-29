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
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { RotateCw, Trash2 } from '@lucide/vue'
import { mountWithI18n } from '@/test/mount'
import ConfirmDialog from './ConfirmDialog.vue'
import { confirmVariant } from './types'

const RESOLVE_HINT = 'Blocked — resolve the verdict above to continue.'
const OVERRIDE_HINT = 'Blocked — an admin can override above.'
const PROTECT = { reason: 'protected by runhold.prune.protect', remedy: 'Remove the label in your IaC.' }
const HARD = { reason: 'safety unknown', remedy: 'Wait for the agent to report.' }
const OVERRIDE = { label: 'Override the protect label' }

// The dialog portals into the body, so every assertion reads the document, after the mount and the
// open-autofocus have settled.
async function mountDialog(props: Record<string, unknown> = {}, slots: Record<string, string> = {}): Promise<VueWrapper> {
  const wrapper = mountWithI18n(ConfirmDialog, {
    props: {
      open: true,
      kind: 'danger',
      icon: Trash2,
      title: 'Remove api?',
      description: 'Removes the container.',
      confirmLabel: 'Remove',
      ...props,
    },
    slots,
    attach: true,
  })
  await flushPromises()
  await new Promise((resolve) => setTimeout(resolve, 0))

  return wrapper
}

function modal(): HTMLElement {
  const el = document.querySelector<HTMLElement>('.modal')
  if (!el) throw new Error('dialog not rendered')

  return el
}

function button(label: string): HTMLButtonElement {
  const found = Array.from(document.querySelectorAll<HTMLButtonElement>('.modal .mf button'))
    .find((b) => b.textContent?.trim() === label)
  if (!found) throw new Error(`button ${label} not found`)

  return found
}

function overrideBox(): HTMLInputElement | null {
  return document.querySelector<HTMLInputElement>('.pf-override input[type="checkbox"]')
}

describe('confirmVariant', () => {
  it.each([
    ['primary', false, false, 'confirm'],
    ['primary', true, false, 'review'],
    ['danger', false, false, 'destroy'],
    ['danger', true, false, 'preflight'],
    ['danger', false, true, 'consequences'],
  ] as const)('%s with preflight=%s steps=%s is %s', (kind, preflight, steps, expected) => {
    expect(confirmVariant(kind, preflight, steps)).toBe(expected)
  })
})

describe('ConfirmDialog', () => {
  it('is an alertdialog for danger and a dialog for primary, with the variant exposed', async () => {
    const danger = await mountDialog({ preflight: { usedBy: 'nothing' } })
    expect(modal().getAttribute('role')).toBe('alertdialog')
    expect(modal().getAttribute('aria-modal')).toBe('true')
    expect(modal().dataset.variant).toBe('preflight')
    danger.unmount()

    await mountDialog({ kind: 'primary', icon: RotateCw, confirmLabel: 'Restart' })
    expect(modal().getAttribute('role')).toBe('dialog')
    expect(modal().dataset.variant).toBe('confirm')
  })

  // Both roles take their accessible name from the title, through the primitive's aria-labelledby
  // (QA-49): a dialog announced without its question is a dialog the reader cannot answer.
  it.each([
    ['danger', Trash2, 'Remove api?'],
    ['primary', RotateCw, 'Restart traefik?'],
  ] as const)('names the %s dialog by its title', async (kind, icon, title) => {
    const wrapper = await mountDialog({ kind, icon, title })

    const labelledBy = modal().getAttribute('aria-labelledby')
    expect(labelledBy).toBeTruthy()
    expect(document.getElementById(labelledBy!)?.textContent?.trim()).toBe(title)
    wrapper.unmount()
  })

  it('focuses Cancel for danger, so a stray Enter never destroys', async () => {
    await mountDialog()
    expect(document.activeElement).toBe(button('Cancel'))
  })

  it('focuses the confirm for primary', async () => {
    await mountDialog({ kind: 'primary', icon: RotateCw, confirmLabel: 'Restart' })
    expect(document.activeElement).toBe(button('Restart'))
  })

  it('takes Esc for itself: one cancel, and nothing behind it hears the key', async () => {
    const behind = vi.fn()
    window.addEventListener('keydown', behind)
    try {
      const wrapper = await mountDialog()
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
      document.activeElement?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
      await flushPromises()

      expect(wrapper.emitted('cancel')).toHaveLength(2)
      expect(behind).not.toHaveBeenCalled()

      // One press, one cancel: the dialog's own Esc handling never adds a second.
      const before = wrapper.emitted('cancel')!.length
      button('Cancel').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
      await flushPromises()
      expect(wrapper.emitted('cancel')).toHaveLength(before + 1)
    } finally {
      window.removeEventListener('keydown', behind)
    }
  })

  it('stops listening for Esc once closed', async () => {
    const wrapper = await mountDialog()
    await wrapper.setProps({ open: false })
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))

    expect(wrapper.emitted('cancel')).toBeUndefined()
  })

  it('keeps a blocked confirm focusable, says why, and never emits', async () => {
    const wrapper = await mountDialog({ blocked: HARD })
    const confirm = button('Remove')

    expect(confirm.getAttribute('aria-disabled')).toBe('true')
    expect(confirm.disabled).toBe(false)
    const hint = document.getElementById(confirm.getAttribute('aria-describedby')!)
    expect(hint?.textContent?.trim()).toBe(RESOLVE_HINT)

    confirm.click()
    await flushPromises()
    expect(wrapper.emitted('confirm')).toBeUndefined()
  })

  it('tells a protect block with an override that an admin can override', async () => {
    await mountDialog({ protectBlock: PROTECT, override: OVERRIDE })
    const confirm = button('Remove')
    const hint = document.getElementById(confirm.getAttribute('aria-describedby')!)

    expect(hint?.textContent?.trim()).toBe(OVERRIDE_HINT)
  })

  it('tells a protect block with no override to resolve the verdict', async () => {
    await mountDialog({ protectBlock: PROTECT })
    const hint = document.getElementById(button('Remove').getAttribute('aria-describedby')!)

    expect(hint?.textContent?.trim()).toBe(RESOLVE_HINT)
    expect(overrideBox()).toBeNull()
  })

  it('shows the verdict as the last row, with the reason and remedy', async () => {
    await mountDialog({ preflight: { usedBy: 'nothing', willHappen: 'gone' }, protectBlock: PROTECT })
    const rows = document.querySelectorAll('.preflight .pf-row')
    const last = rows[rows.length - 1]!

    expect(last.querySelector('.pf-k')?.textContent).toBe('Blocked?')
    expect(last.classList.contains('is-blocked')).toBe(true)
    expect(last.querySelector('.pf-v.bad')?.textContent).toContain(`Yes — ${PROTECT.reason}`)
    expect(last.querySelector('.pf-remedy')?.textContent).toBe(PROTECT.remedy)
  })

  it('shows an unblocked verdict as allowed with confirmation', async () => {
    await mountDialog({ preflight: { usedBy: 'nothing' } })
    const rows = document.querySelectorAll('.preflight .pf-row')

    expect(rows[rows.length - 1]!.querySelector('.pf-v.ok')?.textContent?.trim())
      .toBe('No — allowed with confirmation')
  })

  it('puts each of several "What will happen" facts on its own line', async () => {
    await mountDialog({ preflight: { willHappen: ['deletes 3 containers', 'never touches volumes'] } })
    const lines = document.querySelectorAll('.preflight .pf-line')

    expect([...lines].map((line) => line.textContent)).toEqual(['deletes 3 containers', 'never touches volumes'])
  })

  it('lifts a protect block when the override is ticked, emits confirm(true), and resets on reopen', async () => {
    const wrapper = await mountDialog({ protectBlock: PROTECT, override: OVERRIDE })
    const box = overrideBox()!

    box.click()
    await flushPromises()
    expect(button('Remove').getAttribute('aria-disabled')).toBeNull()
    expect(document.querySelector('.pf-v.ok')?.textContent?.trim())
      .toBe('Overridden for this action — allowed with confirmation')

    button('Remove').click()
    await flushPromises()
    expect(wrapper.emitted('confirm')).toEqual([[true]])

    await wrapper.setProps({ open: false })
    await wrapper.setProps({ open: true })
    await flushPromises()
    expect(overrideBox()!.checked).toBe(false)
    expect(button('Remove').getAttribute('aria-disabled')).toBe('true')
  })

  it('offers no override when a hard block is present, even on a protected target', async () => {
    const wrapper = await mountDialog({ blocked: HARD, protectBlock: PROTECT, override: OVERRIDE })

    expect(overrideBox()).toBeNull()
    const confirm = button('Remove')
    expect(confirm.getAttribute('aria-disabled')).toBe('true')
    expect(document.getElementById(confirm.getAttribute('aria-describedby')!)?.textContent?.trim()).toBe(RESOLVE_HINT)
    // The hard reason comes first: it is the one nothing here can clear.
    expect(document.querySelector('.pf-v.bad')?.textContent).toContain(HARD.reason)

    confirm.click()
    await flushPromises()
    expect(wrapper.emitted('confirm')).toBeUndefined()
  })

  it('treats an override without a protect block as an opt-in', async () => {
    const wrapper = await mountDialog({ preflight: { willHappen: 'prune' }, override: OVERRIDE })

    expect(button('Remove').getAttribute('aria-disabled')).toBeNull()
    button('Remove').click()
    await flushPromises()
    expect(wrapper.emitted('confirm')).toEqual([[false]])

    overrideBox()!.click()
    await flushPromises()
    button('Remove').click()
    await flushPromises()
    expect(wrapper.emitted('confirm')![1]).toEqual([true])
  })

  it('renders a warn note as a discouraged steer', async () => {
    await mountDialog({ note: 'Usually not the right action.', noteKind: 'warn' })
    const note = document.querySelector('.md-note')

    expect(note?.classList.contains('warn')).toBe(true)
    expect(note?.textContent).toContain('Usually not the right action.')
  })

  it('always renders a scope line, runtime by default and Runhold-side on request', async () => {
    const wrapper = await mountDialog()
    expect(document.querySelector('.scope')?.textContent)
      .toContain("Runtime action — Runhold won't change your Compose files or IaC.")
    wrapper.unmount()

    const runhold = await mountDialog({ scope: 'runhold' })
    expect(document.querySelector('.scope')?.textContent)
      .toContain('Runhold-side change — your Compose files, IaC and running workloads are not touched.')
    runhold.unmount()

    await mountDialog({ scope: 'swarm' })
    expect(document.querySelector('.scope')?.textContent)
      .toContain("Runtime action — Runhold won't change your service definitions, stack files or IaC.")
  })

  it('renders steps with their bold leads', async () => {
    await mountDialog({ steps: [{ lead: 'Stops', text: 'the session.' }, { text: 'Nothing else.' }], wide: true })

    expect(modal().dataset.variant).toBe('consequences')
    expect(modal().classList.contains('wide')).toBe(true)
    expect(document.querySelector('.md-steps li b')?.textContent).toBe('Stops')
  })

  it.each(['danger', 'primary'] as const)('cancels once on a scrim click (%s)', async (kind) => {
    const wrapper = await mountDialog({ kind })
    document.querySelector<HTMLElement>('.modal-wrap > .scrim')!.click()
    await flushPromises()

    expect(wrapper.emitted('cancel')).toHaveLength(1)
    expect(wrapper.emitted('confirm')).toBeUndefined()
  })
})

// QA-180: on close the dialog hands focus back to a control that can still take it. Its Escape
// under an overlay is covered with the real overlay, in ShortcutOverlay.test.ts.
describe('ConfirmDialog focus and layering', () => {
  let fixture: HTMLElement | null = null
  let mounted: VueWrapper | null = null
  afterEach(() => {
    mounted?.unmount()
    fixture?.remove()
    mounted = null
    fixture = null
  })

  it('returns focus to the ⋯ trigger when the menu item that opened it has gone', async () => {
    fixture = document.createElement('div')
    fixture.innerHTML = `<main><h1>web</h1><button id="more">⋯</button>
      <div role="menu" aria-labelledby="more" id="menu"><div role="menuitem" tabindex="-1" id="remove">Remove</div></div></main>`
    document.body.appendChild(fixture)
    document.getElementById('remove')!.focus()
    const wrapper = mountWithI18n(ConfirmDialog, {
      props: { open: false, kind: 'danger', icon: Trash2, title: 'Remove api?', description: 'Removes it.', confirmLabel: 'Remove' },
      attach: true,
    })
    mounted = wrapper
    await wrapper.setProps({ open: true })
    document.getElementById('menu')!.remove()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 0))

    await wrapper.setProps({ open: false })
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 0))
    await flushPromises()

    expect(document.activeElement).toBe(document.getElementById('more'))
  })
})
