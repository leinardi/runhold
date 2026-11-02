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

import {
  computed,
  getCurrentInstance,
  getCurrentScope,
  onScopeDispose,
  shallowRef,
  toValue,
  watch,
  type MaybeRefOrGetter,
  type Ref,
  type ShallowRef,
} from 'vue'
import {
  dispatchTarget,
  openOverlays,
  type OwnerRef,
  type ShortcutSurface,
  type StackEntry,
} from '@/lib/shortcutDispatch'

// The contextual half of docs/features/ui/keyboard-shortcuts.md. The global keys (the `g` chord,
// `\`, Ctrl/Cmd+K) mean the same thing everywhere and live in useKeyboardNav; these depend on what
// the operator is looking at, and only the surface showing it knows that. So a page registers what
// it can do, the keyboard map dispatches, and the `?` overlay lists exactly what is registered —
// one source, rather than a keymap and an overlay that drift apart.

export type ShortcutActionKey = 'L' | 'T' | 'I' | 'R' | 'D' | 'X'

export const SHORTCUT_ACTION_KEYS: readonly ShortcutActionKey[] = ['L', 'T', 'I', 'R', 'D', 'X']

// The one letter with no entry in web/src/actions/actionDefs.ts: the digest refresh is a
// detail-page affordance with its own preflight, not a row action, so it binds without a catalog
// def while every other letter must be offered by one.
const CATALOG_EXEMPT_ACTION_ID = 'refresh-digest'

// Which action in web/src/actions/actionDefs.ts each letter triggers. The bindings are named by
// catalog id rather than restated as labels and icons, so a row's `L` and its action-bar Logs
// button can never come to mean different things.
//
// registerActions reads this map against the catalog defs the surface passes and drops any letter
// the catalog does not describe for it, so a binding cannot drift from the action bar it mirrors;
// useShortcutContext.test.ts asserts every id here still exists in the catalog.
export const SHORTCUT_ACTION_IDS: Record<ShortcutActionKey, string> = {
  L: 'logs',
  T: 'terminal',
  I: 'inspect',
  R: 'restart',
  D: CATALOG_EXEMPT_ACTION_ID,
  X: 'remove',
}

// The entity the registered actions act on — used by the overlay to say whose actions these are.
export type ShortcutEntityType = 'workload' | 'container' | 'node' | 'resource'

// What the `?` overlay says Enter does: a closed set, so each is looked up by a literal i18n key.
export type ShortcutOpenLabel = 'open' | 'expand'

interface ShortcutListNav {
  // Row ids in display order. A getter (or ref) rather than a snapshot: a filtered or refetched
  // list changes under the operator, and j/k must move through what is on screen now.
  rows: MaybeRefOrGetter<readonly string[]>
  // The row the operator is on, owned by the page so its own focus ring and roving tabindex read
  // from the same value the keyboard moves.
  focusedId: Ref<string | null>
  // What Enter does with the focused row. Optional, and allowed to decline by returning false: a
  // resource table's rows have no detail view to open, and which rows open anything can depend on
  // which tab is showing. A surface with nothing to open must leave Enter alone rather than consume
  // it and do nothing.
  open?: (id: string) => boolean | void
  // How the overlay describes Enter. Omitted, it reads "Open the focused row", which is also right
  // for a card list that leaves Enter to the card itself. Null lists no Enter row at all: a surface
  // whose Enter does nothing must not be documented as opening something. A getter, because which
  // it is can depend on which tab is showing.
  openLabel?: MaybeRefOrGetter<ShortcutOpenLabel | null>
}

interface ShortcutActionsContext {
  entityType: ShortcutEntityType
  // The catalog entries this surface offers — workloadActions, containerActions, nodeActions from
  // web/src/actions/actionDefs.ts. Required, and checked: a letter is bound only when the catalog
  // describes its action for this surface, so a letter cannot be quietly wired to something the
  // catalog has never heard of.
  defs: readonly { id: string }[]
  // Only the keys the surface can actually perform right now. An action that is blocked (agent
  // offline, viewer role, container not running) must be left out rather than registered and
  // silently ignored: the overlay lists what is registered, and offering a key that does nothing is
  // worse than not offering it. A list row is the one exception (useRowShortcuts): its letters stay
  // bound and answer a blocked press with the reason, since the row they act on moves with j/k.
  //
  // This object is read as given, not observed: when availability changes, release the registration
  // and register again. Mutating it in place leaves both the overlay and the dispatch describing the
  // availability that held at registration time.
  actions: Partial<Record<ShortcutActionKey, () => void>>
}

// Where a registration lives in the DOM, which is what decides whether it currently owns the
// keyboard — see isEligible.
//
// Taken from the registering component when it is not given, which is right for a page: its root
// element is where it renders. It is NOT right for anything that renders through a portal — every
// dialog and drawer here does (DialogPortal, Teleport) — because a component's own vnode element is
// its mount site in the page, not the portalled content the operator is looking at. A dialog that
// leaves this to the default is judged to be outside itself and its keys do nothing.
//
// So: a portalled surface must pass `owner`, a getter for a template ref placed inside the portalled
// content. The same applies to a registration made outside a component instance (a watcher, a
// test): with nothing to locate it, it can only be treated as page-level.
//
// `surface: 'panel'` puts the registration ahead of the page's for as long as its owner is in the
// document, whatever the page registers afterwards — see dispatchTarget.
interface RegisterOptions {
  owner?: OwnerRef
  surface?: ShortcutSurface
}

