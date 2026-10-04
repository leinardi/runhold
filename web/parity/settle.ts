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

// Puts both sides in the same state before anything is read: the same frozen instant, the same
// media, the same density, and a page that has finished rendering.

import type { Browser, BrowserContext, Page } from '@playwright/test'

import { FIXTURE_NOW } from '../src/demo/time.ts'
import { routeThroughCdnCache } from './cdnCache.ts'
import type { SideDriver } from './drivers.ts'
import { VIEWPORTS, type ParityProject } from './selection.ts'

// Loading placeholders on either side; while one is in the page the page has not rendered yet.
const SKELETONS = '.skel, .skel-row, .skeleton, .skeleton-card, .inv-skeleton'

// A page is settled once its DOM has not changed for this long. Long enough to outlast a framework's
// follow-up render, short enough that a one-second countdown cannot keep it unsettled.
const QUIET_MS = 300
const SETTLE_TIMEOUT_MS = 15_000

export async function openSide(browser: Browser, driver: SideDriver, project: ParityProject): Promise<{ context: BrowserContext; page: Page }> {
  const context = await browser.newContext({
    viewport: VIEWPORTS[project.viewport],
    colorScheme: project.theme,
    reducedMotion: 'reduce',
    timezoneId: 'UTC',
    locale: 'en-US',
  })
  await routeThroughCdnCache(context)
  // Fixed, not installed: Date reads the fixture anchor, while timers still run, so the prototype's
  // loading delay and the demo's queries resolve on their own.
  await context.clock.setFixedTime(new Date(FIXTURE_NOW))
  if (driver.side === 'vue') {
    // The demo restores density from storage at startup; theme is left on System, like the
    // prototype, and both follow the emulated colour scheme.
    await context.addInitScript((density) => {
      localStorage.setItem('runhold.density', density)
    }, project.density)
  }
  const page = await context.newPage()
  await page.goto(driver.startUrl)
  await waitForSettled(page)
  if (driver.side === 'proto' && project.density === 'compact') {
    // The prototype keeps density in React state only. It writes the attribute when density
    // changes and never otherwise, so setting it once after mount holds for the whole scenario.
    await page.evaluate(() => document.documentElement.setAttribute('data-density', 'compact'))
    await waitForSettled(page)
  }
  return { context, page }
}

export async function waitForSettled(page: Page): Promise<void> {
  // By element, not by role: a modal hides <main> from the accessibility tree while it is open.
  await page.locator('main').first().waitFor({ state: 'visible', timeout: SETTLE_TIMEOUT_MS })
  await page.waitForFunction((selector) => document.querySelector(selector) === null, SKELETONS, {
    timeout: SETTLE_TIMEOUT_MS,
  })
  await page.evaluate(() => document.fonts.ready.then(() => undefined))
  await page.evaluate(
    ({ quietMs, timeoutMs }) =>
      new Promise<void>((resolve, reject) => {
        let quiet: ReturnType<typeof setTimeout> | undefined
        const observer = new MutationObserver(() => {
          clearTimeout(quiet)
          quiet = setTimeout(done, quietMs)
        })
        const deadline = setTimeout(() => {
          observer.disconnect()
          clearTimeout(quiet)
          reject(new Error(`the page kept changing for ${timeoutMs} ms`))
        }, timeoutMs)
        function done(): void {
          observer.disconnect()
          clearTimeout(deadline)
          resolve()
        }
        observer.observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true })
        quiet = setTimeout(done, quietMs)
      }),
    { quietMs: QUIET_MS, timeoutMs: SETTLE_TIMEOUT_MS },
  )
}
