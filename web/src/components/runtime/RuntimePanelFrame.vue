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
  -->

<!--
  RuntimePanelFrame — the chrome every runtime panel shares: the docked section, its resize edge,
  the header with its tabs, full-screen toggle and close, and the keys that drive them
  (docs/features/ui/panels-and-overlays.md § Runtime Panel). The body is the slot; what it shows is
  RuntimePanel's or ResourcePanel's business.

  Non-modal on purpose: the panel pushes the page rather than covering it, so there is no Dialog, no
  scrim and no aria-modal. It is a complementary region the page stays usable beside.
-->

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { Maximize2, Minimize2, X } from '@lucide/vue'
import { useShortcutContext } from '@/composables/useShortcutContext'
import { RUNTIME_PANEL_ATTR } from '@/composables/useRuntimePanel'
import { PANEL_HEIGHT_MIN, PANEL_SPLIT_MIN, useRuntimePanelGeometry } from '@/composables/useRuntimePanelGeometry'
import { isTypingTarget } from '@/lib/shortcuts'

type ShortcutActions = Parameters<ReturnType<typeof useShortcutContext>['registerActions']>[0]

const props = defineProps<{
  title: string
  subtitle?: string | null
  leadIcon: Component
  /** The box the page and the panel share; the panel's height is clamped against it. */
  workspace: HTMLElement | null
  /** The panel body's letter keys, for as long as the panel is open. */
  shortcutActions?: ShortcutActions | null
}>()

const emit = defineEmits<{ close: [] }>()

const { t } = useI18n()
const shortcuts = useShortcutContext()

const section = ref<HTMLElement | null>(null)
const noteId = useId()
const chosenFull = ref(false)

const { applied, maxHeight, forcedFull, forcedReason, dragging, startDrag, onHandleKey, reset } =
  useRuntimePanelGeometry(() => props.workspace)

const isFull = computed(() => chosenFull.value || forcedFull.value)

const forcedShort = computed(() =>
  forcedReason.value === 'phone' ? t('drawer.header.forcedFull.phone') : t('drawer.header.forcedFull.short'),
)
const forcedWhy = computed(() =>
  forcedReason.value === 'phone'
    ? t('drawer.header.forcedFull.phoneReason')
    : t('drawer.header.forcedFull.reason', { px: PANEL_SPLIT_MIN }),
)

function toggleFull() {
  // aria-disabled rather than disabled keeps the control focusable, so the reason can be read; the
  // click itself does nothing while there is no docked state to return to.
  if (forcedFull.value) return
  chosenFull.value = !chosenFull.value
}

// Esc exits a full screen the operator chose, then closes. A forced full screen is not a state the
// operator can leave, so there Esc closes at once. Captured at the window so the global Esc (which
// gives up a focused list row) does not also fire — but never while a dialog is up (the End session
// confirm owns its own Esc) or while typing, where Esc belongs to the field or the shell.
function onKeyDown(event: KeyboardEvent) {
  if (event.key !== 'Escape' || shortcuts.isDialogOpen() || isTypingTarget()) return

  event.preventDefault()
  event.stopPropagation()

  if (chosenFull.value && !forcedFull.value) chosenFull.value = false
  else emit('close')
}

const owner = () => section.value

// Registered with the panel surface so they outrank the page's for as long as the panel is open —
// including after the page re-registers its own on some reactive change behind it.
const releaseFullScreen = shortcuts.registerFullScreen(() => toggleFull(), { owner, surface: 'panel' })

let releaseActions: (() => void) | null = null

watch(() => props.shortcutActions, (actions) => {
  releaseActions?.()
  releaseActions = actions ? shortcuts.registerActions(actions, { owner, surface: 'panel' }) : null
}, { immediate: true })

onMounted(() => {
  window.addEventListener('keydown', onKeyDown, true)
  // Opening the panel moves focus to it (accessibility.md § Focus management) without scrolling the
  // page it has just pushed up.
  section.value?.focus({ preventScroll: true })
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown, true)
  releaseFullScreen()
  releaseActions?.()
})
</script>

<template>
  <section
    ref="section"
    role="complementary"
    :aria-label="t('drawer.panelAriaLabel', { title })"
    tabindex="-1"
    class="rpanel"
    :class="{ full: isFull, dragging }"
    :style="isFull ? undefined : { height: `${applied}px` }"
    v-bind="{ [RUNTIME_PANEL_ATTR]: '' }"
  >
    <!-- A focusable separator is the WAI-ARIA window-splitter widget, which is interactive; the rule's
         role table only knows the static, structural separator. -->
    <!-- eslint-disable-next-line vuejs-accessibility/no-static-element-interactions -->
    <div
      v-if="!isFull"
      class="rp-handle"
      role="separator"
      aria-orientation="horizontal"
      tabindex="0"
      :aria-label="t('drawer.handle.label')"
      :aria-valuenow="applied"
      :aria-valuemin="PANEL_HEIGHT_MIN"
      :aria-valuemax="maxHeight"
      :title="t('drawer.handle.title')"
      @pointerdown="startDrag"
      @keydown="onHandleKey"
      @dblclick="reset"
    >
      <span class="rp-grip" />
    </div>

    <div class="runtime-header">
      <component
        :is="leadIcon"
        :size="17"
        :stroke-width="1.75"
        class="runtime-header__icon"
        aria-hidden="true"
      />
      <div class="runtime-header__copy">
        <div
          class="runtime-header__title"
          :title="title"
        >
          {{ title }}
        </div>
        <div
          v-if="subtitle"
          class="runtime-header__subtitle"
          :title="subtitle"
        >
          {{ subtitle }}
        </div>
      </div>
      <div class="runtime-header__actions">
        <slot name="tabs" />
        <span
          v-if="forcedFull"
          :id="noteId"
          class="dh-note"
        >
          <Maximize2
            :size="12"
            aria-hidden="true"
          />
          {{ t('drawer.header.forcedFull.label') }}<span
            class="why"
            aria-hidden="true"
          > · {{ forcedShort }}</span>
          <span class="sr-only">{{ forcedWhy }}</span>
        </span>
        <button
          class="runtime-icon-btn runtime-icon-btn--full"
          :class="{ 'has-tip': forcedFull }"
          type="button"
          :aria-label="isFull ? t('drawer.header.exitFullScreen') : t('drawer.header.fullScreen')"
          :aria-pressed="isFull"
          :aria-disabled="forcedFull ? 'true' : undefined"
          :aria-describedby="forcedFull ? noteId : undefined"
          @click="toggleFull"
        >
          <component
            :is="isFull ? Minimize2 : Maximize2"
            :size="15"
            aria-hidden="true"
          />
          <span
            v-if="forcedFull"
            class="tip tip-end"
            aria-hidden="true"
          >{{ forcedWhy }}</span>
        </button>
        <button
          class="runtime-icon-btn"
          type="button"
          :aria-label="t('drawer.header.close')"
          @click="emit('close')"
        >
          <X
            :size="16"
            aria-hidden="true"
          />
        </button>
      </div>
    </div>

    <slot />
  </section>
</template>
