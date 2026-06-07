import pluginVue from 'eslint-plugin-vue'
import vueTsConfig from '@vue/eslint-config-typescript'
import vueI18n from '@intlify/eslint-plugin-vue-i18n'

export default [
  {
    ignores: ['dist/', 'node_modules/', 'src/api/types.gen.ts', 'src/components/ui/'],
  },
  ...pluginVue.configs['flat/recommended'],
  ...vueTsConfig(),
  ...vueI18n.configs['flat/recommended'],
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
        ignorePattern: '^[·—…/:?#]$',
      }],
      '@intlify/vue-i18n/no-missing-keys': 'error',
      '@intlify/vue-i18n/no-unused-keys': ['warn', {
        src: './src',
        extensions: ['.ts', '.vue'],
      }],
    },
  },
]
