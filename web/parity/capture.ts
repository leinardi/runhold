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

// Reads a settled page into the regions the content layer compares, keeping the raw snapshots so the
// report can show exactly what each side said.

import type { Locator, Page } from '@playwright/test'

import { parseAriaSnapshot, type AriaNode } from './compare/ariaTree.ts'
import type { Region, RegionTrees } from './compare/content.ts'
import { collectStyles, type StyledElement } from './compare/style.ts'
import type { SideDriver } from './drivers.ts'
import { normalizeTree } from './normalize.ts'

// Landmarks a shell alert sits outside of: anything inside them belongs to that region already.
const REGION_ROOTS = 'main, header, nav, aside, [role=dialog], [role=alertdialog]'

export interface Capture {
  trees: RegionTrees
  raw: Record<Region, string>
  styles: StyledElement[]
}

async function snapshot(locator: Locator): Promise<string> {
  return (await locator.count()) === 0 ? '' : locator.first().ariaSnapshot()
}

// Indexes of the elements matching `selector` that are not inside `outside` (nor inside another
// match), in document order.
async function topLevelIndexes(page: Page, selector: string, outside: string): Promise<number[]> {
  return page.evaluate(
    ({ selector, outside }) => {
      const all = [...document.querySelectorAll(selector)]
      return all
        .map((el, index) => ({ el, index }))
        .filter(({ el }) => el.parentElement?.closest(outside) === null && el.parentElement?.closest(selector) === null)
        .map(({ index }) => index)
    },
    { selector, outside },
  )
}

async function snapshotAll(page: Page, selector: string, outside: string): Promise<string> {
  const indexes = await topLevelIndexes(page, selector, outside)
  const parts = await Promise.all(indexes.map((i) => page.locator(selector).nth(i).ariaSnapshot()))
  return parts.filter((part) => part.trim() !== '').join('\n')
}

// Replaces each wrapper node by its children, so a list nested one landmark deeper on one side still
// lines up item by item with the other.
function unwrap(nodes: AriaNode[], wrappers: readonly { role: string; name: string }[]): AriaNode[] {
  return nodes.flatMap((node) =>
    wrappers.some((w) => w.role === node.role && w.name === node.name)
      ? unwrap(node.children, wrappers)
      : [{ ...node, children: unwrap(node.children, wrappers) }],
  )
}

// A region snapshot is one landmark node; the comparison reads its children, so the landmark's own
// role and name (which differ between the sides for the sidebar) never count as a difference.
function contents(yaml: string): AriaNode[] {
  const nodes = parseAriaSnapshot(yaml)
  return nodes.length === 1 && nodes[0] !== undefined ? nodes[0].children : nodes
}

export async function capture(driver: SideDriver, page: Page): Promise<Capture> {
  const raw: Record<Region, string> = {
    sidebar: await snapshot(driver.sidebar(page)),
    banner: await snapshot(page.getByRole('banner')),
    'shell-alerts': await snapshotAll(page, '[role=alert], [role=status]', `${REGION_ROOTS}, ${driver.toastSelector}`),
    main: await snapshot(page.getByRole('main')),
    dialogs: await snapshotAll(page, driver.overlaySelector, driver.toastSelector),
  }
  const trees: RegionTrees = {
    sidebar: normalizeTree(unwrap(contents(raw.sidebar), driver.sidebarWrappers)),
    banner: normalizeTree(contents(raw.banner)),
    'shell-alerts': normalizeTree(parseAriaSnapshot(raw['shell-alerts'])),
    main: normalizeTree(contents(raw.main)),
    dialogs: normalizeTree(parseAriaSnapshot(raw.dialogs)),
  }
  return { trees, raw, styles: await collectStyles(page, driver.styleRegions) }
}
