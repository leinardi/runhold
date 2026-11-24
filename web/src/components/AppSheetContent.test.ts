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
import { flushPromises } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import AppSheetContent from './AppSheetContent.vue'
import { Sheet, SheetTitle } from '@/components/ui/sheet'
import { mountWithI18n } from '@/test/mount'

const open = ref(true)

const Harness = defineComponent({
  setup() {
    return () => h(Sheet, { 'open': open.value, 'onUpdate:open': (v: boolean) => { open.value = v } }, {
      default: () => h(AppSheetContent, { side: 'bottom' }, {
        default: () => [h(SheetTitle, null, () => 'Actions'), h('p', { class: 'sheet-body' }, 'Body')],
      }),
    })
  },
})

function closeButton(): HTMLButtonElement | null {
  return document.body.querySelector<HTMLButtonElement>('button[aria-label="Close"]')
}

describe('AppSheetContent', () => {
  afterEach(() => {
    open.value = true
    document.body.innerHTML = ''
  })

  // QA-150: the vendored close button held only an aria-hidden icon, so it had no name.
  it('names its close button and hides the icon from assistive technology', async () => {
    const wrapper = mountWithI18n(Harness, { attach: true })
    await flushPromises()

    const button = closeButton()
    expect(button).not.toBeNull()
    expect(button?.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true')

    wrapper.unmount()
  })

  it('closes the sheet from its close button', async () => {
    const wrapper = mountWithI18n(Harness, { attach: true })
    await flushPromises()
    expect(document.body.querySelector('.sheet-body')).not.toBeNull()

    closeButton()?.click()
    await flushPromises()

    expect(open.value).toBe(false)
    wrapper.unmount()
  })
})

// jsdom applies no stylesheet, so the rule is pinned by its source.
describe('AppSheetContent styles', () => {
  const source = readFileSync(resolve(process.cwd(), 'src/components/AppSheetContent.vue'), 'utf8')
  const phone = source.slice(source.indexOf('@media (max-width: 768px)'))

  it('gives the close button a 44px target on a phone', () => {
    expect(phone).toMatch(/\.app-sheet__close \{[^}]*min-width: 44px;[^}]*min-height: 44px;/)
  })

  it('keeps a wrapped title clear of the close target on a phone', () => {
    expect(phone).toMatch(/\.app-sheet :deep\(h2\) \{\s*padding-inline: var\(--space-6\);/)
  })
})
