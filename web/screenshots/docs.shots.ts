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

// The screenshots the documentation site's homepage shows, each in the light and the dark theme: the
// Dashboard (the hero), the Workloads list, a workload's detail page, Maintenance, Containers, Nodes
// and the Images tab of Resources. The demo has
// one static dataset (src/demo/data.js), so there is no scenario to choose; the clock is frozen on
// the fixture's anchor, as in the parity harness, so relative times read as data.js writes them.
// The theme is stored explicitly (useTheme's runhold.theme) and the colour scheme emulated to match.
// The sidebar's Demo state switch, which exists only in demo builds, is hidden.

import { join } from 'node:path'

import { expect, type Page, test } from '@playwright/test'

import { waitForSettled } from '../parity/settle.ts'
import { FIXTURE_NOW } from '../src/demo/time.ts'
import { SCREENSHOTS_DIR } from './server.ts'

type Scheme = 'light' | 'dark'

const SCHEMES: readonly Scheme[] = ['light', 'dark']
const HIDE_DEMO_SWITCH = '.demo-btn { display: none !important; }'

async function open(page: Page, scheme: Scheme, path: string): Promise<void> {
  await page.clock.setFixedTime(new Date(FIXTURE_NOW))
  await page.emulateMedia({ colorScheme: scheme })
  await page.addInitScript((theme) => {
    localStorage.setItem('runhold.theme', theme)
  }, scheme)
  await page.goto(path)
  await page.addStyleTag({ content: HIDE_DEMO_SWITCH })
}

function pageHeight(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollHeight)
}

// A whole page is shot by growing the viewport to the page's height rather than with fullPage: the
// sidebar is as tall as the viewport, so a fullPage shot would end it at the first screen.
// firstScreen keeps the shot to the first viewport: the homepage's hero sits beside the tagline, where
// a whole page would be a long strip.
async function shoot(page: Page, name: string, scheme: Scheme, firstScreen = false): Promise<void> {
  await waitForSettled(page)
  await expect(page.locator('html')).toHaveAttribute('data-theme', scheme)
  await page.mouse.move(0, 0)
  const viewport = page.viewportSize()
  if (viewport === null) throw new Error('the screenshots need a fixed viewport')
  const height = await pageHeight(page)
  if (height > viewport.height && !firstScreen) {
    await page.setViewportSize({ width: viewport.width, height })
    await waitForSettled(page)
    expect(await pageHeight(page), 'the page grew with the viewport').toBe(height)
  }
  await page.screenshot({ path: join(SCREENSHOTS_DIR, `${name}-${scheme}.png`), animations: 'disabled' })
}

for (const scheme of SCHEMES) {
  test(`dashboard ${scheme}`, async ({ page }) => {
    await open(page, scheme, '')
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await expect(page.getByText('traefik').first()).toBeVisible()
    await shoot(page, 'dashboard', scheme, true)
  })

  test(`workloads ${scheme}`, async ({ page }) => {
    await open(page, scheme, 'workloads')
    await expect(page.getByRole('heading', { name: 'Workloads', level: 1 })).toBeVisible()
    await expect(page.getByText('traefik').first()).toBeVisible()
    await shoot(page, 'workloads', scheme)
  })

  test(`workload-detail ${scheme}`, async ({ page }) => {
    await open(page, scheme, 'workloads')
    await page.getByRole('button', { name: 'Open traefik', exact: true }).click()
    await expect(page).toHaveURL(/\/workloads\/[^/]+$/)
    await expect(page.getByRole('heading', { name: /traefik/, level: 1 })).toBeVisible()
    await shoot(page, 'workload-detail', scheme)
  })

  test(`maintenance ${scheme}`, async ({ page }) => {
    await open(page, scheme, 'maintenance')
    await expect(page.getByRole('heading', { name: 'Maintenance', level: 1 })).toBeVisible()
    await expect(page.getByText('prune').first()).toBeVisible()
    await shoot(page, 'maintenance', scheme)
  })

  test(`containers ${scheme}`, async ({ page }) => {
    await open(page, scheme, 'containers')
    await expect(page.getByRole('heading', { name: 'Containers', level: 1 })).toBeVisible()
    await expect(page.getByText('traefik').first()).toBeVisible()
    await shoot(page, 'containers', scheme)
  })

  test(`nodes ${scheme}`, async ({ page }) => {
    await open(page, scheme, 'nodes')
    await expect(page.getByRole('heading', { name: 'Nodes', level: 1 })).toBeVisible()
    await expect(page.getByText('helios').first()).toBeVisible()
    await shoot(page, 'nodes', scheme)
  })

  test(`resources ${scheme}`, async ({ page }) => {
    await open(page, scheme, 'resources/images')
    await expect(page.getByRole('heading', { name: 'Resources', level: 1 })).toBeVisible()
    await expect(page).toHaveURL(/\/resources\/images$/)
    await shoot(page, 'resources', scheme)
  })
}
