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

// The documentation's screenshots of the console (web/screenshots/, make docs-screenshots): the demo
// build, in the light and the dark theme; and the whole console in one language, for reviewing a
// translation (make locale-screenshots). Never part of CI.

import { defineConfig } from '@playwright/test'

import { SCREENSHOTS_ORIGIN, SCREENSHOTS_PORT } from './screenshots/server.ts'

export default defineConfig({
  testDir: './screenshots',
  testMatch: '**/*.shots.ts',
  outputDir: './test-results/screenshots',
  retries: 0,
  forbidOnly: true,
  timeout: 120_000,
  expect: { timeout: 15_000 },
  reporter: [['list']],
  use: {
    baseURL: `${SCREENSHOTS_ORIGIN}/`,
    browserName: 'chromium',
    viewport: { width: 1280, height: 720 },
    // 1.5, not 2: still sharp at the homepage's sizes, and it keeps the longest pages (a workload's
    // detail) under the repository's 500 KB check-added-large-files limit.
    deviceScaleFactor: 1.5,
    locale: 'en-US',
    timezoneId: 'UTC',
    reducedMotion: 'reduce',
  },
  webServer: {
    // A production build of the demo, not the dev server, as for the parity harness: Vite's dev
    // server can reload the page when it discovers a dependency.
    command: 'npm run screenshots:serve',
    env: { SCREENSHOTS_PORT: String(SCREENSHOTS_PORT) },
    url: `${SCREENSHOTS_ORIGIN}/`,
    reuseExistingServer: false,
    timeout: 180_000,
  },
})
