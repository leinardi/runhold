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

// The demo parity harness (web/parity/): the console prototype and the Vue demo, driven through the
// same scenarios and compared; docs/engineering/demo-parity.md. It refuses to run while the prototype
// is archived, before any server, build or worker starts.

import { defineConfig } from '@playwright/test'

import { ARCHIVED_MESSAGE, PROTOTYPE_ARCHIVED } from './parity/archive.ts'
import { PROTO_ORIGIN, PROTO_PORT, VUE_ORIGIN, VUE_PORT } from './parity/drivers.ts'
import { assertNoPlaywrightFilters, selectionFromEnv, type ParityProject } from './parity/selection.ts'

if (PROTOTYPE_ARCHIVED) throw new Error(ARCHIVED_MESSAGE)

assertNoPlaywrightFilters(process.argv)
const selection = selectionFromEnv(process.env)

export default defineConfig<{ project: ParityProject }>({
  testDir: './parity',
  testMatch: '**/*.parity.ts',
  outputDir: './test-results/parity',
  globalSetup: './parity/globalSetup.ts',
  // A scenario that only passes on a second try is a harness bug to fix, not a result.
  retries: 0,
  fullyParallel: true,
  timeout: 120_000,
  expect: { timeout: 10_000 },
  reporter: [['list'], ['html', { open: 'never', outputFolder: './playwright-report' }], ['./parity/reporter.ts']],
  use: {
    actionTimeout: 10_000,
    navigationTimeout: 30_000,
  },
  projects: selection.projects.map((project) => ({ name: project.name, use: { project } })),
  // The same two servers make demo-parity-servers starts for interactive triage; their ports are
  // PROTO_PORT and VUE_PORT in parity/drivers.ts.
  webServer: [
    {
      // A production build of the demo, not the dev server: Vite's dev server can reload the page
      // when it discovers a dependency, which would change a page between two reads.
      command: 'npm run parity:serve:demo',
      env: { PARITY_DEMO_PORT: String(VUE_PORT) },
      url: `${VUE_ORIGIN}/`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      // Rooted at docs/design_system because the prototype reaches ../../colors_and_type.css.
      command: 'npm run parity:serve:prototype',
      env: { PARITY_PROTO_PORT: String(PROTO_PORT) },
      url: `${PROTO_ORIGIN}/ui_kits/console/index.html`,
      reuseExistingServer: false,
    },
  ],
})
