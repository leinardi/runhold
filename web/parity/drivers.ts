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

// How each side is driven and read. Everything that legitimately differs between the console
// prototype and the Vue demo in how a fixture is reached or a region is found lives here and only
// here; scenarios.ts names fixtures, never selectors.

import type { Locator, Page } from '@playwright/test'

import type { Region } from './compare/content.ts'
import type { Job, ResourceTab, SettingsSection, View } from './scenarios.ts'
import { portFromEnv } from './selection.ts'

export type Side = 'proto' | 'vue'

// The two local servers of playwright.parity.config.ts: the prototype on 5181 and the demo build on
// 5180. PARITY_PROTO_PORT and PARITY_DEMO_PORT move them; make demo-parity passes the Makefile's pair.
export const PROTO_PORT = portFromEnv(process.env, 'PARITY_PROTO_PORT', 5181)
export const VUE_PORT = portFromEnv(process.env, 'PARITY_DEMO_PORT', 5180)
export const PROTO_ORIGIN = `http://127.0.0.1:${PROTO_PORT}`
export const VUE_ORIGIN = `http://127.0.0.1:${VUE_PORT}`

export interface SideDriver {
  side: Side
  startUrl: string
  // The sidebar landmark, and any wrapper landmark inside it whose children the comparison reads as
  // the sidebar's own (the demo nests its list in a second navigation landmark).
  sidebar: (page: Page) => Locator
  sidebarWrappers: { role: string; name: string }[]
  // Top-level overlays: whatever a modal renders into. The prototype's command palette is a
  // combobox in a scrim rather than a dialog, so its overlay root is the scrim wrapper.
  overlaySelector: string
  // Live regions that announce transient toasts; they are excluded from the shell alerts.
  toastSelector: string
  // Where the style layer files each element, first match wins: an element inside an overlay
  // belongs to the overlay even when the overlay is rendered inside <main>.
  styleRegions: [Region, string][]
  workloadLabel: (name: string) => string
  containerCard: (page: Page, name: string) => Locator
  jobLabel: (job: Job) => string
  settingsSectionLabel: (section: SettingsSection) => string
  // The role of a Resources tab: the prototype draws its tabs as plain buttons.
  resourceTabRole: 'tab' | 'button'
  // Presses a page shortcut where the side listens for it.
  pressShortcut: (page: Page, key: string, modifiers?: { ctrl?: boolean }) => Promise<void>
  // Runs once the start page has loaded, before the harness waits for it to settle.
  ready?: (page: Page) => Promise<void>
  // Makes the controller unreachable, the way each side offers it: the prototype through a prop of
  // its Main board, the demo through its Demo state menu.
  controllerLost: (page: Page) => Promise<void>
}

const CHORD_KEYS: Record<View, string> = {
  dashboard: 'd',
  workloads: 'w',
  containers: 'c',
  resources: 'r',
  nodes: 'n',
  maintenance: 'm',
  activity: 'a',
  settings: 's',
}

const NAV_LABELS: Record<View, string> = {
  dashboard: 'Dashboard',
  workloads: 'Workloads',
  containers: 'Containers',
  resources: 'Resources',
  nodes: 'Nodes',
  maintenance: 'Maintenance',
  activity: 'Activity',
  settings: 'Settings',
}

const RESOURCE_TAB_LABELS: Record<ResourceTab, string> = {
  networks: 'Networks',
  volumes: 'Volumes',
  configs: 'Configs',
  secrets: 'Secrets',
  images: 'Images',
}

// The prototype's SETTINGS_SECTIONS labels (Settings.dc.html); the demo's settings.page.sections.* say
// the same, and where they stop doing so the content layer reports it.
const SETTINGS_LABELS: Record<SettingsSection, string> = {
  authentication: 'Authentication',
  rbac: 'RBAC',
  agents: 'Agents',
  registries: 'Registries',
  notifications: 'Notifications',
  maintenance: 'Maintenance config source',
  terminal: 'Terminal policy',
  audit: 'Audit sinks',
  appearance: 'Appearance',
}

