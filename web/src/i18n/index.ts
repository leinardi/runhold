import { createI18n } from 'vue-i18n'
import { messages as en } from './locales/en'
import type { MessageSchema } from './schema'

export const i18n = createI18n<[MessageSchema], 'en'>({
  legacy: false,
  locale: 'en',
  fallbackLocale: 'en',
  messages: { en },
  missingWarn: import.meta.env.DEV,
  fallbackWarn: import.meta.env.DEV,
})
