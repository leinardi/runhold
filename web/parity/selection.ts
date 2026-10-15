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

// What one run must compare. Every consumer (the config's projects, the spec's tests, the reporter's
// coverage check and the baseline merge) reads the selection from here, so the set a run was asked to
// cover and the set it is judged against cannot drift apart.

import { SCENARIOS, type Scenario } from './scenarios.ts'

export type Theme = 'light' | 'dark'
export type Density = 'comfortable' | 'compact'

export const VIEWPORTS = {
  desktop: { width: 1440, height: 900 },
  narrow: { width: 1024, height: 768 },
} as const
export type ViewportName = keyof typeof VIEWPORTS

export interface ParityProject {
  name: string
  theme: Theme
  density: Density
  viewport: ViewportName
}

const THEMES: readonly Theme[] = ['light', 'dark']
const DENSITIES: readonly Density[] = ['comfortable', 'compact']
const VIEWPORT_NAMES = Object.keys(VIEWPORTS) as ViewportName[]

export const ALL_PROJECTS: readonly ParityProject[] = THEMES.flatMap((theme) =>
  DENSITIES.flatMap((density) =>
    VIEWPORT_NAMES.map((viewport) => ({ name: `${theme}-${density}-${viewport}`, theme, density, viewport })),
  ),
)

export const DEFAULT_PROJECT = 'light-comfortable-desktop'

export type Matrix = 'default' | 'full'
export type BaselineMode = 'check' | 'update' | 'accept'

export interface Selection {
  matrix: Matrix
  scenarioFilter: string | null
  mode: BaselineMode
  reason: string
  projects: ParityProject[]
  scenarios: Scenario[]
}

export interface Pair {
  project: string
  scenario: string
}

export function pairKey(pair: Pair): string {
  return `${pair.project}\u0000${pair.scenario}`
}

function parseMatrix(raw: string | undefined): Matrix {
  const value = raw === undefined || raw === '' ? 'default' : raw
  if (value !== 'default' && value !== 'full') {
    throw new Error(`PARITY_MATRIX=${value}: expected "default" or "full"`)
  }
  return value
}

function parseMode(raw: string | undefined): BaselineMode {
  const value = raw === undefined || raw === '' ? 'check' : raw
  if (value !== 'check' && value !== 'update' && value !== 'accept') {
    throw new Error(`PARITY_BASELINE=${value}: expected "check", "update" or "accept"`)
  }
  return value
}

// A server port from the environment: PARITY_DEMO_PORT or PARITY_PROTO_PORT, which make passes so two
// projects can run the harness side by side. Unset or empty falls back to this project's own port.
export function portFromEnv(env: NodeJS.ProcessEnv, name: string, fallback: number): number {
  const value = env[name]
  if (value === undefined || value === '') return fallback
  const port = Number(value)
  if (!/^\d+$/.test(value) || port < 1 || port > 65_535) {
    throw new Error(`${name}=${value}: expected a port number`)
  }
  return port
}

// A filter item is an exact scenario id or "prefix/*". An item that selects nothing is an error:
// a typo must not turn into a run that covers nothing and passes.
export function filterScenarios(all: readonly Scenario[], filter: string | null): Scenario[] {
  if (filter === null) return [...all]
  const items = filter.split(',').map((item) => item.trim()).filter((item) => item !== '')
  if (items.length === 0) throw new Error('PARITY_SCENARIOS is set but names no scenario')
  const chosen = new Set<string>()
  for (const item of items) {
    const matches = item.endsWith('/*')
      ? all.filter((s) => s.id.startsWith(item.slice(0, -1)))
      : all.filter((s) => s.id === item)
    if (matches.length === 0) throw new Error(`PARITY_SCENARIOS: "${item}" matches no scenario`)
    for (const s of matches) chosen.add(s.id)
  }
  return all.filter((s) => chosen.has(s.id))
}

export function selectionFromEnv(env: NodeJS.ProcessEnv, scenarios: readonly Scenario[] = SCENARIOS): Selection {
  const matrix = parseMatrix(env['PARITY_MATRIX'])
  const mode = parseMode(env['PARITY_BASELINE'])
  // One baseline field: tabs and newlines would split the line.
  const reason = (env['PARITY_REASON'] ?? '').replace(/\s+/g, ' ').trim()
  if (mode === 'accept' && reason === '') {
    throw new Error('PARITY_BASELINE=accept needs PARITY_REASON: say why these differences are accepted')
  }
  const rawFilter = env['PARITY_SCENARIOS']
  const scenarioFilter = rawFilter === undefined || rawFilter.trim() === '' ? null : rawFilter
  return {
    matrix,
    scenarioFilter,
    mode,
    reason,
    projects: matrix === 'full' ? [...ALL_PROJECTS] : ALL_PROJECTS.filter((p) => p.name === DEFAULT_PROJECT),
    scenarios: filterScenarios(scenarios, scenarioFilter),
  }
}

export function expectedPairs(selection: Selection): Pair[] {
  return selection.projects.flatMap((project) =>
    selection.scenarios.map((scenario) => ({ project: project.name, scenario: scenario.id })),
  )
}

// Playwright's own filters would shrink a run without the selection knowing, and the ratchet would
// then judge the run against pairs it never ran. Only flags that change how tests run, never which
// ones, are let through; the selection is made with PARITY_MATRIX and PARITY_SCENARIOS instead.
const ALLOWED_FLAGS = new Set(['--headed', '--debug', '--quiet'])
const ALLOWED_VALUE_FLAGS = new Set(['--workers', '-j', '--trace', '--config', '-c'])

export function assertNoPlaywrightFilters(argv: readonly string[]): void {
  const testIndex = argv.indexOf('test')
  if (testIndex === -1) return
  const args = argv.slice(testIndex + 1)
  for (let i = 0; i < args.length; i++) {
    const arg = args[i] ?? ''
    const flag = arg.split('=')[0] ?? ''
    if (ALLOWED_FLAGS.has(arg)) continue
    if (ALLOWED_VALUE_FLAGS.has(flag)) {
      if (!arg.includes('=')) i++
      continue
    }
    throw new Error(
      `playwright test ${arg}: the parity harness selects what runs itself. ` +
        'Use PARITY_SCENARIOS (make demo-parity SCENARIO=...) and PARITY_MATRIX (MATRIX=full) instead.',
    )
  }
}
