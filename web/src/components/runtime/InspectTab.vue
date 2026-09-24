<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Loader2 } from '@lucide/vue'
import { tokenizeJson, type useJsonInspect } from '@/composables/useJsonInspect'

// The inspect tab renders what the panel body holds: the document, the previous one it diffs
// against, the chosen view and the copied flag all live in RuntimePanel, which loads the document
// and starts the view over when the panel reopens.
const props = defineProps<{
  targetLabel: string
  inspectText: string
  inspectLoading: boolean
  inspectError: string | null
  copied: boolean
  hasDiff: boolean
  diffLines: ReturnType<typeof useJsonInspect>['diffLines']['value']
}>()

const inspectView = defineModel<'pretty' | 'raw' | 'diff'>('inspectView', { required: true })

const emit = defineEmits<{
  copy: []
}>()

const { t } = useI18n()

const inspectTokens = computed(() => tokenizeJson(props.inspectText))
</script>

<template>
  <section
    class="runtime-inspect"
    role="tabpanel"
    :aria-label="t('drawer.inspect.sectionAriaLabel')"
  >
    <div class="runtime-toolbar inspect-toolbar">
      <span class="inspect-target">
        {{ t('drawer.inspect.inspect') }}
        <strong>{{ targetLabel }}</strong>
      </span>
      <div
        class="seg seg-sm"
        role="group"
        :aria-label="t('drawer.inspect.formatAriaLabel')"
      >
        <button
          class="seg-btn"
          :class="{ on: inspectView === 'pretty' }"
          type="button"
          :aria-pressed="inspectView === 'pretty'"
          @click="inspectView = 'pretty'"
        >
          {{ t('drawer.inspect.pretty') }}
        </button>
        <button
          class="seg-btn"
          :class="{ on: inspectView === 'raw' }"
          type="button"
          :aria-pressed="inspectView === 'raw'"
          @click="inspectView = 'raw'"
        >
          {{ t('drawer.inspect.raw') }}
        </button>
        <button
          v-if="hasDiff"
          class="seg-btn"
          :class="{ on: inspectView === 'diff' }"
          type="button"
          :aria-pressed="inspectView === 'diff'"
          @click="inspectView = 'diff'"
        >
          {{ t('drawer.inspect.diff') }}
        </button>
      </div>
      <button
        class="runtime-copy"
        type="button"
        :disabled="!inspectText || inspectLoading"
        @click="emit('copy')"
      >
        <component
          :is="copied ? Check : Copy"
          :size="14"
          aria-hidden="true"
        />
        {{ copied ? t('drawer.inspect.copied') : t('drawer.inspect.copyJson') }}
      </button>
    </div>

    <div
      class="json-view"
      :class="{ raw: inspectView === 'raw' }"
    >
      <div
        v-if="inspectLoading"
        class="runtime-state"
      >
        <Loader2
          :size="16"
          class="spin"
          aria-hidden="true"
        />
        {{ t('drawer.inspect.loading') }}
      </div>
      <div
        v-else-if="inspectError"
        class="runtime-state runtime-state--error"
      >
        {{ inspectError }}
      </div>
      <pre
        v-else-if="inspectView === 'diff' && hasDiff"
        class="diff-view"
      ><span
        v-for="(line, index) in diffLines"
        :key="index"
        :class="`diff-line diff-line--${line.kind}`"
      >{{ line.text }}
</span></pre>
      <pre v-else-if="inspectText"><span
        v-for="(token, index) in inspectTokens"
        :key="index"
        :class="token.kind !== 'plain' ? `json-token json-token--${token.kind}` : undefined"
      >{{ token.text }}</span></pre>
      <div
        v-else
        class="runtime-state"
      >
        {{ t('drawer.inspect.noData') }}
      </div>
    </div>
  </section>
</template>

<style scoped src="./runtimeTab.css"></style>

<style scoped>
.runtime-inspect {
  min-height: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
}

.inspect-target {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  color: var(--fg-subtle);
  font-size: var(--text-caption);
}

.inspect-target strong {
  color: var(--fg);
  font-family: var(--font-mono);
  font-weight: var(--weight-medium);
}

.seg {
  display: inline-flex;
  overflow: hidden;
  border: 1px solid var(--border-default);
  border-radius: var(--radius-md);
  background: var(--surface-1);
}

.seg-sm {
  background: var(--surface-2);
}

.seg-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 28px;
  padding: 0 var(--space-2-5);
  border: none;
  border-right: 1px solid var(--border-subtle);
  background: none;
  color: var(--fg-muted);
  cursor: pointer;
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
}

.seg-btn:last-child {
  border-right: none;
}

.seg-btn.on {
  background: var(--primary-bg);
  color: var(--primary);
}

.json-view {
  min-height: 0;
  flex: 1;
  overflow: auto;
  padding: var(--space-3-5) var(--space-4);
  background: var(--term-bg);
  color: var(--term-fg);
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  line-height: 1.7;
}

.json-view pre {
  margin: 0;
  color: var(--term-fg);
  tab-size: 2;
  white-space: pre;
}

.json-view.raw pre {
  white-space: pre-wrap;
  word-break: break-all;
}

.json-token--key {
  color: var(--info);
}

.json-token--string {
  color: var(--ok);
}

.json-token--number {
  color: var(--warn);
}

.json-token--boolean {
  color: var(--release);
}

.json-token--null {
  color: var(--fg-faint);
}

.diff-view {
  display: block;
  white-space: pre;
  font-family: var(--font-mono);
  font-size: var(--text-sm);
  line-height: 1.6;
}

.diff-line--added {
  color: var(--color-success);
}

.diff-line--removed {
  color: var(--color-destructive);
}

.diff-line--context {
  color: var(--fg-muted);
}

@media (max-width: 768px) {
  .inspect-target {
    width: 100%;
  }

  .runtime-copy {
    flex: 1;
  }
}
</style>
