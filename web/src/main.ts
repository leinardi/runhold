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

import { createApp } from 'vue'
import { VueQueryPlugin } from '@tanstack/vue-query'
import App from './App.vue'
import { router } from './router'
import { i18n } from './i18n'
import { initLocale } from './i18n/localeSwitch'
import { ApiError } from './api/errors'
import { onPreloadError } from './lib/chunkRecovery'
import './styles/main.css'

window.addEventListener('vite:preloadError', onPreloadError)

const app = createApp(App)
app.use(router)
app.use(VueQueryPlugin, {
  queryClientConfig: {
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        refetchOnWindowFocus: false,
        // Stated rather than inherited: the console now derives "unreachable" from failed REST
        // calls, and how many times a query retries before it reports failure is part of how long
        // that verdict takes to appear. TanStack's default is three retries with backoff.
        // A 4xx, or a sign-in the console needs, is an answer: asking again gets the same one, and
        // only delays the state the answer should produce.
        retry: (failureCount, error) => failureCount < 2
          && !(error instanceof ApiError && (error.failure === 'rejected' || error.failure === 'auth-required')),
      },
    },
  },
})
app.use(i18n)

void initLocale().then((showFailure) => {
  app.mount('#app')
  // Its toast needs the mounted page to show in.
  showFailure?.()
})