type Unregister = () => void

interface ShortcutContextSummary {
  hasListNav: boolean
  hasFullScreen: boolean
  hasSearch: boolean
  entityType: ShortcutEntityType | null
  actionKeys: readonly ShortcutActionKey[]
  openLabel: ShortcutOpenLabel | null
}

// Registrations are stacks, most recent last. A drawer opened over a list registers its own actions
// and takes the letters for as long as it is open; closing it pops the entry and the list underneath
// is in charge again.
//
// shallowRef, not ref: a registration holds the page's own refs (focusedId, a rows getter) and deep
// reactivity would both unwrap them out of their declared types and re-run every reader on every row
// change.
const listNavStack = shallowRef<StackEntry<ShortcutListNav>[]>([])
const actionsStack = shallowRef<StackEntry<ShortcutActionsContext>[]>([])
const fullScreenStack = shallowRef<StackEntry<() => void>[]>([])
const searchStack = shallowRef<StackEntry<() => HTMLElement | null>[]>([])

// The registering component's own element, resolved lazily: at setup() time the component is not in
// the document yet, and what matters is where it sits when a key is pressed. A fragment root reports
// an anchor node rather than an element, so its parent stands in — it is in the same subtree, which
// is all the containment test needs.
function instanceOwner(): OwnerRef | null {
  const instance = getCurrentInstance()
  if (!instance) return null

  return () => {
    const node = instance.vnode.el as Node | null
    if (!node) return null

    return node instanceof Element ? node : node.parentElement
  }
}

function push<T>(
  stack: ShallowRef<StackEntry<T>[]>,
  value: T,
  opts: RegisterOptions | undefined,
  autoRelease = true,
): Unregister {
  const entry: StackEntry<T> = { value, owner: opts?.owner ?? instanceOwner(), surface: opts?.surface }
  stack.value = [...stack.value, entry]

  let released = false
  const release: Unregister = () => {
    if (released) return
    released = true
    stack.value = stack.value.filter((candidate) => candidate !== entry)
  }

  // Auto-released with the registering component, so a page that navigates away cannot leave the
  // keyboard pointed at rows that are gone. bindActions opts out and disposes once for the whole
  // binding instead, since it re-registers on every availability change and would otherwise add a
  // dispose callback per change for the life of the component.
  if (autoRelease && getCurrentScope()) onScopeDispose(release)

  return release
}

function isDialogOpen(): boolean {
  return openOverlays().length > 0
}

// What the `?` overlay renders: exactly what a keypress would reach right now.
//
// A function, not a computed: it reads the DOM to decide which registration is in charge, and
// nothing in the reactive graph changes when a dialog opens — a cached computed would answer for
// whatever was on screen when its dependencies last moved.
//
// It must be sampled *before* the overlay itself opens, which is what ShortcutOverlay does. Sampled
// after, it would answer about the overlay — a dialog that registers nothing — and list nothing at
// all. Sampled before, with a drawer or a confirmation already up, it correctly lists only what that
// surface offers, because that is all that would fire.
function activeContext(): ShortcutContextSummary {
  const actions = dispatchTarget(actionsStack.value)
  const nav = dispatchTarget(listNavStack.value)

  return {
    hasListNav: nav !== null,
    openLabel: nav ? (nav.openLabel === undefined ? 'open' : toValue(nav.openLabel)) : null,
    hasFullScreen: dispatchTarget(fullScreenStack.value) !== null,
    // The getter is called, not merely counted: a page whose search field is not currently rendered
    // has a registration but no input, and `/` there falls through to the command palette. Saying
    // "Focus search" would describe a field that is not on screen.
    hasSearch: (dispatchTarget(searchStack.value)?.() ?? null) !== null,
    entityType: actions?.entityType ?? null,
    actionKeys: SHORTCUT_ACTION_KEYS.filter((key) => actions?.actions[key] !== undefined),
  }
}

// Drops any letter whose catalog action this surface does not offer. This is the binding path that
// makes SHORTCUT_ACTION_IDS more than a comment: rename an id in actionDefs.ts and the letter stops
// binding here, rather than staying wired to a handler the catalog no longer describes.
//
// A drop is announced in dev, because the mistake it guards against — a surface passing a handler
// for a letter its own catalog does not cover — otherwise reaches the operator as a documented key
// that does nothing at all.
function catalogBackedActions(ctx: ShortcutActionsContext): ShortcutActionsContext['actions'] {
  const offered = new Set(ctx.defs.map((def) => def.id))
  const bound: ShortcutActionsContext['actions'] = {}

  for (const key of SHORTCUT_ACTION_KEYS) {
    const run = ctx.actions[key]
    if (!run) continue

    const id = SHORTCUT_ACTION_IDS[key]
    if (id !== CATALOG_EXEMPT_ACTION_ID && !offered.has(id)) {
      if (import.meta.env.DEV) {
        console.warn(
          `[shortcuts] ${key} was not bound for ${ctx.entityType}: `
          + `the action catalog it was given does not offer '${id}'.`,
        )
      }

      continue
    }

    bound[key] = run
  }

  return bound
}

