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

import { getCurrentScope, onScopeDispose, ref, toValue, watchEffect, type MaybeRefOrGetter } from 'vue'
import type { Router } from 'vue-router'
import { i18n } from '@/i18n'

// The browser tab's title (navigation.md): "<Page> — Runhold", and on a detail page
// "<object> · <Page> — Runhold", so a row of tabs reads as the objects they hold rather than a row
// of identical route names.

/** The message keys a route may name as its page title: the sidebar's own labels and Not found. */
type PageTitleKey =
  | 'shell.sidebar.nav.dashboard'
  | 'shell.sidebar.nav.workloads'
  | 'shell.sidebar.nav.containers'
  | 'shell.sidebar.nav.nodes'
  | 'shell.sidebar.nav.resources'
  | 'shell.sidebar.nav.maintenance'
  | 'shell.sidebar.nav.activity'
  | 'shell.sidebar.nav.settings'
  | 'shell.notFound.heading'

declare module 'vue-router' {
  interface RouteMeta {
    titleKey?: PageTitleKey
  }
}

const APP_NAME = 'Runhold'

/** The title for a page, and for the object a detail page shows once its name is known. */
export function buildTitle(pageTitle: string | null, objectName?: string | null): string {
  const { t } = i18n.global
  if (!pageTitle) return APP_NAME
  if (objectName) return t('shell.title.object', { object: objectName, page: pageTitle, app: APP_NAME })

  return t('shell.title.page', { page: pageTitle, app: APP_NAME })
}

const pageKey = ref<PageTitleKey | null>(null)
const objectName = ref<string | null>(null)
let objectOwner: symbol | null = null

/**
 * Keeps document.title in step with the route and the object a detail page names. Read reactively,
 * so a detail page's name arriving after its route, or a locale change, retitles the tab.
 */
export function installDocumentTitle(router: Router): void {
  router.afterEach((to) => {
    pageKey.value = to.meta.titleKey ?? null
  })

  watchEffect(() => {
    // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -- keys are the literal union PageTitleKey
    const page = pageKey.value ? i18n.global.t(pageKey.value) : null
    document.title = buildTitle(page, objectName.value)
  })
}

/**
 * A detail page's object name, for its tab title. Null or undefined while it loads or when the
 * object is gone, which leaves the page's own title. Released with the page.
 */
export function useDocumentTitle(name: MaybeRefOrGetter<string | null | undefined>): void {
  // Released only if still this page's: under a route transition the next page can name its object
  // before this one finishes leaving.
  const token = Symbol('documentTitle')
  watchEffect(() => {
    objectOwner = token
    objectName.value = toValue(name) || null
  })

  if (getCurrentScope()) {
    onScopeDispose(() => {
      if (objectOwner === token) objectName.value = null
    })
  }
}

/** Test-only: the title state is module-wide and outlives a test. */
export function __resetDocumentTitle(): void {
  pageKey.value = null
  objectName.value = null
  objectOwner = null
}
