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
// @vitest-environment node

// The harness compares only what scenarios.ts visits, so a page, a Resources tab or a Settings
// section added to either console is invisible to it until someone adds a scenario. This test makes
// that a failure instead of a silent gap: it reads the pages, tabs and sections both consoles
// declare, and the fixtures every scenario names, straight from their sources. Dialogs and states
// cannot be enumerated this way; the checklist in docs/engineering/demo-parity.md covers them.

import { readFileSync } from 'node:fs'

import { describe, expect, it } from 'vitest'

import { SCENARIOS } from './scenarios.ts'
import { filterScenarios } from './selection.ts'

function source(relative: string): string {
  return readFileSync(new URL(relative, import.meta.url), 'utf8')
}

// The prototype's boards in the pinned snapshot.
const KIT = '../../docs/design_system/prototype/'

// Every capture of `pattern` in `text`, which must find at least one: a refactor that moves the list
// this reads should fail here by name, not pass because it found nothing to compare.
function captures(text: string, pattern: RegExp, what: string): string[] {
  const found = [...text.matchAll(pattern)].map((m) => m[1] ?? '')
  if (found.length === 0) throw new Error(`coverage.test.ts could not read ${what}; update its pattern`)
  return found
}

// The text after `start` up to `end`, the close of the list it opens.
function block(text: string, start: RegExp, what: string, end = '\n]'): string {
  const match = start.exec(text)
  if (match === null) throw new Error(`coverage.test.ts could not find ${what}; update its pattern`)
  const from = match.index + match[0].length
  return text.slice(from, text.indexOf(end, from))
}

const sorted = (items: Iterable<string>): string[] => [...new Set(items)].sort()

function scenarioIds(prefix: string): string[] {
  return SCENARIOS.filter((s) => s.id.startsWith(prefix)).map((s) => s.id.slice(prefix.length))
}

// One row per page the two consoles share: its Vue route name, its prototype view, and the
// scenarios that compare it.
const PAGES = [
  { route: 'dashboard', kit: 'dashboard', scenarios: 'dashboard' },
  { route: 'workloads', kit: 'workloads', scenarios: 'workloads' },
  { route: 'workload-detail', kit: 'workload', scenarios: 'workload/*' },
  { route: 'containers', kit: 'containers', scenarios: 'containers' },
  { route: 'container-detail', kit: 'container', scenarios: 'container/*' },
  { route: 'nodes', kit: 'nodes', scenarios: 'nodes' },
  { route: 'node-detail', kit: 'node', scenarios: 'node/*' },
  { route: 'resources', kit: 'resources', scenarios: 'resources/*' },
  { route: 'maintenance', kit: 'maintenance', scenarios: 'maintenance' },
  { route: 'maintenance-detail', kit: 'maintjob', scenarios: 'job/*' },
  { route: 'activity', kit: 'activity', scenarios: 'activity' },
  { route: 'settings', kit: 'settings', scenarios: 'settings/*' },
]

// Vue routes with no prototype counterpart, each with the reason it has none.
const VUE_ONLY_ROUTES: Record<string, string> = {
  'not-found': 'the prototype has no URLs, so it has no page for an unknown one',
}

const vueRoutes = captures(source('../src/router/routes.ts'), /name: '([^']+)'/g, 'the Vue route names')

function kitViews(): string[] {
  return captures(source(`${KIT}Main.dc.html`), /showView[A-Za-z]+: __c\(\(\) => view === "([a-z-]+)"/g, 'the prototype views')
}

const vueSections = captures(
  block(source('../src/pages/SettingsPage.vue'), /const SECTIONS: [^=]+= \[/, 'SECTIONS in SettingsPage.vue'),
  /id: '([^']+)'/g,
  'the Vue Settings sections',
)
const vueTabs = captures(
  /export const RES_TAB_IDS = ([^\n]+)/.exec(source('../src/pages/resources/kinds.ts'))?.[1] ?? '',
  /'([^']+)'/g,
  'RES_TAB_IDS in pages/resources/kinds.ts',
)

