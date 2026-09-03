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

import pluginVue from 'eslint-plugin-vue'
import vueTsConfig from '@vue/eslint-config-typescript'
import vueI18n from '@intlify/eslint-plugin-vue-i18n'
import vueA11y from 'eslint-plugin-vuejs-accessibility'

export default [
  {
    ignores: ['dist/', 'node_modules/', 'src/api/types.gen.ts', 'src/components/ui/'],
  },
  ...pluginVue.configs['flat/recommended'],
  ...vueTsConfig(),
  ...vueI18n.configs['flat/recommended'],
  ...vueA11y.configs['flat/recommended'].map((cfg: Record<string, unknown>) => {
    if (typeof cfg.rules !== 'object' || cfg.rules === null) return cfg
    const warnedRules = Object.fromEntries(
      Object.entries(cfg.rules as Record<string, unknown>).map(([key, val]) => [
        key,
        val === 'error' ? 'warn' : val,
      ]),
    )
    return { ...cfg, rules: warnedRules }
  }),
  {
    settings: {
      'vue-i18n': {
        localeDir: {
          pattern: 'src/i18n/locales/en/*.json',
          localeKey: 'path',
        },
        messageSyntaxVersion: '^11.0.0',
      },
    },
    rules: {
      'vue/multi-word-component-names': 'off',
      '@typescript-eslint/no-unused-vars': [
        'error',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_' },
      ],
      'vue/no-restricted-block': ['error', {
        element: 'i18n',
        message: 'Use the central catalog at src/i18n/locales/en/ instead of <i18n> blocks.',
      }],
      '@intlify/vue-i18n/no-dynamic-keys': 'error',
      '@intlify/vue-i18n/no-raw-text': ['error', {
        ignoreNodes: ['code', 'pre', 'kbd', 'script', 'style'],
        ignorePattern: '^[·—…/:?#→]$',
      }],
      '@intlify/vue-i18n/no-missing-keys': 'error',
      '@intlify/vue-i18n/no-unused-keys': ['warn', {
        src: './src',
        extensions: ['.ts', '.vue'],
        ignores: [
          // Looked up from the release status the API returns, so no literal key appears in source.
          '/^badges\\.release\\./',
          '/^maintenance\\.group\\./',
          '/^maintenance\\.type\\./',
          '/^maintenance\\.outcome\\.(?:ok|warn|skip|fail|would)$/',
          '/^maintenance\\.detail\\.policy\\.(?:containers|networks|images|buildCache|allImages|volumes)\\.(?:label|onGloss|offGloss)$/',
          '/^maintenance\\.detail\\.scopeNote\\./',
          '/^pickers\\.range\\.presets\\./',
          '/^resources\\.page\\.tabs\\./',
          '/^settings\\.authentication\\.modes/',
          // Looked up from the release status the API returns, like badges.release above.
          '/^workloads\\.detail\\.release\\.(?:none|schemeNotUnderstood|checkFailed|digestPinned|disabled)$/',
          '/^shell\\.commandPalette\\.(?:group|goto|action|actionReason)\\./',
        ],
      }],
      'vuejs-accessibility/label-has-for': ['warn', {
        required: { some: ['nesting', 'id'] },
      }],
    },
  },
]
