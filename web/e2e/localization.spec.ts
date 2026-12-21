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
import { expect, type Page, type Route, test } from '@playwright/test'

// What each language says on the Settings page: its heading and the name of the Language control.
const LANGUAGES = [
  { tag: 'en', name: 'English', settings: 'Settings', language: 'Language' },
  { tag: 'cs', name: 'Čeština', settings: 'Nastavení', language: 'Jazyk' },
  { tag: 'de', name: 'Deutsch', settings: 'Einstellungen', language: 'Sprache' },
  { tag: 'es', name: 'Español', settings: 'Ajustes', language: 'Idioma' },
  { tag: 'fr', name: 'Français', settings: 'Paramètres', language: 'Langue' },
  { tag: 'it', name: 'Italiano', settings: 'Impostazioni', language: 'Lingua' },
  { tag: 'nl', name: 'Nederlands', settings: 'Instellingen', language: 'Taal' },
  { tag: 'pl', name: 'Polski', settings: 'Ustawienia', language: 'Język' },
  { tag: 'pt-BR', name: 'Português (Brasil)', settings: 'Configurações', language: 'Idioma' },
  { tag: 'ru', name: 'Русский', settings: 'Настройки', language: 'Язык' },
  { tag: 'sv', name: 'Svenska', settings: 'Inställningar', language: 'Språk' },
  { tag: 'uk', name: 'Українська', settings: 'Налаштування', language: 'Мова' },
  { tag: 'zh-CN', name: '简体中文', settings: '设置', language: '语言' },
] as const

// The browser that should open in each language, by what it asks for.
const BROWSERS = [
  { asks: 'cs-CZ', opens: 'cs' },
  { asks: 'de-AT', opens: 'de' },
  { asks: 'es-MX', opens: 'es' },
  { asks: 'fr-CA', opens: 'fr' },
  { asks: 'it-CH', opens: 'it' },
  { asks: 'nl-BE', opens: 'nl' },
  { asks: 'pl-PL', opens: 'pl' },
  // Every Portuguese is the one that ships.
  { asks: 'pt', opens: 'pt-BR' },
  { asks: 'pt-PT', opens: 'pt-BR' },
  { asks: 'ru-RU', opens: 'ru' },
  { asks: 'sv-FI', opens: 'sv' },
  { asks: 'uk-UA', opens: 'uk' },
  { asks: 'zh-SG', opens: 'zh-CN' },
  { asks: 'ja-JP', opens: 'en' },
] as const

const CATALOG = /\/assets\/it-[\w-]+\.js$/

const texts = (tag: string) => LANGUAGES.find(language => language.tag === tag)!
const stored = (page: Page) => page.evaluate(() => localStorage.getItem('runhold.locale'))

async function expectLanguage(page: Page, tag: string): Promise<void> {
  await expect(page.locator('html')).toHaveAttribute('lang', tag)
  await expect(page.getByRole('heading', { name: texts(tag).settings, exact: true })).toBeVisible()
}

async function choose(page: Page, from: string, to: string): Promise<void> {
  await page.getByRole('combobox', { name: texts(from).language }).click()
  await page.getByRole('option', { name: texts(to).name }).click()
}

// Marks the page, so a reload or a navigation shows: either loads a page without the mark.
async function mark(page: Page): Promise<void> {
  await page.evaluate(() => { document.body.dataset.sameLoad = 'yes' })
}

const expectSamePage = (page: Page) => expect(page.locator('body')).toHaveAttribute('data-same-load', 'yes')

// Nothing the host asks for: each test says which language its browser wants.
test.use({ locale: 'en-US' })

for (const { tag } of LANGUAGES) {
  test(`a stored choice opens the console in ${tag}`, async ({ page }) => {
    await page.addInitScript(locale => localStorage.setItem('runhold.locale', locale), tag)
    await page.goto('/settings')
    await expectLanguage(page, tag)

    const other = tag === 'en' ? 'it' : 'en'
    await choose(page, tag, other)
    await expectLanguage(page, other)
    await expect.poll(() => stored(page)).toBe(other)
  })
}

for (const { asks, opens } of BROWSERS) {
  test.describe(`a first visit asking for ${asks}`, () => {
    test.use({ locale: asks })

    test(`opens in ${opens}, without storing it`, async ({ page }) => {
      await page.goto('/settings')
      await expectLanguage(page, opens)
      expect(await stored(page)).toBeNull()
    })
  })
}

// Traditional Chinese is not the Chinese that ships: detection goes on to the browser's next language.
for (const { languages, opens } of [{ languages: ['zh-TW', 'de'], opens: 'de' }, { languages: ['zh-TW'], opens: 'en' }]) {
  test(`a first visit asking for ${languages.join(', ')} opens in ${opens}`, async ({ page }) => {
    await page.addInitScript(list => Object.defineProperty(navigator, 'languages', { get: () => list }), languages)
    await page.goto('/settings')
    await expectLanguage(page, opens)
    expect(await stored(page)).toBeNull()
  })
}

test('English downloads no other catalog', async ({ page }) => {
  const requested: string[] = []
  page.on('request', request => requested.push(request.url()))
  await page.goto('/settings')
  await expectLanguage(page, 'en')
  expect(requested.filter(url => CATALOG.test(url))).toEqual([])
})

