import { defineConfig } from 'vitest/config'
import type { Plugin } from 'vite'
import type { WarningHandlerWithDefault } from 'rollup'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import VueI18nPlugin from '@intlify/unplugin-vue-i18n/vite'
import { readFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'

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

// Provides `virtual:demo-data` — raw content of data.js in demo builds,
// empty string otherwise.  Avoids path-resolution issues with ?raw outside root.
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
      if (process.env.VITE_DEMO) {
        const dataPath = fileURLToPath(new URL('../docs/design_system/ui_kits/console/data.js', import.meta.url))
        return `export default ${JSON.stringify(readFileSync(dataPath, 'utf8'))}`
      }
      return 'export default ""'
    },
  }
}

export default defineConfig({
  plugins: [
    vue(),
    tailwindcss(),
    demoDataPlugin(),
    VueI18nPlugin({
      include: [fileURLToPath(new URL('./src/i18n/locales/en/', import.meta.url)) + '*.json'],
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
    environment: 'jsdom',
    globals: true,
    coverage: {
      provider: 'v8',
      reporter: ['text', 'json-summary'],
    },
  },
})
