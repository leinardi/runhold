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
// The console in one language, for reviewing its translation (make locale-screenshots LOCALE=de):
// every page and detail page, the Settings sections, the dialogs that confirm or preview an action,
// the runtime panel, the command palette, the shortcuts, and the controller being unreachable, on a
// phone and a desktop, in both themes. It finds its way by URLs, roles and classes, never by text, so
// it works in every language. A shot with text cut off by the screen or by its box gets a .clipped.txt
// beside it: a longer translation is the usual reason.

import { mkdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

import { expect, type Locator, type Page, test } from '@playwright/test'

import { waitForSettled } from '../parity/settle.ts'
import { FIXTURE_NOW } from '../src/demo/time.ts'
import { SCREENSHOTS_DIR } from './server.ts'

// In the case the app writes a tag, so that LOCALE=pt-br works too.
const LOCALE = Intl.getCanonicalLocales(process.env.SCREENSHOTS_LOCALE || [])[0] ?? ''
const VIEWPORTS = [{ width: 390, height: 844 }, { width: 1440, height: 900 }] as const
const HIDE_DEMO_SWITCH = '.demo-btn { display: none !important; }'

interface Shot {
  name: string
  path: string
  /** Takes the page from its first screen to the one to shoot. */
  act?: (page: Page) => Promise<void>
}

const ROW = 'main [role="button"][tabindex="0"], main [data-shortcut-row]'

const settled = async (page: Page) => waitForSettled(page)

// Opens the nth row of a list, by its corner: its middle may hold a control of its own.
const openRow = (index: number) => async (page: Page) => {
  const { pathname } = new URL(page.url())
  await page.locator(ROW).nth(index).click({ position: { x: 8, y: 8 } })
  await page.waitForURL(url => url.pathname !== pathname)
  await settled(page)
}

// Skips a shot of something this page does not offer, such as an action that is blocked here.
async function press(button: Locator): Promise<void> {
  const offered = await button.count() > 0 && !(await button.isDisabled())
  test.skip(!offered, 'not offered here')
  await button.click()
}

// Presses the nth button of a detail page's action bar. A phone's bar holds the first action and the
// one that opens a sheet with the rest.
const act = (row: number, action: number) => async (page: Page) => {
  await openRow(row)(page)
  const bar = page.locator('.detail-actionbar button').filter({ visible: true })
  const compact = await page.locator('.detail-actionbar--fixed').count() > 0
  if (!compact || action < 2) return press(bar.nth(action))
  await press(bar.nth(1))
  await press(page.locator('.detail-actionsheet__list button').filter({ visible: true }).nth(action - 2))
}

// The texts on the screen that run past it, or past a box that cuts them off without an ellipsis.
function clippedTexts(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const found = new Set<string>()
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      const text = node.textContent?.trim()
      if (!text || !node.parentElement?.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue
      const range = document.createRange()
      range.selectNodeContents(node)
      const box = range.getBoundingClientRect()
      let right = window.innerWidth
      for (let el: Element | null = node.parentElement; el; el = el.parentElement) {
        const style = getComputedStyle(el)
        // Text for screen readers only lives in a box of a pixel, and a scrolled or shortened one is
        // within reach.
        if (el.getBoundingClientRect().width <= 1 || style.overflowX === 'auto' || style.overflowX === 'scroll' || style.textOverflow === 'ellipsis' || style.webkitLineClamp !== 'none') {
          right = Number.POSITIVE_INFINITY
          break
        }
        if (style.position === 'fixed') break
        if (style.overflowX !== 'visible') right = Math.min(right, el.getBoundingClientRect().right)
      }
      if (box.right > right + 1) found.add(`${Math.round(box.right - right)}px  ${text.slice(0, 120)}`)
    }
    return [...found]
  })
}

const list = (length: number) => Array.from({ length }, (_, index) => index)

