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
import { TEXT_ATTRIBUTES } from './src/test/textAttributes.ts'

const maxLines = 400

// Files that were already over the ceiling when it was introduced. Shorten one and take it off
// the list; do not add to it: a new long file gets split instead.
const grandfatheredFiles = [
  'src/components/ContainerCard.vue',
  'src/components/DatePicker.vue',
  'src/components/NodeCard.vue',
  'src/components/RangePicker.vue',
  'src/components/ResourcePanel.vue',
  'src/components/RuntimePanel.vue',
  'src/components/TerminalSession.vue',
  'src/components/TimePicker.vue',
  'src/components/WorkloadCard.vue',
  'src/components/detail/ContainerWorkloadDetail.vue',
  'src/components/detail/InstancesSection.vue',
  'src/components/resources/ImagesTable.vue',
  'src/components/settings/SettingsAgentsSection.vue',
  'src/composables/useCommandRegistry.ts',
  'src/layouts/Sidebar.vue',
  'src/layouts/Topbar.vue',
  'src/lib/auditOutcome.ts',
  'src/pages/DashboardPage.vue',
  'src/pages/MaintenanceJobDetailPage.vue',
  'src/pages/ResourcesPage.vue',
  'src/pages/WorkloadsPage.vue',
]

// Generated, vendored, demo-only and test code. Long is not the same failing in any of them, and
// the first two are not written here at all.
const outOfScopeFiles = [
  'src/api/types.gen.ts',
  'src/components/ui/**',
  'src/demo/**',
  'src/test/**',
  'src/**/*.test.ts',
  'src/**/*.spec.ts',
]

export default [
  {
    // parity/.cache holds the canvas runtime the design-sync skill downloads (gitignored, not ours).
    ignores: ['dist/', 'node_modules/', 'src/api/types.gen.ts', 'src/components/ui/', 'parity/.cache/'],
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
          pattern: 'src/i18n/locales/*/*.json',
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
        ignorePattern: '^[·—…/:?#→]?$',
        // Bound values are the hardcoded-text test's half (src/i18n/hardcodedText.test.ts).
        attributes: { '/.+/': TEXT_ATTRIBUTES },
      }],
      '@intlify/vue-i18n/no-missing-keys': 'error',
      '@intlify/vue-i18n/no-unused-keys': ['warn', {
        src: './src',
        extensions: ['.ts', '.vue'],
        ignores: [
          // Looked up from the release status the API returns, so no literal key appears in source.
          '/^badges\\.release\\./',
          '/^resources\\.images\\.release\\./',
          // Looked up from the failure class the API returns (ImageFailureChip), and from what an
          // image's node entries differ by (ImagesTable).
          '/^resources\\.images\\.(?:failure|spread)\\./',
          '/^maintenance\\.group\\./',
          '/^maintenance\\.type\\./',
          '/^maintenance\\.outcome\\.(?:ok|warn|skip|fail|would|interrupted|notStarted|unresolved)$/',
          '/^maintenance\\.detail\\.policy\\.(?:containers|networks|images|buildCache|allImages|volumes)\\.(?:label|onGloss|offGloss)$/',
          '/^maintenance\\.detail\\.scopeNote\\./',
          '/^pickers\\.range\\.presets\\./',
          '/^resources\\.page\\.tabs\\./',
          '/^settings\\.authentication\\.modes/',
          // Looked up from the release status the API returns, like badges.release above.
          '/^workloads\\.detail\\.release\\.(?:none|schemeNotUnderstood|checkFailed|digestPinned|disabled)$/',
          '/^shell\\.commandPalette\\.(?:group|goto|action|actionReason|hint\\.imageState)\\./',
          // Looked up from an audit event's target type and trigger.
          '/^activity\\.about\\./',
        ],
      }],
      'vuejs-accessibility/label-has-for': ['warn', {
        required: { some: ['nesting', 'id'] },
      }],
    },
  },
  {
    // A date spelled in the browser's locale is the drift theming-and-i18n.md rules out: with no
    // locale, or an empty list, toLocale*String follows the browser, not the UI. Dates go through
    // formatDateAs (lib/dateFormat.ts) and the i18n datetimeFormats instead. Tests may still call
    // these to build what a browser-locale rendering would have looked like.
    files: ['src/**/*.vue', 'src/**/*.ts'],
    ignores: ['src/test/**', 'src/**/*.test.ts', 'src/**/*.spec.ts'],
    rules: {
      'no-restricted-syntax': ['error', {
        selector: 'CallExpression[callee.property.name=/^toLocale(Date|Time)?String$/][arguments.length=0]',
        message: 'Format dates through formatDateAs (lib/dateFormat.ts), in the UI locale, not the browser\'s.',
      }, {
        selector: 'CallExpression[callee.property.name=/^toLocale(Date|Time)?String$/] > ArrayExpression.arguments:first-child[elements.length=0]',
        message: 'An empty locale list is the browser\'s locale: format dates through formatDateAs (lib/dateFormat.ts).',
      }],
    },
  },
  {
    files: ['src/**/*.vue', 'src/**/*.ts'],
    ignores: [...outOfScopeFiles, ...grandfatheredFiles],
    rules: {
      'max-lines': ['error', { max: maxLines, skipBlankLines: false, skipComments: false }],
    },
  },
]
