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

import { configDefaults, defineConfig } from 'vitest/config'
import viteConfig from './vite.config'

// The parity harness's unit tests, kept off the default run (vite.config.ts excludes parity/**)
// and run by `npm run test:parity`, which `npm run parity` and so make demo-parity run first. The
// test block is replaced rather than merged: mergeConfig concatenates arrays, and the default
// run's exclude would win.
export default defineConfig({
  ...viteConfig,
  test: {
    ...viteConfig.test,
    include: ['parity/**/*.test.ts'],
    exclude: configDefaults.exclude,
  },
})