test.describe('a catalog that does not arrive', () => {
  const toast = (page: Page) => page.locator('[data-sonner-toast]').filter({ hasText: 'Could not load Italiano' })

  test('leaves the console as it is, and Retry switches once it is there', async ({ page }) => {
    await page.route(CATALOG, route => route.abort())
    await page.goto('/settings?section=appearance')
    await expectLanguage(page, 'en')
    await mark(page)

    await choose(page, 'en', 'it')
    await expect(toast(page)).toBeVisible()
    await expectSamePage(page)
    await expectLanguage(page, 'en')
    expect(page.url()).toContain('/settings?section=appearance')
    expect(await stored(page)).toBeNull()

    await page.unroute(CATALOG)
    await toast(page).getByRole('button', { name: 'Retry' }).click()
    await expectLanguage(page, 'it')
    await expectSamePage(page)
    expect(await stored(page)).toBe('it')
  })

  test('offers a reload when trying again does not help, and opens in the language then', async ({ page }) => {
    await page.route(CATALOG, route => route.abort())
    await page.goto('/settings?section=appearance')
    await choose(page, 'en', 'it')
    await toast(page).getByRole('button', { name: 'Retry' }).click()
    const reload = toast(page).getByRole('button', { name: 'Reload' })
    await expect(reload).toBeVisible()
    await mark(page)
    await expectSamePage(page)

    await page.unroute(CATALOG)
    await reload.click()
    await expectLanguage(page, 'it')
    await expect(page.locator('body')).not.toHaveAttribute('data-same-load')
    expect(page.url()).toContain('/settings?section=appearance')
    expect(await stored(page)).toBe('it')
  })

  test('opens the console in English at startup, with the stored choice kept', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('runhold.locale', 'it'))
    await page.route(CATALOG, route => route.abort())
    await page.goto('/settings')
    await expectLanguage(page, 'en')
    await expect(toast(page)).toBeVisible()
    expect(await stored(page)).toBe('it')

    await page.unroute(CATALOG)
    await toast(page).getByRole('button', { name: 'Retry' }).click()
    await expectLanguage(page, 'it')
  })

  test('keeps an open panel when trying again fails', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('runhold.locale', 'it'))
    await page.route(CATALOG, route => route.abort())
    await page.goto('/containers')
    await page.getByRole('button', { name: /^Open / }).first().click()
    await expect(page).toHaveURL(/\/containers\/./)
    const { href } = new URL(page.url())
    await page.getByRole('button', { name: 'Logs', exact: true }).click()
    const panel = page.getByRole('tab', { name: 'Logs' })
    await expect(panel).toBeVisible()
    await mark(page)

    await toast(page).getByRole('button', { name: 'Retry' }).click()
    await expect(toast(page).getByRole('button', { name: 'Reload' })).toBeVisible()
    await expectSamePage(page)
    await expect(panel).toBeVisible()
    expect(page.url().split('?')[0]).toBe(href.split('?')[0])
  })

  // Held back until released, as a slow or stalled connection does.
  async function stall(page: Page): Promise<() => Promise<void>> {
    const held: Route[] = []
    await page.route(CATALOG, (route) => { held.push(route) })

    return async () => {
      await expect.poll(() => held.length).toBeGreaterThan(0)
      const answered = page.waitForResponse(CATALOG)
      await Promise.all(held.splice(0).map(route => route.continue()))
      await (await answered).finished()
    }
  }

  test('opens in English after the limit, and a late answer changes nothing until Retry', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('runhold.locale', 'it'))
    const release = await stall(page)
    await page.goto('/settings', { waitUntil: 'commit' })
    await expectLanguage(page, 'en')
    await expect(toast(page)).toBeVisible()

    await release()
    await page.waitForTimeout(500)
    await expectLanguage(page, 'en')
    expect(await stored(page)).toBe('it')

    await toast(page).getByRole('button', { name: 'Retry' }).click()
    await expectLanguage(page, 'it')
  })

  test('never replaces a language chosen meanwhile', async ({ page }) => {
    const release = await stall(page)
    await page.goto('/settings?section=appearance')
    await choose(page, 'en', 'it')
    await choose(page, 'en', 'en')
    await expect.poll(() => stored(page)).toBe('en')

    await release()
    await page.waitForTimeout(500)
    await expectLanguage(page, 'en')
    expect(await stored(page)).toBe('en')
    await expect(toast(page)).toHaveCount(0)
  })

  // A page chunk that is gone is another matter: the page it belongs to cannot open without it.
  test('does not stop a missing page chunk from recovering', async ({ page }) => {
    await page.goto('/settings?section=appearance')
    await stall(page)
    await choose(page, 'en', 'it')
    // Gone for this page, its preload included, and there for the next one.
    let gone = true
    page.once('domcontentloaded', () => { gone = false })
    await page.route(/\/assets\/NodesPage-[\w-]+\.js$/, route => gone ? route.abort() : route.continue())
    await mark(page)
    await page.getByRole('link', { name: 'Nodes' }).click()
    await expect(page.locator('body')).not.toHaveAttribute('data-same-load')
    await expect(page).toHaveURL(/\/nodes$/)
    await expect(page.getByRole('heading', { name: 'Nodes', level: 1 })).toBeVisible()
  })
})
