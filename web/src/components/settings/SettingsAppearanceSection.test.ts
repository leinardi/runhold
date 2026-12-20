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

import { afterEach, describe, it, expect, vi } from 'vitest'
import { Select } from '@/components/ui/select'
import { i18n, SUPPORTED_LOCALES } from '@/i18n'
import { languageName } from '@/lib/languageName'
import '@/test/inLocale'
import SettingsAppearanceSection from './SettingsAppearanceSection.vue'
import { mountWithI18n } from '@/test/mount'

describe('SettingsAppearanceSection', () => {
  // accessibility.md: every input has a programmatically associated label.
  it('names the Reduce motion switch and reports its state', async () => {
    const wrapper = mountWithI18n(SettingsAppearanceSection, { props: { reducedMotion: true } })
    const toggle = wrapper.get('[role="switch"]')

    expect(toggle.attributes('aria-label')).toBe('Reduce motion')
    expect(toggle.attributes('aria-checked')).toBe('true')

    await toggle.trigger('click')
    expect(wrapper.emitted('toggleReducedMotion')).toHaveLength(1)
  })

  describe('the language', () => {
    afterEach(() => {
      i18n.global.locale.value = 'en'
      localStorage.removeItem('runhold.locale')
    })

    async function open() {
      const wrapper = mountWithI18n(SettingsAppearanceSection, { props: { reducedMotion: false }, attach: true })
      const trigger = wrapper.get('[role="combobox"]')
      await trigger.trigger('keydown', { key: 'Enter' })
      const options = () => [...document.querySelectorAll<HTMLElement>('[role="option"]')]
      await vi.waitFor(() => expect(options()).toHaveLength(SUPPORTED_LOCALES.length))

      return { wrapper, trigger, options }
    }

    async function pick(option: HTMLElement) {
      option.focus()
      option.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
      await vi.waitFor(() => expect(localStorage.getItem('runhold.locale')).toBe(option.lang))
    }

    it('lists every language by its own name', async () => {
      const { trigger, options } = await open()

      expect(trigger.attributes('aria-label')).toBe('Language')
      expect(options().map(option => [option.lang, option.textContent!.trim()])).toEqual(SUPPORTED_LOCALES.map(tag => [tag, languageName(tag)]))
    })

    it('switches to the one chosen', async () => {
      const { options } = await open()
      await pick(options().find(option => option.lang === 'it')!)

      expect(i18n.global.locale.value).toBe('it')
    })

    // A language the browser asked for is not stored; choosing it, though it already shows, is.
    it('stores the language that already shows when it is chosen', async () => {
      const { wrapper, options } = await open()
      expect(localStorage.getItem('runhold.locale')).toBeNull()
      expect(wrapper.findComponent(Select).props('modelValue')).toBe('en')
      await pick(options().find(option => option.lang === 'en')!)
    })
  })
})
