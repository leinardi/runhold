import { createI18n } from 'vue-i18n'
import { messages as en } from '@/i18n/locales/en'
import type { MessageSchema } from '@/i18n/schema'

export function makeTestI18n() {
  return createI18n<[MessageSchema], 'en'>({
    legacy: false,
    locale: 'en',
    fallbackLocale: 'en',
    messages: { en },
  })
}
