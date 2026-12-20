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
import { expect, type Page, test } from '@playwright/test'

// The languages with the shortest and the longest reasons.
const LANGUAGES = ['en', 'de', 'fr'] as const

// 1024 px is where the action bar wraps to the page's left edge, beside the sidebar (QA-204).
const WIDTHS = [800, 1024, 1280, 1440] as const

const PAGES = [
  { list: 'workloads', row: 'main [data-shortcut-row]', tips: 4 },
  { list: 'containers', row: 'main [data-shortcut-row]', tips: 3 },
  { list: 'nodes', row: 'main [data-shortcut-row]', tips: 2 },
  { list: 'maintenance', row: 'main .maint-row', tips: 2 },
] as const

// Refuses every action, through the demo's own switch.
async function loseController(page: Page): Promise<void> {
  await page.locator('.demo-btn').filter({ visible: true }).press('Enter')
  await page.locator('.demo-menu__item').nth(1).press('Enter')
}

// The reasons that start left of the page's content, under the sidebar, or end past its right edge.
function tipsOutside(page: Page, text?: string): Promise<string[]> {
  return page.evaluate((longReason) => {
    const { left } = document.querySelector('main')!.getBoundingClientRect()
    const { clientWidth } = document.documentElement
    return [...document.querySelectorAll('.detail-actionbar .tip')].flatMap((tip) => {
      if (longReason) tip.textContent = longReason
      const box = tip.getBoundingClientRect()
      return box.left < left || box.right > clientWidth ? [`${Math.round(box.left)}-${Math.round(box.right)} ${tip.textContent}`] : []
    })
  }, text)
}

for (const locale of LANGUAGES) {
  for (const width of WIDTHS) {
    test.describe(`the reasons an action is refused, in ${locale} at ${width} px`, () => {
      test.use({ locale, viewport: { width, height: 900 } })

      for (const { list, row, tips } of PAGES) {
        test(`stay beside the sidebar and inside the page on a detail page of ${list}`, async ({ page }) => {
          await page.goto(`/${list}`)
          await page.locator(row).first().click({ position: { x: 8, y: 8 } })
          await expect(page.locator('.detail-actionbar')).toBeVisible()
          await loseController(page)
          await expect.poll(() => page.locator('.detail-actionbar .tip').count()).toBeGreaterThanOrEqual(tips)

          expect(await tipsOutside(page)).toEqual([])
          expect(await tipsOutside(page, 'Ein langer Grund, der nicht in eine Zeile passt. '.repeat(4))).toEqual([])
          expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
        })
      }
    })
  }
}