export const proto: SideDriver = {
  side: 'proto',
  startUrl: `${PROTO_ORIGIN}/Main.dc.html`,
  sidebar: (page) => page.getByRole('navigation', { name: 'Main', exact: true }),
  sidebarWrappers: [],
  overlaySelector: '.modal-wrap, [role=dialog], [role=alertdialog]',
  toastSelector: '.toasts',
  styleRegions: [
    ['dialogs', '.modal-wrap, [role=dialog], [role=alertdialog]'],
    ['sidebar', 'nav[aria-label="Main"]'],
    ['banner', 'header'],
    ['main', 'main'],
    ['shell-alerts', '[role=alert]'],
  ],
  workloadLabel: (name) => `Open ${name}`,
  containerCard: (page, name) =>
    page.getByRole('main').getByRole('button', { name: `Open container detail for ${name}`, exact: true }),
  jobLabel: (job) => ({ 'image-check': 'Open job digest-refresh' })[job],
  settingsSectionLabel: (section) => SETTINGS_LABELS[section],
  // The canvas runtime defines __dcSetProps once it has mounted the board.
  ready: async (page) => {
    await page.waitForFunction(() => '__dcSetProps' in window)
  },
  controllerLost: (page) => setKitProps(page, { controller: 'unreachable' }),
  resourceTabRole: 'button',
  // On the canvas the prototype listens for its shortcuts on the console's .app element, not the
  // window (Main.dc.html bindKeyboard), so the key is sent there, without moving the focus.
  pressShortcut: async (page, key, modifiers) => {
    await page.locator('.app').first().dispatchEvent('keydown', { key, ctrlKey: modifiers?.ctrl === true, bubbles: true })
  },
}

// The prototype's demo choices are the props of its Main board (Main.dc.html data-props), sent
// through the canvas runtime as its own editor sends them. A call replaces the props of the one
// before, so the page keeps them all.
async function setKitProps(page: Page, patch: Record<string, unknown>): Promise<void> {
  await page.evaluate((patch) => {
    const kit = window as unknown as {
      __dcSetProps: (board: string, props: Record<string, unknown>) => void
      __parityProps?: Record<string, unknown>
    }
    kit.__parityProps = { ...kit.__parityProps, ...patch }
    kit.__dcSetProps('Main', kit.__parityProps)
  }, patch)
}

export const vue: SideDriver = {
  side: 'vue',
  startUrl: `${VUE_ORIGIN}/`,
  sidebar: (page) => page.getByRole('complementary', { name: 'Main', exact: true }),
  sidebarWrappers: [{ role: 'navigation', name: 'Main navigation' }],
  overlaySelector: '[role=dialog], [role=alertdialog]',
  toastSelector: 'section[aria-label^="Notifications"]',
  styleRegions: [
    ['dialogs', '[role=dialog], [role=alertdialog]'],
    ['sidebar', 'aside[aria-label="Main"]'],
    ['banner', 'header'],
    ['main', 'main'],
    ['shell-alerts', '[role=alert]'],
  ],
  workloadLabel: (name) => `Open ${name}`,
  // A demo container card is labelled with its workload, so the card is found through the action
  // toolbar that carries the container's own name.
  containerCard: (page, name) =>
    page
      .getByRole('main')
      .getByRole('list', { name: 'Containers', exact: true })
      .getByRole('button')
      .filter({ has: page.getByRole('toolbar', { name: `Actions for ${name}`, exact: true }) }),
  jobLabel: (job) => ({ 'image-check': 'Open job digest-refresh' })[job],
  settingsSectionLabel: (section) => SETTINGS_LABELS[section],
  resourceTabRole: 'tab',
  pressShortcut: async (page, key, modifiers) => {
    await page.keyboard.press(modifiers?.ctrl === true ? `Control+${key}` : key)
  },
  controllerLost: async (page) => {
    // By prefix: the demo's collapsed sidebar names the switch from its title, "Demo state — demo
    // build only".
    await vue.sidebar(page).getByRole('button', { name: /^Demo state/ }).click()
    await page.getByRole('menuitemradio', { name: 'Controller unreachable', exact: true }).click()
    // While a menu is open the demo hides the rest of the page from the accessibility tree; read the
    // page only once it has closed.
    await page.getByRole('menu').waitFor({ state: 'hidden' })
  },
}

