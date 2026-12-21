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
import { toast } from 'vue-sonner'
import { CATALOGS, detectLocale, i18n, resolveLocale, type Locale } from '@/i18n'
import { languageName } from '@/lib/languageName'

// Choosing the console's language, at startup and from Settings. Every language but English is a
// download that can fail or stall, and neither may cost the operator the console: it opens, or
// stays, in the language it can show, and offers to try again.

export const LOCALE_STORAGE_KEY = 'runhold.locale'
/** The language a Reload was asked for, read once by the page that loads next. */
const RELOAD_KEY = 'runhold.localeReload'
const LOAD_LIMIT_MS = 3000

interface Choice {
  locale: Locale
  /** Whether the operator chose it. A language taken from the browser is never stored. */
  chosen: boolean
}

// ── Catalogs ─────────────────────────────────────────────────────────────────

const pending = new Map<Locale, Promise<void>>()
const catalogErrors = new WeakSet<object>()

/** Whether a catalog is being downloaded, one that outlived its limit included. */
export function catalogsPending(): boolean {
  return pending.size > 0
}

/** Whether an error is a catalog that failed to load, which this module answers for itself. */
export function isCatalogError(error: unknown): boolean {
  return typeof error === 'object' && error !== null && catalogErrors.has(error)
}

// An import cannot be cancelled, so a second request for a catalog still on its way joins the first.
function loadCatalog(locale: Locale): Promise<void> {
  if (locale === 'en' || i18n.global.availableLocales.includes(locale)) return Promise.resolve()
  const underway = pending.get(locale)
  if (underway) return underway

  const load = CATALOGS[locale]().then(({ default: messages }) => {
    i18n.global.setLocaleMessage(locale, messages)
  }, (error: unknown) => {
    if (typeof error === 'object' && error !== null) catalogErrors.add(error)
    throw error
  }).finally(() => pending.delete(locale))
  pending.set(locale, load)

  return load
}

function withinLimit(load: Promise<void>): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new DOMException('', 'TimeoutError')), LOAD_LIMIT_MS)
    load.then(resolve, reject).finally(() => clearTimeout(timer))
  })
}

// ── Storage ──────────────────────────────────────────────────────────────────

// A browser that refuses storage still gets a console, in the language it asks for.
function read(storage: () => Storage, key: string): string | null {
  try {
    return storage().getItem(key)
  } catch {
    return null
  }
}

function keep(storage: () => Storage, key: string, value: string | null): void {
  try {
    if (value === null) storage().removeItem(key)
    else storage().setItem(key, value)
  } catch {
    // Nothing to do: the choice holds for this page.
  }
}

// ── Switching ────────────────────────────────────────────────────────────────

// Only the latest request may change anything: a catalog that arrives after its limit, or after
// another language was chosen, is kept for later and no more.
let latest = 0
// Each failure is a toast of its own: one being closed, as pressing its action does, cannot be reused.
let failureToast: string | number | undefined
// The languages that failed once on this page: trying again in place did not help, so the next offer
// is a fresh page.
const failedBefore = new Set<Locale>()

function apply({ locale, chosen }: Choice): void {
  i18n.global.locale.value = locale
  document.documentElement.lang = locale
  if (chosen) keep(() => localStorage, LOCALE_STORAGE_KEY, locale)
}

function reload({ locale, chosen }: Choice): void {
  if (chosen) keep(() => sessionStorage, RELOAD_KEY, locale)
  window.location.reload()
}

function showFailure(choice: Choice, again: boolean): void {
  // Named `t` like everywhere else in the app: the i18n tooling reads that call shape.
  const t = i18n.global.t
  failureToast = toast.error(t('toast.language.failed', { language: languageName(choice.locale) }), {
    duration: Number.POSITIVE_INFINITY,
    description: again ? t('toast.language.reloadHint') : t('toast.language.retryHint'),
    action: again
      ? { label: t('toast.language.reload'), onClick: () => reload(choice) }
      : { label: t('toast.language.retry'), onClick: () => void switchTo(choice) },
  })
}

// Loads a language and applies it, unless another was asked for meanwhile. Resolves to what to show
// when it could not be loaded.
async function attempt(choice: Choice): Promise<(() => void) | null> {
  const request = ++latest
  try {
    await withinLimit(loadCatalog(choice.locale))
  } catch {
    if (request !== latest) return null
    const again = failedBefore.has(choice.locale)
    failedBefore.add(choice.locale)
    return () => showFailure(choice, again)
  }
  if (request !== latest) return null
  failedBefore.delete(choice.locale)
  apply(choice)
  return null
}

async function switchTo(choice: Choice): Promise<void> {
  // Whatever an earlier failure still offers is about a language no longer asked for.
  if (failureToast !== undefined) toast.dismiss(failureToast)
  failureToast = undefined
  const failure = await attempt(choice)
  failure?.()
}

/** Switches to a language the operator chose, and stores it once it can be shown. */
export function setLocale(locale: Locale): Promise<void> {
  return switchTo({ locale, chosen: true })
}

function firstChoice(): Choice {
  const asked = read(() => sessionStorage, RELOAD_KEY)
  if (asked !== null) keep(() => sessionStorage, RELOAD_KEY, null)
  for (const tag of [asked, read(() => localStorage, LOCALE_STORAGE_KEY)]) {
    const locale = tag === null ? null : resolveLocale(tag)
    if (locale !== null) return { locale: locale as Locale, chosen: true }
  }
  return { locale: detectLocale(navigator.languages ?? []) as Locale, chosen: false }
}

/**
 * Settles the language before the console mounts, so it never paints a frame in another one: the one
 * a Reload was asked for, else the stored one, else the browser's. When its catalog fails or takes
 * longer than the limit the console opens in English, with the stored choice left as it is. Resolves
 * to what to call once mounted, when there is a failure to show.
 */
export async function initLocale(): Promise<(() => void) | null> {
  document.documentElement.lang = 'en'
  return attempt(firstChoice())
}
