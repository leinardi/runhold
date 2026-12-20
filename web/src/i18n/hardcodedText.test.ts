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
// @vitest-environment node
import { globSync, readFileSync } from 'node:fs'
import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'
import { hardcodedText } from '@/test/hardcodedText'

// English written in the code instead of the catalogs shows in every language. Two halves look for
// it: ESLint's no-raw-text refuses literal text in a template, between tags and in the attributes
// test/textAttributes.ts lists, and hardcodedText looks where that rule cannot, in scripts and in
// the expressions of a template.
//
// One thing neither can tell: a lower-case word alone in a script, which may be a label or a key of
// Docker's or the API's. Compare such a change against the demo in another language.

interface Exception {
  file: string
  /** The whole text found, or a pattern it must match. */
  text: string | RegExp
  reason: string
}

const DOCKER_KEY = /^[A-Z][A-Za-z]+$/

const EXCEPTIONS: readonly Exception[] = [
  { file: 'src/router/documentTitle.ts', text: 'Runhold', reason: 'the product name' },
  { file: 'src/lib/containerInspect.ts', text: DOCKER_KEY, reason: 'keys of Docker\'s inspect document' },
  { file: 'src/composables/useContainerInspectFacts.ts', text: DOCKER_KEY, reason: 'keys of Docker\'s inspect document' },
  { file: 'src/lib/units.ts', text: /^[KMGT]io$/, reason: 'French unit labels' },
  { file: 'src/lib/ansi.ts', text: /^\W\[[…;\d]+m$/, reason: 'terminal colour codes' },
  { file: 'src/lib/chunkRecovery.ts', text: /module|preload/, reason: 'the browsers\' own error messages, matched against' },
  { file: 'src/lib/maintenanceOutcome.ts', text: /^(?:agent offline|registry auth failed)$/, reason: 'details the controller writes, matched against' },
  { file: 'src/components/detail/ownerType.ts', text: /^(?:Swarm|Compose|Standalone)$/, reason: 'values of OwnerType; ownerLabel words them' },
  { file: 'src/components/detail/ContainerDetailHeader.vue', text: 'Standalone', reason: 'a value of OwnerType' },
  { file: 'src/components/confirm/ContainerActionDialog.vue', text: 'Standalone', reason: 'a value of OwnerType' },
  { file: 'src/composables/useActionGate.ts', text: /^unknown action/, reason: 'thrown at a developer, never shown' },
  { file: 'src/composables/useControllerProbe.ts', text: 'probe failed', reason: 'kept for diagnosis (lastProbeError), never shown' },
  { file: 'src/api/client.ts', text: /^(?:request failed|Authorization|Bearer …)$/, reason: 'kept for diagnosis (lastProbeError), and an HTTP header' },
  { file: 'src/composables/useLogScrollPin.ts', text: /^(?:Home|End)$/, reason: 'KeyboardEvent.key values' },
  { file: 'src/components/QuickFilters.vue', text: /^(?:Home|End)$/, reason: 'KeyboardEvent.key values' },
  { file: 'src/components/ShortcutOverlay.vue', text: /^(?:Enter|Esc)$/, reason: 'names printed on the keys' },
  { file: 'src/composables/useFocusReturn.ts', text: /^a\[href\]/, reason: 'a CSS selector' },
  { file: 'src/composables/useKeyboardNav.ts', text: /^button, a\[href\]/, reason: 'a CSS selector' },
  { file: 'src/lib/imagePlatforms.ts', text: /^(?:platforms|digests|nodes)$/, reason: 'picks the message that words it' },
  { file: 'src/components/AppToaster.vue', text: /group-\[/, reason: 'CSS classes' },
  { file: 'src/components/resources/ImagesTable.vue', text: /^(?:dg|pill) [a-z]+$/, reason: 'CSS classes' },
  { file: 'src/pages/resources/kinds.ts', text: 'subtle mono res-path', reason: 'CSS classes' },
]

const OUT_OF_SCOPE = /\.test\.ts$|^src\/(?:test|demo|components\/ui)\/|types\.gen\.ts$/

function excepted(file: string, text: string): Exception | undefined {
  return EXCEPTIONS.find(exception => exception.file === file
    && (typeof exception.text === 'string' ? exception.text === text : exception.text.test(text)))
}

describe('English outside the catalogs', () => {
  it('is nowhere in the scripts and template expressions, beyond the exceptions', () => {
    const found: string[] = []
    const used = new Set<Exception>()
    for (const file of globSync('src/**/*.{ts,vue}')) {
      if (OUT_OF_SCOPE.test(file)) continue
      for (const { line, text } of hardcodedText(file, readFileSync(file, 'utf8'))) {
        const exception = excepted(file, text)
        if (exception) used.add(exception)
        else found.push(`${file}:${line} ${JSON.stringify(text)}`)
      }
    }
    expect(found).toEqual([])
    expect(EXCEPTIONS.filter(exception => !used.has(exception))).toEqual([])
  })
})

describe('what the guard finds', () => {
  const texts = (file: string, code: string) => hardcodedText(file, code).map(found => found.text)
  const template = (markup: string) => texts('Fixture.vue', `<template>${markup}</template>`)

  it.each([
    ['a phrase', 'const a = \'Select a node\'', 'Select a node'],
    ['a word beside a value', 'const a = `${n} failed`', '… failed'],
    ['a word joined to a value after it', 'const a = \'Failed: \' + name', 'Failed: …'],
    ['a word joined to a value before it', 'const a = n + \' failed\'', '… failed'],
    ['a unit run into a value', 'const a = `${n}h`', '…h'],
    ['text put together in a call', 'const a = [`${n} failed`].join(" · ")', '… failed'],
    ['a label', 'const a = global ? \'Global\' : x', 'Global'],
    ['a member named like a text prop', 'const a = { hint: \'config\' }', 'config'],
    ['a phrase in a listener', 'window.addEventListener(\'click\', () => toast.error(\'Could not copy\'))', 'Could not copy'],
  ])('finds %s in a script', (_what, code, text) => {
    expect(texts('fixture.ts', code)).toEqual([text])
    expect(texts('Fixture.vue', `<script setup lang="ts">\n${code}\n</script>`)).toEqual([text])
  })

  it.each([
    ['a bound title', `<b :title="'Wait'" />`, ['Wait']],
    ['a bound aria-label', `<b :aria-label="busy ? 'Please wait' : t('some.key')" />`, ['Please wait']],
    ['both branches of a condition', `<b>{{ busy ? 'wait' : 'done' }}</b>`, ['wait', 'done']],
    ['a component prop', `<Field :confirm-label="ready ? 'remove' : ''" />`, ['remove']],
    ['a template string', '<b :title="`${n} nodes`" />', ['… nodes']],
    ['an event handler', `<b @click="toast.error('Could not copy')" />`, ['Could not copy']],
    ['a handler of several statements', `<b @click="open = false; toast.error('Could not copy')" />`, ['Could not copy']],
    ['v-text', `<b v-text="'wait'" />`, ['wait']],
  ])('finds %s in a template', (_what, markup, expected) => {
    expect(template(markup)).toEqual(expected)
  })

  it('leaves alone what no reader sees', () => {
    expect(texts('fixture.ts', [
      'import a from \'some module\'',
      'type Kind = \'Very odd\' | \'Other\'',
      'if (kind === \'Other\') x()',
      'switch (key) { case \'Enter\': x() }',
      'el.querySelector(\'main button\')',
      'const b = `is-${state}`, c = `${n}px`, d = \'up-to-date\', f = \'oc-\' + kind, e = t(\'some.key\', { n })',
    ].join('\n'))).toEqual([])
    expect(template(`<b :class="on ? 'is on' : 'is off'" :variant="'ghost'">{{ kind === 'Other' ? a : b }}</b>`)).toEqual([])
  })
})

describe('what ESLint refuses in a template', () => {
  async function rawText(markup: string): Promise<string[]> {
    const [result] = await new ESLint().lintText(`<template>\n  ${markup}\n</template>\n`, { filePath: 'src/components/Fixture.vue' })
    return result!.messages.filter(({ ruleId }) => ruleId === '@intlify/vue-i18n/no-raw-text').map(({ message }) => message)
  }

  it('refuses literal text between tags and in text attributes', async () => {
    for (const markup of [
      '<button>Remove</button>',
      '<button title="Remove" />',
      '<button aria-label="Remove" />',
      '<td data-label="Node" />',
      '<ActionBtn label="Remove" />',
      '<ConfirmDialog confirm-label="Remove" />',
    ]) expect(await rawText(markup), markup).toHaveLength(1)
    expect(await rawText('<img alt="" class="logo">')).toEqual([])
  }, 60_000)
})
