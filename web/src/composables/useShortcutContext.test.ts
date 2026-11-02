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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import {
  useShortcutContext,
  __resetShortcutContext,
  SHORTCUT_ACTION_IDS,
  SHORTCUT_ACTION_KEYS,
} from './useShortcutContext'
import { workloadActions, containerActions, nodeActions } from '@/actions/actionDefs'

// A surface registers the catalog it offers alongside its handlers; these tests use the real ones.
const WORKLOAD = workloadActions
const CONTAINER = containerActions

function openDialog(): HTMLElement {
  const dialog = document.createElement('div')
  dialog.setAttribute('role', 'dialog')
  document.body.appendChild(dialog)

  return dialog
}

describe('useShortcutContext', () => {
  beforeEach(() => {
    __resetShortcutContext()
    // Overlays are found by querying the document, so a dialog left behind by a failed assertion
    // would decide the next test's answer.
    document.body.innerHTML = ''
  })

  it('reports nothing available until something registers', () => {
    const { activeContext, moveFocus, openFocused, runAction, toggleFullScreen, focusSearch } =
      useShortcutContext()

    expect(activeContext()).toEqual({
      hasListNav: false,
      hasFullScreen: false,
      hasSearch: false,
      entityType: null,
      actionKeys: [],
      openLabel: null,
    })

    // Every dispatch reports "not handled", which is what lets the keyboard map leave the key alone
    // rather than swallowing it on a page that registered nothing.
    expect(moveFocus(1)).toBe(false)
    expect(openFocused()).toBe(false)
    expect(runAction('L')).toBe(false)
    expect(toggleFullScreen()).toBe(false)
    expect(focusSearch()).toBe(false)
  })

  it('moves through the rows a page registered and opens the focused one', () => {
    const { registerListNav, moveFocus, openFocused, clearFocus } = useShortcutContext()
    const focusedId = ref<string | null>(null)
    const open = vi.fn()

    registerListNav({ rows: () => ['a', 'b', 'c'], focusedId, open })

    expect(moveFocus(1)).toBe(true)
    expect(focusedId.value).toBe('a')

    moveFocus(1)
    expect(focusedId.value).toBe('b')

    moveFocus(-1)
    expect(focusedId.value).toBe('a')

    // Clamped at the ends: holding a key must stop at the edge rather than wrap and lose the
    // operator's place.
    moveFocus(-1)
    expect(focusedId.value).toBe('a')

    expect(openFocused()).toBe(true)
    expect(open).toHaveBeenCalledWith('a')

    expect(clearFocus()).toBe(true)
    expect(focusedId.value).toBeNull()
  })

  it('starts k at the bottom when no row is focused', () => {
    const { registerListNav, moveFocus } = useShortcutContext()
    const focusedId = ref<string | null>(null)

    registerListNav({ rows: ['a', 'b', 'c'], focusedId, open: vi.fn() })

    moveFocus(-1)
    expect(focusedId.value).toBe('c')
  })

  it('reads the rows on every move, so a filtered list navigates what is on screen', () => {
    const { registerListNav, moveFocus } = useShortcutContext()
    const rows = ref<readonly string[]>(['a', 'b', 'c'])
    const focusedId = ref<string | null>('c')

    registerListNav({ rows, focusedId, open: vi.fn() })

    rows.value = ['x', 'y']

    // 'c' is gone: the next move lands on the current list rather than doing nothing.
    expect(moveFocus(1)).toBe(true)
    expect(focusedId.value).toBe('x')
  })

  it('runs only the actions the surface registered', () => {
    const { registerActions, runAction, activeContext } = useShortcutContext()
    const logs = vi.fn()

    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { L: logs } })

    expect(activeContext().entityType).toBe('workload')
    expect(activeContext().actionKeys).toEqual(['L'])

    expect(runAction('L')).toBe(true)
    expect(logs).toHaveBeenCalledOnce()

    // Not registered — blocked by an offline agent, say. It must report "not handled" rather than
    // pretend to do something.
    expect(runAction('X')).toBe(false)
  })

  it('gives the letters to the most recent registration and hands them back on release', () => {
    const { registerActions, runAction } = useShortcutContext()
    const pageRestart = vi.fn()
    const drawerRestart = vi.fn()

    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { R: pageRestart } })
    const releaseDrawer = registerActions({ entityType: 'container', defs: CONTAINER, actions: { R: drawerRestart } })

    runAction('R')
    expect(drawerRestart).toHaveBeenCalledOnce()
    expect(pageRestart).not.toHaveBeenCalled()

    releaseDrawer()

    runAction('R')
    expect(pageRestart).toHaveBeenCalledOnce()
  })

  it('releases idempotently, so a double unregister cannot drop someone else', () => {
    const { registerActions, runAction } = useShortcutContext()
    const first = vi.fn()
    const second = vi.fn()

    const releaseFirst = registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { R: first } })
    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { R: second } })

    releaseFirst()
    releaseFirst()

    runAction('R')
    expect(second).toHaveBeenCalledOnce()
  })

  it('focuses the registered search input', () => {
    const { registerSearchInput, focusSearch } = useShortcutContext()
    const input = document.createElement('input')
    document.body.appendChild(input)

    registerSearchInput(() => input)

    expect(focusSearch()).toBe(true)
    expect(document.activeElement).toBe(input)

    input.remove()
  })

  it('reports no search when the registered input is not rendered', () => {
    const { registerSearchInput, focusSearch } = useShortcutContext()

    registerSearchInput(() => null)

    expect(focusSearch()).toBe(false)
  })

  it('toggles the registered panel', () => {
    const { registerFullScreen, toggleFullScreen, activeContext } = useShortcutContext()
    const toggle = vi.fn()

    registerFullScreen(toggle)

    expect(activeContext().hasFullScreen).toBe(true)
    expect(toggleFullScreen()).toBe(true)
    expect(toggle).toHaveBeenCalledOnce()
  })

  // The letters are documented as triggering the same actions the action bars run. Naming them by
  // catalog id is only worth anything if a rename in actionDefs.ts is caught here rather than
  // silently unbinding a key.
  it('binds each letter to an action that exists in the catalog', () => {
    const catalogIds = new Set([...workloadActions, ...containerActions].map((def) => def.id))

    for (const key of SHORTCUT_ACTION_KEYS) {
      const id = SHORTCUT_ACTION_IDS[key]
      // 'refresh-digest' is deliberately outside the catalog — a detail-page affordance with its
      // own preflight, not a row action.
      if (id === 'refresh-digest') continue
      expect(catalogIds, `${key} is bound to '${id}'`).toContain(id)
    }
  })

  // An open dialog owns the keyboard. Nothing behind it may move, open or run — a `j` read off the
  // shortcut overlay must not scroll the list underneath, and an `x` must not open a removal
  // preflight the operator cannot see.
  it('stops dispatching to the surface behind an open dialog', () => {
    const { registerListNav, registerActions, moveFocus, runAction } = useShortcutContext()
    const focusedId = ref<string | null>(null)
    const remove = vi.fn()

    registerListNav({ rows: ['a', 'b'], focusedId, open: vi.fn() })
    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { X: remove } })

    const dialog = openDialog()

    expect(moveFocus(1)).toBe(false)
    expect(focusedId.value).toBeNull()
    expect(runAction('X')).toBe(false)
    expect(remove).not.toHaveBeenCalled()

    dialog.remove()

    expect(moveFocus(1)).toBe(true)
    expect(focusedId.value).toBe('a')
  })

  it('keeps dispatching to the dialog own registrations while it is open', () => {
    const { registerActions, registerFullScreen, runAction, toggleFullScreen } = useShortcutContext()
    const pageRestart = vi.fn()
    const drawerRestart = vi.fn()
    const drawerFullScreen = vi.fn()

    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { R: pageRestart } })

    const dialog = openDialog()

    // Registered from inside the dialog, which is what makes them the dialog's own keys.
    const owner = { owner: () => dialog }
    registerActions({ entityType: 'container', defs: CONTAINER, actions: { R: drawerRestart } }, owner)
    registerFullScreen(drawerFullScreen, owner)

    expect(runAction('R')).toBe(true)
    expect(drawerRestart).toHaveBeenCalledOnce()
    expect(pageRestart).not.toHaveBeenCalled()

    // `F` is the drawer's own key and must keep working while the drawer is what is on screen.
    expect(toggleFullScreen()).toBe(true)
    expect(drawerFullScreen).toHaveBeenCalledOnce()

    dialog.remove()
  })

  // What the overlay lists is what a keypress would reach at the moment it is sampled — which is
  // before the overlay itself opens. With another dialog already up, the page behind it offers
  // nothing, and listing its rows would advertise keys that cannot fire.
  it('describes only what would answer right now', () => {
    const { registerListNav, activeContext } = useShortcutContext()

    registerListNav({ rows: ['a'], focusedId: ref<string | null>(null), open: vi.fn() })

    expect(activeContext().hasListNav).toBe(true)

    const dialog = openDialog()

    expect(activeContext().hasListNav).toBe(false)

    dialog.remove()
  })

  it('reports no search when the registered field is not currently rendered', () => {
    const { registerSearchInput, activeContext } = useShortcutContext()

    registerSearchInput(() => null)

    // `/` falls through to the command palette here, so the overlay must not promise a search field.
    expect(activeContext().hasSearch).toBe(false)
  })

  // The case a "this is a modal" flag cannot express: a confirmation dialog registers nothing of
  // its own, so nothing marks it as the surface in charge. Comparing how many overlays were open at
  // registration time is what keeps the drawer underneath from answering `r` and `F` while a
  // confirmation nobody can see behind it is on screen.
  it('goes inert when a second dialog opens over the one that registered', () => {
    const { registerActions, registerFullScreen, runAction, toggleFullScreen } = useShortcutContext()
    const drawerRestart = vi.fn()
    const drawerFullScreen = vi.fn()

    const drawer = openDialog()
    const owner = { owner: () => drawer }
    registerActions({ entityType: 'container', defs: CONTAINER, actions: { R: drawerRestart } }, owner)
    registerFullScreen(drawerFullScreen, owner)

    expect(runAction('R')).toBe(true)

    // The drawer's own X handler opens a confirmation over it — registering nothing.
    const confirmation = openDialog()

    expect(runAction('R')).toBe(false)
    expect(toggleFullScreen()).toBe(false)
    expect(drawerRestart).toHaveBeenCalledOnce()
    expect(drawerFullScreen).not.toHaveBeenCalled()

    confirmation.remove()

    expect(runAction('R')).toBe(true)
    expect(drawerRestart).toHaveBeenCalledTimes(2)

    drawer.remove()
  })

  // A surface that stays mounted while its dialog is toggled by a prop keeps its registration past
  // the dialog it was made for. It must not come back to life over the page underneath.
  it('never dispatches to a registration whose dialog has closed', () => {
    const { registerActions, runAction } = useShortcutContext()
    const pageRestart = vi.fn()
    const drawerRestart = vi.fn()

    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { R: pageRestart } })

    const drawer = openDialog()
    registerActions(
      { entityType: 'container', defs: CONTAINER, actions: { R: drawerRestart } },
      { owner: () => drawer },
    )
    drawer.remove()

    runAction('R')
    expect(pageRestart).toHaveBeenCalledOnce()
    expect(drawerRestart).not.toHaveBeenCalled()
  })

  // A menu or select has its own single-letter typeahead; `r` typed to jump to "Restart…" must not
  // also run the registered Restart.
  it('goes inert while a menu or listbox is open', () => {
    const { registerActions, runAction } = useShortcutContext()
    const restart = vi.fn()

    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { R: restart } })

    const menu = document.createElement('div')
    menu.setAttribute('role', 'menu')
    document.body.appendChild(menu)

    expect(runAction('R')).toBe(false)
    expect(restart).not.toHaveBeenCalled()

    menu.remove()
  })

  it('binds a letter only when the surface catalog offers its action', () => {
    const { registerActions, runAction, activeContext } = useShortcutContext()
    const prune = vi.fn()
    const refresh = vi.fn()

    // The real nodeActions catalog offers only prune-preview, which no letter maps onto; the digest
    // refresh is the documented exception that binds without a catalog entry. Passing the real
    // catalog is the point — a literal could not catch a rename in actionDefs.ts.
    registerActions({
      entityType: 'node',
      defs: nodeActions,
      actions: { R: prune, D: refresh },
    })

    expect(activeContext().actionKeys).toEqual(['D'])
    expect(runAction('R')).toBe(false)
    expect(prune).not.toHaveBeenCalled()
    expect(runAction('D')).toBe(true)
  })

  // A page can mount while an unrelated overlay is up — a detail page deep-linked with
  // ?runtime=logs, or a destination navigated to from the command palette while the palette is
  // still animating out. Eligibility must be decided from where things are when the key is pressed,
  // or that page's shortcuts would be dead for the rest of its life with nothing to show for it.
  it('answers again once an overlay that was open at registration time closes', () => {
    const { registerListNav, registerActions, moveFocus, runAction } = useShortcutContext()
    const focusedId = ref<string | null>(null)
    const logs = vi.fn()

    const stray = openDialog()

    const page = document.createElement('div')
    document.body.appendChild(page)
    const owner = { owner: () => page }

    registerListNav({ rows: ['a'], focusedId, open: vi.fn() }, owner)
    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { L: logs } }, owner)

    // Inert while the stray overlay owns the keyboard.
    expect(moveFocus(1)).toBe(false)
    expect(runAction('L')).toBe(false)

    stray.remove()

    expect(moveFocus(1)).toBe(true)
    expect(focusedId.value).toBe('a')
    expect(runAction('L')).toBe(true)
  })

  // The house dialogs stay mounted while they animate out. One on its way off screen must not keep
  // the surface behind it inert.
  it('ignores an overlay that is animating closed', () => {
    const { registerActions, runAction } = useShortcutContext()
    const logs = vi.fn()

    registerActions({ entityType: 'workload', defs: WORKLOAD, actions: { L: logs } })

    const closing = openDialog()
    closing.setAttribute('data-state', 'closed')

    expect(runAction('L')).toBe(true)

    closing.remove()
  })

  // Every dialog and drawer in the console renders through a portal, so a component's own element is
  // its mount site in the page rather than the content the operator sees. A portalled surface that
  // leaves the owner to the default is judged to be outside itself — which is why passing one is
  // required of it, and why this documents the failure rather than pretending it cannot happen.
  it('cannot locate a portalled registration that does not pass an owner', () => {
    const { registerActions, runAction } = useShortcutContext()
    const restart = vi.fn()

    // The component's mount site stays in the page; its content is portalled into the dialog.
    const mountSite = document.createElement('div')
    document.body.appendChild(mountSite)

    const dialog = openDialog()
    const portalled = document.createElement('div')
    dialog.appendChild(portalled)

    registerActions(
      { entityType: 'container', defs: CONTAINER, actions: { R: restart } },
      { owner: () => mountSite },
    )

    expect(runAction('R')).toBe(false)

    // Owning the portalled content instead is what makes the dialog's own key work.
    __resetShortcutContext()
    registerActions(
      { entityType: 'container', defs: CONTAINER, actions: { R: restart } },
      { owner: () => portalled },
    )

    expect(runAction('R')).toBe(true)
    expect(restart).toHaveBeenCalledOnce()
  })
})

