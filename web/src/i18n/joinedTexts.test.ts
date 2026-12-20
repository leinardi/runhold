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

// The texts code joins from several messages read as Chinese in Chinese: full-width marks between the
// parts and no space between sentences (theming-and-i18n.md, Joined text). The tests of each hold the
// English.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import type { MaintenanceRun } from '@/api/maintenance'
import { usePruneCopy } from '@/composables/usePruneCopy'
import { i18n } from '@/i18n'
import { formatPruneResultDetail } from '@/lib/pruneFormat'
import { joinNames, withTrailer } from '@/lib/punctuation'
import { statsNoteText } from '@/lib/statsNote'
import InstanceActionDialog from '@/components/detail/InstanceActionDialog.vue'
import JobScopeSection from '@/components/maintenance/JobScopeSection.vue'
import ResourceRemovalDialog from '@/components/resources/ResourceRemovalDialog.vue'
import { makeJob } from '@/test/fixtures'
import { appT } from '@/test/i18n'
import '@/test/inLocale'

/** A Latin comma, semicolon or colon before a space, or a space around a Chinese full stop. */
const LATIN_JOIN = /[,;:] |。 | 。/u

/** Latin letters or digits run straight into Chinese, or the other way round. */
const GLUED = /[A-Za-z0-9][\p{Script=Han}]|[\p{Script=Han}][A-Za-z0-9]/u

vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))

/** The text of the open dialog. */
async function dialogText(): Promise<string> {
  await flushPromises()
  return document.querySelector('[role="alertdialog"], [role="dialog"]')!.textContent ?? ''
}

afterEach(() => {
  i18n.global.locale.value = 'en'
  document.body.innerHTML = ''
})

function pruneCopy() {
  let copy: ReturnType<typeof usePruneCopy> | undefined
  mount(defineComponent({ setup() { copy = usePruneCopy(); return () => null } }), { global: { plugins: [i18n] } })
  return copy!
}

const run = {
  targets: [
    { service: 'castor', result: 'would_prune', prune: { containers: { count: 2, spaceReclaimed: 1_000_000 }, images: { count: 3, spaceReclaimed: 2_000_000 } } },
    { service: 'pollux', result: 'would_prune', prune: { containers: { count: 1, spaceReclaimed: 500_000 } } },
    { service: 'helios', result: 'skipped' },
  ],
} as unknown as MaintenanceRun

describe('texts joined in Chinese', () => {
  it('the prune blast radius', () => {
    i18n.global.locale.value = 'zh-CN'
    const headline = pruneCopy().pruneBlastHeadline(run, { allImages: true } as never)
    expect(headline).toContain('castor、pollux')
    expect(headline).not.toMatch(LATIN_JOIN)
  })

  it('a prune result', () => {
    i18n.global.locale.value = 'zh-CN'
    const detail = formatPruneResultDetail(appT, {
      containers: { count: 2, spaceReclaimed: 1_000_000 },
      images: { count: 3, spaceReclaimed: 2_000_000, protectedSkipped: 1 },
    } as never)
    expect(detail).toContain('；')
    expect(detail).not.toMatch(LATIN_JOIN)
  })

  it('a job scope with labels it takes and refuses', () => {
    i18n.global.locale.value = 'zh-CN'
    const wrapper = mount(JobScopeSection, {
      props: { job: makeJob({ type: 'prune', scope: { nodes: { all: true, nodeIds: [], includeLabels: { env: 'prod' }, excludeLabels: { tier: 'db' } } } }) },
      global: { plugins: [i18n] },
    })
    expect(wrapper.text()).toContain('所有节点，匹配 env=prod，排除 tier=db')
  })

  it('the confirmation for every instance', async () => {
    i18n.global.locale.value = 'zh-CN'
    mount(InstanceActionDialog, {
      props: {
        request: { action: 'stop', scope: 'all', subject: 'web', targets: [{ id: 'c1', name: 'web.1' }, { id: 'c2', name: 'web.2' }] },
        isCompose: true,
        confirmLabel: 'ok',
      },
      global: { plugins: [i18n] },
      attachTo: document.body,
    })
    const text = await dialogText()
    expect(text).toContain('按所示顺序逐个处理实例。如果后面的实例失败')
    expect(text).not.toMatch(LATIN_JOIN)
  })

  it('what removing a volume does', async () => {
    i18n.global.locale.value = 'zh-CN'
    mount(ResourceRemovalDialog, {
      props: {
        open: true,
        kindNoun: '卷',
        target: { kind: 'volume', id: 'v1', name: 'pg_data', usedBy: [], scope: 'local', nodeId: 'n1' } as never,
      },
      global: { plugins: [i18n] },
      attachTo: document.body,
    })
    const text = await dialogText()
    expect(text).toContain('卷中保存的所有数据会随之销毁。如果某个部署声明了它')
    expect(text).not.toMatch(LATIN_JOIN)
  })

  it('a stats note of two sentences', () => {
    i18n.global.locale.value = 'zh-CN'
    const note = statsNoteText(appT, { containers: 3, sampled: 2, unconfirmed: 1 })!
    expect(note).toMatch(/。在采样的副本中/u)
    expect(note).not.toMatch(LATIN_JOIN)
  })

  it('a problem and when it started', () => {
    i18n.global.locale.value = 'zh-CN'
    expect(withTrailer('task failed', '· 9 小时前')).toBe('task failed · 9 小时前')
  })

  it('names with no Latin glued to Chinese', () => {
    i18n.global.locale.value = 'zh-CN'
    const names = joinNames(['castor', 'pollux'])
    expect(appT('maintenance.prune.blast.nothingButSkipped', { nodes: names })).not.toMatch(GLUED)
  })
})
