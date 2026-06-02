import { createI18n } from 'vue-i18n'
import { messages as en } from './en'

export const i18n = createI18n({
  legacy: false,
  locale: 'en',
  messages: { en },
})