// Cards and rows are role=button elements holding their own action buttons; a pointer click lands in
// the middle of the card and can hit one of them, so cards are opened from the keyboard.
async function openCard(card: Locator): Promise<void> {
  await card.first().press('Enter')
}

export async function gotoView(driver: SideDriver, page: Page, view: View): Promise<void> {
  await page.evaluate(() => {
    const active = document.activeElement
    if (active instanceof HTMLElement) active.blur()
  })
  await driver.pressShortcut(page, 'g')
  await driver.pressShortcut(page, CHORD_KEYS[view])
  // The chord is the step; the sidebar marking the view current is the proof it landed.
  await driver
    .sidebar(page)
    .locator('[aria-current="page"], [aria-current="true"]')
    .filter({ hasText: NAV_LABELS[view] })
    .first()
    .waitFor({ state: 'visible' })
}

export async function openWorkload(driver: SideDriver, page: Page, name: string): Promise<void> {
  await openCard(page.getByRole('main').getByRole('button', { name: driver.workloadLabel(name), exact: true }))
}

export async function openNode(_driver: SideDriver, page: Page, name: string): Promise<void> {
  await openCard(page.getByRole('main').getByRole('button', { name: `Open node ${name}`, exact: true }))
}

export async function openContainer(driver: SideDriver, page: Page, name: string): Promise<void> {
  await openCard(driver.containerCard(page, name))
}

export async function openJob(driver: SideDriver, page: Page, job: Job): Promise<void> {
  await openCard(page.getByRole('main').getByRole('button', { name: driver.jobLabel(job), exact: true }))
}

export async function openResourceTab(driver: SideDriver, page: Page, tab: ResourceTab): Promise<void> {
  // Tabs carry their count ("Networks 5"), which is fixture data, not part of the target.
  const label = RESOURCE_TAB_LABELS[tab]
  await page
    .getByRole('main')
    .getByRole(driver.resourceTabRole, { name: new RegExp(`^${label}( \\d+)?$`) })
    .first()
    .click()
}

export async function openSettingsSection(driver: SideDriver, page: Page, section: SettingsSection): Promise<void> {
  await page
    .getByRole('navigation', { name: 'Settings sections', exact: true })
    .getByRole('button', { name: driver.settingsSectionLabel(section), exact: true })
    .click()
}

// Clicks the first button of that name on the page's own surface, which on a workload detail is
// the header's action group. Whether a confirmation follows is what the comparison reads, so the
// step does not wait for one.
export async function openWorkloadAction(_driver: SideDriver, page: Page, action: string): Promise<void> {
  await page.getByRole('main').getByRole('button', { name: action, exact: true }).first().click()
}

export async function setControllerLost(driver: SideDriver, page: Page): Promise<void> {
  await driver.controllerLost(page)
  // A click leaves the pointer where it was, over whichever page row lies beneath it, a different
  // one on each side; park it in the corner so neither side captures a hover.
  await page.mouse.move(0, 0)
  // On both sides, so an unreachable prototype is never compared with a healthy demo.
  await page.getByRole('alert').filter({ hasText: 'Lost connection to the controller' }).first().waitFor()
}

export async function openPalette(driver: SideDriver, page: Page): Promise<void> {
  await driver.pressShortcut(page, 'k', { ctrl: true })
  await page.getByRole('option').first().waitFor()
}
