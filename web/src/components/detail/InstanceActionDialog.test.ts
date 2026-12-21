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
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { i18n, SUPPORTED_LOCALES, type Locale } from '@/i18n'
import '@/test/inLocale'
import InstanceActionDialog from './InstanceActionDialog.vue'

type Action = 'restart' | 'stop' | 'remove'

let wrapper: VueWrapper | undefined

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = 'en'
})

async function title(locale: Locale, action: Action, scope: 'one' | 'all', count: number): Promise<string> {
  i18n.global.locale.value = locale
  wrapper = mount(InstanceActionDialog, {
    props: {
      request: { action, scope, subject: 'web', targets: Array.from({ length: count }, (_, n) => ({ id: `c${n}`, name: `web.${n}` })) },
      isCompose: true,
      confirmLabel: 'ok',
    },
    global: { plugins: [i18n] },
  })
  await flushPromises()
  const dialog = document.querySelector('[role="alertdialog"], [role="dialog"]')!
  const text = document.getElementById(dialog.getAttribute('aria-labelledby')!)!.textContent!.trim()
  wrapper.unmount()
  return text
}

// What "all instances" is called in each language's confirmation. The scope is in the words, never in
// the plural form: Russian takes the form of 1 for 21 as well.
const ALL: Record<Locale, string> = {
  en: 'all instances',
  cs: 'všechny instance',
  de: 'Alle Instanzen',
  es: 'todas las instancias',
  fr: 'toutes les instances',
  it: 'tutte le istanze',
  nl: 'Alle instanties',
  pl: 'wszystkie instancje',
  'pt-BR': 'todas as instâncias',
  ru: 'все экземпляры',
  sv: 'alla instanser',
  uk: 'всі екземпляри',
  'zh-CN': '全部实例',
}

describe.each(SUPPORTED_LOCALES)('a confirmation for every instance, in %s', (locale) => {
  it.each<Action>(['restart', 'stop', 'remove'])('says so at 1 and at 21 for %s, and not for one instance', async (action) => {
    for (const count of [1, 21]) {
      const text = await title(locale, action, 'all', count)
      expect(text).toContain(ALL[locale])
      // In brackets, full-width ones in Chinese.
      expect(text).toMatch(new RegExp(`[(（]${count}\\b`))
      expect(text).toContain('web')
    }
    expect(await title(locale, action, 'one', 1)).not.toContain(ALL[locale])
  })
})
