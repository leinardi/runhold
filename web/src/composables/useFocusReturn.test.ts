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


import { afterEach, describe, expect, it, vi } from 'vitest'
import { focusFirst, isFocusable, keepFocusAfter, useFocusReturn } from './useFocusReturn'

function html(markup: string): void {
  document.body.innerHTML = markup
}

const byId = (id: string) => document.getElementById(id) as HTMLElement

// Captures with `id` focused, runs `change`, then restores.
async function closeAfter(id: string, change: () => void): Promise<Element | null> {
  byId(id).focus()
  const focusReturn = useFocusReturn()
  focusReturn.capture()
  change()
  ;(document.activeElement as HTMLElement | null)?.blur()
  await focusReturn.restore()

  return document.activeElement
}

describe('isFocusable', () => {
  afterEach(() => { document.body.innerHTML = '' })

  it('refuses what the browser would drop on body', () => {
    html(`
      <button id="ok">ok</button>
      <button id="disabled" disabled>no</button>
      <button id="aria" aria-disabled="true">no</button>
      <div inert><button id="inert">no</button></div>
      <div style="display: none"><button id="hidden">no</button></div>
      <div id="plain">no</div>
      <div id="tabbable" tabindex="-1">ok</div>`)
    const detached = document.createElement('button')

    expect(isFocusable(byId('ok'))).toBe(true)
    expect(isFocusable(byId('tabbable'))).toBe(true)
    for (const id of ['disabled', 'aria', 'inert', 'hidden', 'plain']) expect(isFocusable(byId(id)), id).toBe(false)
    expect(isFocusable(detached)).toBe(false)
  })
})

// QA-180 and QA-153: each case's opener has gone, and focus goes to its named fallback.
describe('useFocusReturn', () => {
  afterEach(() => { document.body.innerHTML = '' })

  it('goes back to the opener while it can take focus', async () => {
    html('<main><h1>Page</h1><button id="opener">Restart</button></main>')
    expect(await closeAfter('opener', () => {})).toBe(byId('opener'))
  })

  it('goes to the ⋯ trigger when the menu item that opened the dialog has gone', async () => {
    html(`<main><h1>Page</h1><button id="more">⋯</button>
      <div role="menu" aria-labelledby="more" id="menu"><div role="menuitem" tabindex="-1" id="remove">Remove</div></div></main>`)
    expect(await closeAfter('remove', () => byId('menu').remove())).toBe(byId('more'))
  })

  it('goes to More actions when the phone Actions sheet that held Stop has closed', async () => {
    html(`<main><h1>Page</h1><button id="more" aria-controls="sheet">More actions</button>
      <div role="dialog" id="sheet"><button id="stop">Stop</button></div></main>`)
    expect(await closeAfter('stop', () => byId('sheet').remove())).toBe(byId('more'))
  })

  // QA-173: Force refresh or Remove chosen from the overflow menu inside the phone Actions sheet; the
  // menu and the sheet close together, and the sheet's trigger is what is left.
  it("goes to More actions when the sheet's overflow menu that held Remove has closed with it", async () => {
    html(`<main><h1>Page</h1><button id="actions" aria-controls="sheet">More actions</button>
      <div role="dialog" id="sheet"><button id="more">⋯</button></div>
      <div role="menu" aria-labelledby="more" id="menu"><div role="menuitem" tabindex="-1" id="remove">Remove</div></div></main>`)
    expect(await closeAfter('remove', () => { byId('menu').remove(); byId('sheet').remove() })).toBe(byId('actions'))
  })

  // The chain's own step; the card's real flow, blocked after the dialog has closed, is
  // CardActionBtn.test.ts.
  it('goes to the card or row overflow trigger when the opener can no longer take focus', async () => {
    html(`<main><h1>Workloads</h1><article data-shortcut-row="w1">
      <button id="restart">Restart</button><button id="ovf" aria-haspopup="menu">⋯</button></article></main>`)
    expect(await closeAfter('restart', () => byId('restart').setAttribute('aria-disabled', 'true'))).toBe(byId('ovf'))
  })

  it('goes to the row a shortcut opened the dialog from', async () => {
    html('<main><h1>Containers</h1><div data-shortcut-row="c1" tabindex="0" id="row">web</div></main>')
    expect(await closeAfter('row', () => {})).toBe(byId('row'))
  })

  it("goes to the new page's heading when the shortcut navigated away", async () => {
    html('<main><h1 id="old">Containers</h1><div data-shortcut-row="c1" tabindex="0" id="row">web</div></main>')
    const landed = await closeAfter('row', () => {
      document.querySelector('main')!.innerHTML = '<h1 id="new">web</h1>'
    })
    expect(landed).toBe(byId('new'))
    expect(byId('new').getAttribute('tabindex')).toBe('-1')
  })

  describe('a removed row', () => {
    const table = `<main><h1>Resources</h1><section><h2 id="list">Networks</h2><table><tbody>
      <tr id="r1"><td><button id="b1">Remove</button></td></tr>
      <tr id="r2"><td><button id="b2">Remove</button></td></tr>
      <tr id="r3"><td><button id="b3">Remove</button></td></tr>
      </tbody></table></section></main>`

    it('goes to the next row', async () => {
      html(table)
      expect(await closeAfter('b2', () => byId('r2').remove())).toBe(byId('b3'))
    })

    it('else to the previous row', async () => {
      html(table)
      expect(await closeAfter('b3', () => byId('r3').remove())).toBe(byId('b2'))
    })

    it("else to the list's heading", async () => {
      html(table)
      byId('r1').remove()
      byId('r3').remove()
      expect(await closeAfter('b2', () => byId('r2').remove())).toBe(byId('list'))
    })
  })

  it('leaves focus alone when something has already taken it', async () => {
    html('<main><h1>Page</h1><button id="opener">Restart</button><button id="next">Next</button></main>')
    byId('opener').focus()
    const focusReturn = useFocusReturn()
    focusReturn.capture()
    byId('next').focus()
    await focusReturn.restore()

    expect(document.activeElement).toBe(byId('next'))
  })
})