describe('pages', () => {
  it('gives every Vue route a row, or a reason it has no prototype counterpart', () => {
    const known = new Set([...PAGES.map((p) => p.route), ...Object.keys(VUE_ONLY_ROUTES)])
    expect(
      vueRoutes.filter((route) => !known.has(route)),
      'new Vue route: add a scenario to scenarios.ts and a PAGES row here, or a VUE_ONLY_ROUTES reason',
    ).toEqual([])
  })

  it('gives every prototype view a row', () => {
    const known = new Set(PAGES.map((p) => p.kit))
    expect(
      sorted(kitViews()).filter((view) => !known.has(view)),
      'new prototype view: add a scenario to scenarios.ts and a PAGES row here',
    ).toEqual([])
  })

  it('names no route that is gone', () => {
    const routes = new Set(vueRoutes)
    expect(PAGES.filter((p) => !routes.has(p.route)).map((p) => p.route)).toEqual([])
    expect(Object.keys(VUE_ONLY_ROUTES).filter((route) => !routes.has(route))).toEqual([])
  })

  it('names no prototype view that is gone', () => {
    const views = new Set(kitViews())
    expect(PAGES.filter((p) => !views.has(p.kit)).map((p) => p.kit)).toEqual([])
  })

  it.each(PAGES)('compares $route in at least one scenario', ({ scenarios }) => {
    expect(() => filterScenarios(SCENARIOS, scenarios)).not.toThrow()
  })
})

describe('sections and tabs', () => {
  it('has a scenario for every Settings section', () => {
    expect(sorted(scenarioIds('settings/')), 'SETTINGS_SECTIONS in scenarios.ts is out of date').toEqual(sorted(vueSections))
  })

  it('lists the same Settings sections in both consoles', () => {
    const kit = captures(
      block(source(`${KIT}Settings.dc.html`), /const SETTINGS_SECTIONS = \[/, 'SETTINGS_SECTIONS in Settings.dc.html', '}];'),
      /id: "([^"]+)"/g,
      'the prototype Settings sections',
    )
    expect(sorted(vueSections), 'the consoles list different Settings sections').toEqual(sorted(kit))
  })

  it('has a scenario for every Resources tab', () => {
    expect(sorted(scenarioIds('resources/')), 'RESOURCE_TABS in scenarios.ts is out of date').toEqual(sorted(vueTabs))
  })

  it('lists the same Resources tabs in both consoles', () => {
    const kit = captures(
      block(source(`${KIT}Resources.dc.html`), /const RES_TABS = \[/, 'RES_TABS in Resources.dc.html', '}];'),
      /id: "([^"]+)"/g,
      'the prototype Resources tabs',
    )
    expect(sorted(vueTabs), 'the consoles list different Resources tabs').toEqual(sorted(kit))
  })
})

// The demo choices drivers.ts sends the prototype, which must be options of its Main board's props
// (Main.dc.html data-props): the runtime takes any value, so a renamed option would only show as a
// page in the wrong state.
const KIT_PROPS_USED: Record<string, string[]> = { controller: ['unreachable'] }

describe('prototype props', () => {
  const props = JSON.parse(
    /data-props='([^']+)'/.exec(source(`${KIT}Main.dc.html`))?.[1] ?? '{}',
  ) as Record<string, { options?: string[] }>

  it.each(Object.entries(KIT_PROPS_USED))('offers every %s value the driver sends', (prop, values) => {
    expect(props[prop]?.options ?? [], `Main.dc.html has no ${prop} prop with these options`).toEqual(expect.arrayContaining(values))
  })
})

interface Fixture {
  id: string
  name?: string
}

interface Dataset {
  workloads: Fixture[]
  nodes: Fixture[]
  containers: Fixture[]
  maintenance: Fixture[]
}

// data.js is a browser script assigning window.DL; evaluated the same way src/demo/dataset.ts does.
const DL = new Function(source('../src/demo/data.js').replace('window.DL =', 'return '))() as Dataset

describe('fixtures', () => {
  // The name a step looks a fixture up by, and the data.js records it is looked up in.
  const lookups = {
    openWorkload: (step: string) => DL.workloads.some((w) => w.id === step),
    openNode: (step: string) => DL.nodes.some((n) => n.id === step),
    openContainer: (step: string) => DL.containers.some((c) => c.name === step),
    openJob: (step: string) => DL.maintenance.some((j) => j.id === step),
  }

  it('names only fixtures data.js still has', () => {
    const missing: string[] = []
    for (const scenario of SCENARIOS) {
      for (const step of scenario.steps) {
        for (const [kind, exists] of Object.entries(lookups)) {
          const name = (step as Record<string, unknown>)[kind]
          if (typeof name === 'string' && !exists(name)) missing.push(`${scenario.id}: ${kind} ${name}`)
        }
      }
    }
    expect(missing, 'a scenario names a fixture data.js no longer has').toEqual([])
  })
})