// The runtime panel is docked beside the page, not over it, so it is not an overlay — yet while it
// is open its letters must reach it. A page binding re-registers on every reactive change, so
// registration order alone would hand the letters back to the page the moment anything moved.
describe('useShortcutContext panel surface', () => {
  beforeEach(() => {
    __resetShortcutContext()
    document.body.innerHTML = ''
  })

  function mountPanel(): HTMLElement {
    const panel = document.createElement('section')
    panel.setAttribute('role', 'complementary')
    document.body.appendChild(panel)

    return panel
  }

  function setup() {
    const ctx = useShortcutContext()
    const page = document.createElement('div')
    document.body.appendChild(page)

    const pageRun = { L: vi.fn(), T: vi.fn(), I: vi.fn() }
    const offline = ref(false)

    const scope = effectScope()
    scope.run(() => {
      ctx.bindActions(
        () => ({
          entityType: 'workload',
          defs: WORKLOAD,
          // Reading offline makes this binding re-register whenever it changes.
          actions: offline.value ? { L: pageRun.L } : { L: pageRun.L, T: pageRun.T, I: pageRun.I },
        }),
        { owner: () => page },
      )
    })

    const panel = mountPanel()
    const panelRun = { L: vi.fn(), T: vi.fn(), I: vi.fn() }
    const release = ctx.registerActions(
      { entityType: 'container', defs: CONTAINER, actions: panelRun },
      { owner: () => panel, surface: 'panel' },
    )

    return { ctx, page, pageRun, offline, scope, panel, panelRun, release }
  }

  it('keeps L, T and I on the panel after the page re-registers behind it', async () => {
    const { ctx, pageRun, offline, panelRun, scope } = setup()

    offline.value = true
    await nextTick()

    for (const key of ['L', 'T', 'I'] as const) {
      expect(ctx.runAction(key)).toBe(true)
      expect(panelRun[key]).toHaveBeenCalledOnce()
    }
    expect(pageRun.L).not.toHaveBeenCalled()
    expect(ctx.activeContext().entityType).toBe('container')

    scope.stop()
  })

  it('hands the letters back to the page once the panel is gone', async () => {
    const { ctx, pageRun, offline, panel, release, scope } = setup()

    offline.value = true
    await nextTick()

    // Unmounted without releasing first: an owner out of the document takes no part.
    panel.remove()
    expect(ctx.runAction('L')).toBe(true)
    expect(pageRun.L).toHaveBeenCalledOnce()

    release()
    expect(ctx.runAction('L')).toBe(true)
    expect(pageRun.L).toHaveBeenCalledTimes(2)

    scope.stop()
  })

  it('still yields to a dialog opened over the panel', () => {
    const { ctx, panelRun, pageRun, scope } = setup()

    const dialog = openDialog()
    const dialogRestart = vi.fn()
    ctx.registerActions(
      { entityType: 'container', defs: CONTAINER, actions: { R: dialogRestart } },
      { owner: () => dialog },
    )

    expect(ctx.runAction('L')).toBe(false)
    expect(panelRun.L).not.toHaveBeenCalled()
    expect(pageRun.L).not.toHaveBeenCalled()
    expect(ctx.runAction('R')).toBe(true)
    expect(dialogRestart).toHaveBeenCalledOnce()

    scope.stop()
  })
})
