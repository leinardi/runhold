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
// The embedded fonts (theming-and-i18n.md, Fonts): every letter of every translation but Chinese,
// which uses the system's, is drawn from a bundled file in all three stacks, and a page downloads the
// Ext and Cyrillic files only when it shows such a letter.

import { readdir, readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'

const LOCALES = join(import.meta.dirname, '../src/i18n/locales')
const STACKS = ['--font-sans', '--font-cond', '--font-mono'] as const

// Letters of the languages the Ext and Cyrillic files are for: a workload or a host may be named
// with one that no catalog has.
const ALPHABETS = { pl: 'ąćęłńóśźż', cs: 'čďěňřšťůž', ru: 'ёжйщъыьэюя', uk: 'іїєґ' }

/** Every letter of a text, in both cases: labels are drawn in capitals. */
function letters(text: string, tag: string): string[] {
  return [...new Set(text + text.toLocaleUpperCase(tag) + text.toLocaleLowerCase(tag))]
    .filter(char => /\p{L}/u.test(char) && !/\p{Script=Han}/u.test(char))
}

async function catalogText(tag: string): Promise<string> {
  const files = (await readdir(join(LOCALES, tag))).filter(name => name.endsWith('.json'))
  return (await Promise.all(files.map(name => readFile(join(LOCALES, tag, name), 'utf8')))).join('')
}

/**
 * The letters no bundled font of a stack has. A letter that a bundled font has looks the same
 * whatever font follows it in the list; any other takes the shape of the font that follows.
 */
function missing(page: Page, stack: string, chars: string[]): Promise<string[]> {
  return page.evaluate(async ([property, list]) => {
    const names = getComputedStyle(document.documentElement).getPropertyValue(property).split(',').map(name => name.trim())
    // The stack's own families, without the normal-width ones the condensed stack falls back to.
    const own = names[0].replace(/["']$/, '')
    const families = names.filter(name => name.startsWith(own)).join(',')
    // One family at a time: WebKit loads only the first of a list.
    await Promise.all(families.split(',').map(family => document.fonts.load(`400 40px ${family}`, list.join(''))))
    const context = document.createElement('canvas').getContext('2d', { willReadFrequently: true })
    if (!context || families === '') throw new Error('nothing to draw with')
    const drawn = (char: string, last: string) => {
      context.clearRect(0, 0, 80, 80)
      context.font = `400 40px ${families}, ${last}`
      context.fillText(char, 10, 55)
      return context.getImageData(0, 0, 80, 80).data.join()
    }
    return list.filter(char => drawn(char, 'serif') !== drawn(char, 'monospace'))
  }, [stack, chars] as const)
}

/** The bundled font files the page asks for from now on. */
function fontRequests(page: Page): string[] {
  const names: string[] = []
  page.on('request', (request) => {
    const name = /\/(ibm-plex-[^/]*)\.woff2$/.exec(new URL(request.url()).pathname)?.[1]
    if (name) names.push(name)
  })
  return names
}

test('draws every letter of every translation from a bundled font', async ({ page }) => {
  await page.goto('/settings')
  const texts: [string, string][] = Object.entries(ALPHABETS)
  for (const tag of await readdir(LOCALES)) texts.push([tag, await catalogText(tag)])
  for (const [tag, text] of texts) {
    for (const stack of STACKS) {
      expect(await missing(page, stack, letters(text, tag)), `${tag} in ${stack}`).toEqual([])
    }
  }
  // The check can fail: the fonts have no Greek.
  expect(await missing(page, '--font-sans', ['a', 'Ω', 'ω'])).not.toEqual([])
})

// The pages with the most symbols the base files lack: arrows and the plus-minus marks of a table.
for (const path of ['/', '/workloads', '/activity']) {
  test(`${path} in English downloads no Ext or Cyrillic file`, async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('runhold.locale', 'en'))
    const requests = fontRequests(page)
    await page.goto(path, { waitUntil: 'networkidle' })
    await page.evaluate(() => document.fonts.ready)
    expect(requests).not.toEqual([])
    expect(requests.filter(name => /-(?:ext|cyrillic)-/.test(name))).toEqual([])
  })
}

test.describe('in a Polish browser', () => {
  test.use({ locale: 'pl-PL' })

  test('the dashboard downloads the Ext files, and no Cyrillic one', async ({ page }) => {
    const requests = fontRequests(page)
    await page.goto('/')
    await expect(page.locator('html')).toHaveAttribute('lang', 'pl')
    await expect.poll(() => requests.filter(name => name.includes('-ext-'))).not.toEqual([])
    await page.evaluate(() => document.fonts.ready)
    expect(requests.filter(name => name.includes('-cyrillic-'))).toEqual([])
  })
})

for (const { browser, tag } of [{ browser: 'ru-RU', tag: 'ru' }, { browser: 'uk-UA', tag: 'uk' }]) {
  test.describe(`in a ${browser} browser`, () => {
    test.use({ locale: browser })

    test('the dashboard downloads the Cyrillic files', async ({ page }) => {
      const requests = fontRequests(page)
      await page.goto('/')
      await expect(page.locator('html')).toHaveAttribute('lang', tag)
      await expect.poll(() => requests.filter(name => name.includes('-cyrillic-'))).not.toEqual([])
    })
  })
}