describe('focusFirst', () => {
  afterEach(() => { document.body.innerHTML = '' })

  it('falls back to the main landmark, never body', () => {
    html('<main id="main"><p>no heading</p></main>')
    expect(focusFirst(null)).toBe(byId('main'))
    expect(document.activeElement).toBe(byId('main'))
  })
})

describe('focusFirst, off screen', () => {
  afterEach(() => { document.body.innerHTML = '' })

  // QA-206: after the last Load older the last row sat below the viewport, focused but unseen.
  it('scrolls a target below the viewport into view, the least way', () => {
    html('<main><h1>Activity</h1><a href="#r" id="last">row</a></main>')
    const last = byId('last')
    vi.spyOn(last, 'getBoundingClientRect').mockReturnValue({ top: 1300, bottom: 1320 } as DOMRect)
    const scroll = vi.fn()
    last.scrollIntoView = scroll

    focusFirst(last)

    expect(document.activeElement).toBe(last)
    expect(scroll).toHaveBeenCalledWith({ block: 'nearest' })
  })

  it('leaves a target already in view where it is', () => {
    html('<main><h1>Activity</h1><a href="#r" id="row">row</a></main>')
    const row = byId('row')
    vi.spyOn(row, 'getBoundingClientRect').mockReturnValue({ top: 100, bottom: 120 } as DOMRect)
    const scroll = vi.fn()
    row.scrollIntoView = scroll

    focusFirst(row)

    expect(scroll).not.toHaveBeenCalled()
  })
})

describe('keepFocusAfter, Load more', () => {
  afterEach(() => { document.body.innerHTML = '' })

  const page = '<main><h1>Workloads</h1><div class="cardgrid"><article tabindex="-1" id="c1"></article><article tabindex="-1" id="c2"></article></div><button id="more">Load more</button></main>'

  it('goes to the last card loaded once the button has gone', async () => {
    html(page)
    byId('more').focus()
    await keepFocusAfter(Promise.resolve().then(() => byId('more').remove()), () => document.getElementById('more'), () => document.querySelector('.cardgrid')?.lastElementChild)

    expect(document.activeElement).toBe(byId('c2'))
  })

  it('comes back to the button while there is more', async () => {
    html(page)
    byId('more').focus()
    await keepFocusAfter(Promise.resolve().then(() => byId('more').blur()), () => document.getElementById('more'), () => document.querySelector('.cardgrid')?.lastElementChild)

    expect(document.activeElement).toBe(byId('more'))
  })

  // QA-180, found on the lab: a dialog's restore lands on the heading because the work disabled its
  // opener meanwhile. Focus there is not a place the operator chose.
  it('moves focus off the page heading a restore fell back to', async () => {
    html(page)
    const heading = document.querySelector('h1') as HTMLElement
    heading.setAttribute('tabindex', '-1')
    heading.focus()
    await keepFocusAfter(Promise.resolve(), () => document.querySelector('.cardgrid')?.lastElementChild)

    expect(document.activeElement).toBe(byId('c2'))
  })
})