function moveFocus(step: 1 | -1): boolean {
  const nav = dispatchTarget(listNavStack.value)
  if (!nav) return false

  const rows = toValue(nav.rows)
  if (rows.length === 0) return false

  const current = rows.indexOf(nav.focusedId.value ?? '')
  if (current === -1) {
    // Nothing focused yet: j starts at the top and k at the bottom, so a single keypress always
    // lands somewhere rather than doing nothing on a fresh list.
    nav.focusedId.value = step === 1 ? rows[0] : rows[rows.length - 1]

    return true
  }

  // Clamped, not wrapped: an operator holding j to reach the end of a long list should stop there,
  // not silently reappear at the top having lost their place.
  const next = Math.min(Math.max(current + step, 0), rows.length - 1)
  nav.focusedId.value = rows[next]

  return true
}

function openFocused(): boolean {
  const nav = dispatchTarget(listNavStack.value)
  if (!nav?.open || !nav.focusedId.value) return false

  return nav.open(nav.focusedId.value) !== false
}

function clearFocus(): boolean {
  const nav = dispatchTarget(listNavStack.value)
  if (!nav || nav.focusedId.value === null) return false

  nav.focusedId.value = null

  return true
}

function runAction(key: ShortcutActionKey): boolean {
  const run = dispatchTarget(actionsStack.value)?.actions[key]
  if (!run) return false

  run()

  return true
}

function toggleFullScreen(): boolean {
  const toggle = dispatchTarget(fullScreenStack.value)
  if (!toggle) return false

  toggle()

  return true
}

function focusSearch(): boolean {
  const element = dispatchTarget(searchStack.value)?.() ?? null
  if (!element) return false

  element.focus()

  return true
}

export function useShortcutContext() {
  return {
    activeContext,

    /** Registers the rows j/k move through and what Enter opens. */
    registerListNav: (nav: ShortcutListNav, opts?: RegisterOptions): Unregister =>
      push(listNavStack, nav, opts),
    /** Registers the letter actions for the entity currently in focus. */
    registerActions: (ctx: ShortcutActionsContext, opts?: RegisterOptions): Unregister =>
      push(actionsStack, { ...ctx, actions: catalogBackedActions(ctx) }, opts),
    /**
     * registerActions kept in step with availability. The registered actions object is read as
     * given, never observed, so a surface whose gating changes — an agent goes offline, a container
     * stops, a refresh starts — must replace its registration rather than mutate it. This does that:
     * whatever reactive state getContext reads is tracked, and each change releases the previous
     * registration and pushes a fresh one.
     */
    bindActions: (getContext: () => ShortcutActionsContext, opts?: RegisterOptions): void => {
      // Resolved here, in setup, where the component instance still exists — inside the effect it
      // would not, and every binding would look like it belongs to no surface at all.
      const resolved: RegisterOptions = { owner: opts?.owner ?? instanceOwner() ?? undefined, surface: opts?.surface }

      // The context is tracked through a computed and applied from a watch callback, which is not
      // tracked. Registering inside the tracked effect itself would read and write the same stack,
      // and an effect that mutates its own dependency re-triggers forever.
      const context = computed(getContext)

      let release: Unregister | null = null

      watch(context, (ctx) => {
        release?.()
        release = push(actionsStack, { ...ctx, actions: catalogBackedActions(ctx) }, resolved, false)
      }, { immediate: true })

      if (getCurrentScope()) onScopeDispose(() => release?.())
    },
    /** Registers the panel `F` expands and collapses. */
    registerFullScreen: (toggle: () => void, opts?: RegisterOptions): Unregister =>
      push(fullScreenStack, toggle, opts),
    /**
     * Registers the input `/` focuses. A getter rather than the element itself, because a page's
     * search field is rendered conditionally and a captured reference would outlive it.
     */
    registerSearchInput: (
      getElement: () => HTMLElement | null,
      opts?: RegisterOptions,
    ): Unregister => push(searchStack, getElement, opts),

    /** Whether something is on screen that owns the keyboard — see OVERLAY_SELECTOR in lib/shortcutDispatch. */
    isDialogOpen,

    // Each of these reports whether it did anything, so the keyboard map can leave the key to the
    // browser when nothing is registered — `/` typed on a page with no search must still be able to
    // open the palette instead of being swallowed.
    moveFocus,
    openFocused,
    clearFocus,
    runAction,
    toggleFullScreen,
    focusSearch,
  }
}

// Test-only reset: the stacks are module state shared by every caller, and a leftover registration
// would make the next test's dispatch answer for a component that no longer exists.
export function __resetShortcutContext() {
  listNavStack.value = []
  actionsStack.value = []
  fullScreenStack.value = []
  searchStack.value = []
}
