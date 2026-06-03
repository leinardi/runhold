import { defineConfig } from 'vite'
import type { Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import { readFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'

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
  plugins: [vue(), tailwindcss(), demoDataPlugin()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: 'dist',
  },
})