const SHOTS: readonly Shot[] = [
  ...['', 'workloads', 'containers', 'nodes', 'maintenance', 'activity', 'nowhere',
    'resources/images', 'resources/networks', 'resources/volumes', 'resources/configs', 'resources/secrets']
    .map(path => ({ name: path.replace('/', '-') || 'dashboard', path })),
  ...list(14).map(index => ({ name: `workload-${index}`, path: 'workloads', act: openRow(index) })),
  ...list(5).map(index => ({ name: `container-${index}`, path: 'containers', act: openRow(index) })),
  ...list(4).map(index => ({ name: `node-${index}`, path: 'nodes', act: openRow(index) })),
  ...list(3).flatMap((index): Shot[] => {
    const row = (page: Page) => page.locator('main .maint-row').nth(index)
    return [
      { name: `job-${index}`, path: 'maintenance', act: async page => row(page).click({ position: { x: 8, y: 8 } }) },
      ...[0, 1].map(button => ({
        name: `job-${index}-${button === 0 ? 'run' : 'dry-run'}`,
        path: 'maintenance',
        act: async (page: Page) => press(row(page).locator('.qa button').nth(button)),
      })),
    ]
  }),
  ...['authentication', 'rbac', 'agents', 'registries', 'notifications', 'maintenance', 'terminal', 'audit', 'appearance']
    .map(section => ({ name: `settings-${section}`, path: `settings?section=${section}` })),
  { name: 'settings-language', path: 'settings?section=appearance', act: async page => page.locator('main [role="combobox"]').click() },
  ...[['workload', 'workloads'], ['container', 'containers'], ['node', 'nodes']].flatMap(([name, path]) =>
    list(8).map(index => ({ name: `${name!}-action-${index}`, path: path!, act: act(0, index) }))),
  {
    name: 'logs-range',
    path: 'containers',
    act: async (page) => {
      await act(0, 0)(page)
      await page.locator('.dl-range-trigger').click()
      await page.locator('.dl-range-pop .dl-datepicker input').first().focus()
    },
  },
  { name: 'palette', path: '', act: async page => page.keyboard.press('Control+k') },
  {
    name: 'palette-search',
    path: '',
    act: async (page) => {
      await page.keyboard.press('Control+k')
      await page.keyboard.type('traefik')
    },
  },
  { name: 'shortcuts', path: '', act: async page => page.keyboard.press('?') },
  ...['', 'workloads', 'maintenance'].map(path => ({
    name: `unreachable-${path || 'dashboard'}`,
    path,
    act: async (page: Page) => {
      // The demo's own switch, in the sidebar: behind the menu button on a phone.
      const drawer = page.locator('header button[aria-controls][aria-expanded]').first()
      const compact = await page.locator('.demo-btn').filter({ visible: true }).count() === 0
      if (compact) await drawer.click()
      await page.locator('.demo-btn').filter({ visible: true }).press('Enter')
      await page.locator('.demo-menu__item').nth(1).press('Enter')
      if (compact) await page.keyboard.press('Escape')
    },
  })),
]

test.describe.configure({ mode: 'parallel', timeout: 45_000 })

for (const scheme of ['light', 'dark'] as const) {
  for (const viewport of VIEWPORTS) {
    for (const { name, path, act: perform } of SHOTS) {
      test(`${name} ${viewport.width} ${scheme}`, async ({ page }) => {
        expect(LOCALE, 'SCREENSHOTS_LOCALE names the language').not.toBe('')
        await page.setViewportSize(viewport)
        await page.clock.setFixedTime(new Date(FIXTURE_NOW))
        await page.emulateMedia({ colorScheme: scheme })
        await page.addInitScript(([theme, locale]) => {
          localStorage.setItem('runhold.theme', theme)
          localStorage.setItem('runhold.locale', locale)
        }, [scheme, LOCALE] as const)
        await page.goto(path)
        // First: a language the console does not ship shows another one.
        await expect(page.locator('html')).toHaveAttribute('lang', LOCALE)
        await settled(page)
        await perform?.(page)
        await settled(page)
        await page.addStyleTag({ content: HIDE_DEMO_SWITCH })
        // A label too long for its place can push the page wider than the screen.
        expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
        await page.mouse.move(0, 0)
        const file = join(SCREENSHOTS_DIR, `${name}-${viewport.width}-${scheme}`)
        const clipped = await clippedTexts(page)
        mkdirSync(SCREENSHOTS_DIR, { recursive: true })
        if (clipped.length > 0) writeFileSync(`${file}.clipped.txt`, `${clipped.join('\n')}\n`)
        // The whole page, by growing the viewport as docs.shots.ts does: fullPage would leave the bars
        // that stick to the screen in the middle of the shot.
        const height = await page.evaluate(() => document.documentElement.scrollHeight)
        if (height > viewport.height) await page.setViewportSize({ width: viewport.width, height })
        await settled(page)
        await page.screenshot({ path: `${file}.png`, animations: 'disabled' })
      })
    }
  }
}
