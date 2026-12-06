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
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// Read from disk, relative to web/ where Vitest runs: a stylesheet imported with ?raw goes through
// Vitest's CSS handling and comes back empty. jsdom applies no stylesheet, so the rules are what is
// pinned here; each was measured in Chromium at 390 and 768 px when written.
const read = (path: string) => readFileSync(resolve(process.cwd(), path), 'utf8')
const mainCss = read('src/styles/main.css')
const appShell = read('src/layouts/AppShell.vue')
const containerWorkloadDetail = read('src/components/detail/ContainerWorkloadDetail.vue')
const runtimePanelCss = read('src/styles/runtime-panel.css')

/** Every grid-template-columns declaration inside the blocks whose selector is exactly .wd-grid. */
function wdGridTracks(css: string): string[] {
  return [...css.matchAll(/\.wd-grid\s*\{([^}]*)\}/g)]
    .flatMap(([, body]) => [...body.matchAll(/grid-template-columns:\s*([^;]+);/g)].map(([, v]) => v.trim()))
}

// QA-75: a bare 1fr track's minimum is its content's min-content, so one unbreakable line in an
// activity row widened every card on a phone to 620 px.
describe('detail grid tracks', () => {
  it.each([
    ['main.css', mainCss],
    ['ContainerWorkloadDetail.vue', containerWorkloadDetail],
  ])('lets every .wd-grid track in %s shrink below its content', (_name, css) => {
    const tracks = wdGridTracks(css)
    expect(tracks.length).toBeGreaterThan(0)
    for (const track of tracks) expect(track).toContain('minmax(0, 1fr)')
  })

  it('lets an activity row detail ellipsise beside the time it keeps whole', () => {
    expect(mainCss).toMatch(/\.am-t \{[^}]*flex: none;/)
    expect(mainCss).toMatch(/\.am-detail \{[^}]*min-width: 0;[^}]*text-overflow: ellipsis;/)
  })
})

// QA-101: the content padding and the detail band's negative margins are one token, so the band
// meets both edges instead of overhanging by a pixel.
describe('phone content padding', () => {
  it('pads the shell content with the token the detail band pulls back by', () => {
    expect(appShell).toMatch(/\.shell__content \{\s*padding: var\(--space-4\) var\(--space-3-5\);/)
    expect(appShell).not.toMatch(/\b13px\b/)
    expect(mainCss).toMatch(/\.detail-band \{\s*margin-left: calc\(-1 \* var\(--space-3-5\)\);/)
  })
})

// Padding on a scroll container holds its sticky children off its edge, which left a gap above the
// detail band while the runtime panel was open.
describe('the page scroller beside the runtime panel', () => {
  it('scrolls in the box without padding, not in the padded content', () => {
    const rules = [...appShell.matchAll(/^\s*\.([^{}\n]*)\{([^}]*)\}/gm)]
    const bodies = (selector: string) =>
      rules.filter(([, name]) => name.trim().endsWith(selector)).map(([, , body]) => body).join('')

    expect(bodies('shell__page')).toContain('overflow: auto;')
    expect(bodies('shell__page')).not.toContain('padding')
    expect(bodies('shell__content')).not.toContain('overflow')
  })

  it('lifts the top bar over the detail band while it has keyboard focus', () => {
    expect(read('src/layouts/Topbar.vue'))
      .toMatch(/\.topbar:has\(:focus-visible\)[^{]*\{\s*z-index: calc\(var\(--z-sticky\) \+ 1\);/)
  })
})

// QA-101: on a phone the runtime panel header stays one row; nothing wraps Close onto a row of its
// own, and the narrowest container drops the forced full-screen note so the identity keeps room.
describe('runtime panel header on a phone', () => {
  it('never wraps the header or its controls', () => {
    expect(runtimePanelCss).not.toMatch(/\.runtime-header(__actions)? \{[^}]*flex-wrap: wrap/)
    expect(runtimePanelCss).not.toMatch(/\.runtime-tabs \{[^}]*min-width: max-content/)
  })

  it('drops the forced full-screen note in the narrowest panel', () => {
    expect(runtimePanelCss).toMatch(/@container rpanel \(max-width: 440px\) \{[\s\S]*?\.runtime-header \.dh-note \{\s*display: none;/)
  })
})

const overflowCss = read('src/styles/overflow.css')
const resourceTable = read('src/components/resources/ResourceTable.vue')
const imagesTable = read('src/components/resources/ImagesTable.vue')

// QA-127: a card's overflow menu was 482 px wide at x=0 on a phone, cutting off the disabled
// reasons on its right. It is clamped to the screen, and a reason wraps under its label.
describe('overflow menu width', () => {
  it('never grows wider than the screen', () => {
    expect(overflowCss).toMatch(/\.ovf-menu \{[^}]*max-width: calc\(100vw - var\(--space-4\)\);/)
  })

  it('lets a disabled reason wrap, and an item grow with it', () => {
    expect(overflowCss).toMatch(/\.ovf-item \.ovf-hint,\n\[role="menuitem"\] \.ovf-hint \{[^}]*white-space: normal;/)
    expect(overflowCss).toMatch(/\.ovf-item \{[^}]*min-height: 32px;/)
    expect(overflowCss).not.toMatch(/\.ovf-item \{[^}]*(?<![-\w])height: 32px;/)
  })
})

// QA-94: 64-hex volume names, long mountpoints and digests have no space to break at, and
// unwrapped they pushed the Volumes and Images tables past a 1440 px screen.
describe('resource table cells', () => {
  it('wraps a volume name and its mountpoint', () => {
    expect(resourceTable).toMatch(/\.res-path,\s*\.rowhead \{\s*overflow-wrap: anywhere;/)
  })

  // The Images table shows the compact form, whose length is fixed: one line, never a break inside it.
  it('holds an image digest in its compact form on one line', () => {
    const dg = /\.imgtbl \.dg \{([^}]*)\}/.exec(imagesTable)?.[1] ?? ''
    expect(dg).toContain('white-space: nowrap')
    expect(imagesTable).toContain('compactDigest(img.runningDigest)')
  })
})

// QA-100: the ids caption under the identity card reads as one more KV key, in the keys' caps.
describe('container workload ids caption', () => {
  const sfc = read('src/components/detail/ContainerWorkloadDetail.vue')

  it('sets the Container ID key in the KV keys\' uppercase caption', () => {
    expect(sfc).toMatch(/\.ids \.k \{[^}]*text-transform: uppercase;[^}]*\}/)
    expect(sfc).toMatch(/\.ids \.k \{[^}]*font-family: var\(--font-cond\);/)
  })
})
