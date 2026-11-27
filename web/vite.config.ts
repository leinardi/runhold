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
import type { Plugin } from 'vite'
import type { WarningHandlerWithDefault } from 'rollup'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import VueI18nPlugin from '@intlify/unplugin-vue-i18n/vite'
import { readFileSync, writeFileSync } from 'node:fs'
import { availableParallelism } from 'node:os'
import { resolve } from 'node:path'
import { fileURLToPath, URL } from 'node:url'

// Vitest defaults to one worker per CPU minus one, which leaves a 2-vCPU CI runner running the
// whole suite in a single worker. The test bodies themselves only add up to ~12s of the run, so
// the cost is nearly all per-file worker and jsdom setup, and a second worker halves it. The floor
// only ever applies below three CPUs; a developer machine keeps the default it had.
const testWorkers = Math.max(2, availableParallelism() - 1)

const ignoredRollupWarnings = [
  {
    code: 'INVALID_ANNOTATION',
    idIncludes: 'node_modules/@vueuse/core/',
    messageIncludes: 'contains an annotation that Rollup cannot interpret',
  },
]

const onRollupWarning: WarningHandlerWithDefault = (warning, defaultHandler) => {
  const warningId = warning.id ?? ''
  const shouldIgnore = ignoredRollupWarnings.some(
    ({ code, idIncludes, messageIncludes }) =>
      warning.code === code && warningId.includes(idIncludes) && warning.message.includes(messageIncludes),
  )

  if (shouldIgnore) return

  defaultHandler(warning)
}

// Provides `virtual:demo-data` — raw content of data.js in demo builds and tests,
// empty string otherwise. Avoids path-resolution issues with ?raw outside root.
function demoDataPlugin(): Plugin {
  const VIRTUAL_ID = 'virtual:demo-data'
  const RESOLVED_ID = '\0' + VIRTUAL_ID
  return {
    name: 'demo-data',
    resolveId(id) {
      if (id === VIRTUAL_ID) return RESOLVED_ID
    },
    load(id) {
      if (id !== RESOLVED_ID) return
      if (process.env.VITE_DEMO || process.env.VITEST) {
        const dataPath = fileURLToPath(new URL('../docs/design_system/ui_kits/console/data.js', import.meta.url))
        this.addWatchFile(dataPath)
        return `export default ${JSON.stringify(readFileSync(dataPath, 'utf8'))}`
      }
      return 'export default ""'
    },
  }
}

// Recreates the tracked `.gitkeep` that `emptyOutDir` wipes on every build. The controller embeds
// `web/dist` with `include_dir!`, which fails to compile when dist/ is missing, so a clean checkout
// (the Rust jobs build without the frontend) depends on the placeholder staying committed.
function keepOutDirPlugin(): Plugin {
  let outDir = ''
  return {
    name: 'keep-out-dir',
    apply: 'build',
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir)
    },
    closeBundle() {
      writeFileSync(resolve(outDir, '.gitkeep'), '')
    },
  }
}

export default defineConfig({
  plugins: [
    vue(),
    tailwindcss(),
    demoDataPlugin(),
    keepOutDirPlugin(),
    VueI18nPlugin({
      include: [fileURLToPath(new URL('./src/i18n/locales/', import.meta.url)) + '*/*.json'],
      strictMessage: false,
    }),
  ],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: 'dist',
    rollupOptions: {
      onwarn: onRollupWarning,
    },
  },
  test: {
    // The parity harness's own unit tests run with it (vitest.parity.config.ts), not on every
    // web change.
    exclude: [...configDefaults.exclude, 'e2e/**', 'parity/**'],
    environment: 'jsdom',
    globals: true,
    maxWorkers: testWorkers,
    coverage: {
      provider: 'v8',
      reporter: ['text', 'json-summary'],
    },
  },
})
