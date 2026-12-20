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

// QA-152: at 768 px and below every control a phone taps is a 44 px target (viewports.md). jsdom
// applies no stylesheet, so the rules are what is pinned here, each read after the file's first
// phone media query; measured in Chromium at 390 px when written.
function phone(path: string): string {
  const source = readFileSync(resolve(process.cwd(), path), 'utf8')
  const at = source.indexOf('@media (max-width: 768px)')
  expect(at, `${path} has a phone media query`).toBeGreaterThanOrEqual(0)
  return source.slice(at)
}

describe('phone touch targets', () => {
  it('makes a palette result 44px', () => {
    expect(phone('src/styles/palette.css')).toMatch(/\.pal-item \{\s*height: 44px;/)
  })

  it('makes the sign-in call to action 44px', () => {
    expect(phone('src/components/EmptyState.vue')).toMatch(/\.empty-state__cta \{\s*min-height: 44px;/)
  })

  it('makes the Settings segments 44px and gives the switch a 44px hit box', () => {
    const css = phone('src/components/settings/SettingsAppearanceSection.vue')
    expect(css).toMatch(/\.seg-btn,\s*\.lang-trigger,\s*\.lang-item \{\s*min-height: 44px;/)
    expect(css).toMatch(/\.switch::before \{[^}]*position: absolute;[^}]*width: 44px;\s*height: 44px;/)
  })

  it('makes the runtime panel tabs, header buttons and toolbar controls 44px', () => {
    const css = phone('src/styles/runtime-panel.css')
    expect(css).toMatch(/\.runtime-tab \{\s*min-width: 44px;\s*min-height: 44px;/)
    expect(css).toMatch(/\.runtime-icon-btn \{\s*min-width: 44px;\s*min-height: 44px;/)
    expect(css).toMatch(/\.runtime-toolbar :is\(button, select\) \{\s*min-height: 44px;/)
    expect(css).toMatch(/\.runtime-toolbar \.dl-btn-icon \{\s*min-width: 44px;/)
    expect(css).toMatch(/\.runtime-toolbar \.search-input \{\s*min-height: 44px;/)
    expect(css).toMatch(/\.runtime-toolbar \.search-input__field \{\s*align-self: stretch;/)
    expect(css).toMatch(/\.sess-bar button \{\s*min-height: 44px;/)
  })

  // A tap on a label's padding does not open its select, so the select itself fills the box.
  it('makes a toolbar select fill its 44px box', () => {
    const css = phone('src/components/runtime/runtimeTab.css')
    expect(css).toMatch(/\.logs-select > :not\(select\) \{\s*display: none;/)
    expect(css).toMatch(/\.logs-select select \{\s*width: 100%;\s*min-height: 44px;/)
  })

  it('makes row actions, the pager and card actions 44px', () => {
    expect(phone('src/styles/badges.css')).toMatch(/\.iconact,\s*\.cardact,\s*\.dl-btn\.dl-btn-card-action \{\s*width: 44px;\s*height: 44px;/)
    expect(phone('src/styles/tables.css')).toMatch(/td\.col-actions \.iconact \{\s*width: 44px;\s*height: 44px;/)
  })

  it('makes Run now and Dry run 44px', () => {
    expect(phone('src/components/maintenance/MaintJobRow.vue')).toMatch(/\.maint-act \{\s*min-height: 44px;/)
  })

  // QA-179 and QA-139: the controls QA-152 did not list. Re-measured in Chromium at 390 and 768 px.
  describe('past QA-152', () => {
    // From the block's own media query on: main.css holds other rules for the same classes above it.
    const all = phone('src/styles/main.css')
    const css = all.slice(all.indexOf('(QA-179, QA-139)'))
    const escape = (text: string) => text.replace(/[.*+?^$(){}|[\]\\]/g, '\\$&')
    // The declarations of the rule a selector heads or is listed in.
    const rule = (selector: string) => {
      const at = css.search(new RegExp('(^|[\\s,])' + escape(selector) + '[\\s,]'))
      expect(at, selector).toBeGreaterThanOrEqual(0)
      return css.slice(at, css.indexOf('}', at))
    }

    it.each([
      '.dl-btn', '[role="menuitem"]', '.sort-chip', '.facet-chip', '.filter-chip', '.seg', '.search-input', '.set-item',
      '.tab', '.th-sort', '.sib', '.allbtn', '.mo-btn', '.agent-banner__link', '.node-chip--clickable',
      // Found by the lab re-check of QA-179: Workloads Load more and the job scope's node chips.
      '.loadmore__btn', '.nodechip.clickable',
    ])('grows %s to 44px', (selector) => {
      expect(rule(selector)).toMatch(/min-height: 44px;/)
    })

    it('widens an icon-only button to 44px', () => {
      expect(rule('.dl-btn-icon')).toMatch(/min-width: 44px;/)
    })

    // A node chip with a short name was 35 px wide (the lab re-check of QA-179).
    it('widens a clickable node chip to 44px', () => {
      expect(rule('.node-chip--clickable')).toMatch(/min-width: 44px;/)
    })

    it('grows a control in a clipping value cell, where a hit box would be cut off', () => {
      expect(css).toMatch(/\.v :is\(\.idline, \.link-btn\) \{\s*min-height: 44px;/)
    })

    it.each([
      '.dash-link', '.idline', '.link-btn', '.agent-err', '.act-jump', '.expand-btn',
      // QA-207: instance-name links, update badges, Not removable and label chips.
      'button.rowlink', '.update-badge', '.safe.no', '.label-chip',
    ])(
      'gives %s a 44px hit box centred on it',
      (selector) => {
        expect(rule(selector + '::after')).toMatch(/width: max\(100%, 44px\);\s*height: max\(100%, 44px\);/)
        expect(rule(selector)).toMatch(/position: relative;/)
      },
    )
  })
})
