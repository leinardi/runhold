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

<!--
  The one alert dialog (components/layout.md § Alert dialogs; the kit's ConfirmModal in
  ui_kits/console/Overlays.jsx). Slot order is fixed: header → preflight → steps → note → scope →
  footer, and the variant follows from what the caller passes, never from where the button sits.

  Built on reka's Dialog rather than AlertDialog: AlertDialog forces role="alertdialog" and moves
  focus to Cancel itself, and a primary confirm needs role="dialog" with focus on its confirm.
-->
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogContent, DialogDescription, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { Info, ShieldCheck, TriangleAlert } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import ConfirmPreflight from './ConfirmPreflight.vue'
import { useFocusReturn } from '@/composables/useFocusReturn'
import {
  confirmVariant,
  type ConfirmBlock,
  type ConfirmKind,
  type ConfirmOverride,
  type ConfirmStep,
  type ConfirmVariant,
  type PreflightRows,
} from './types'

const props = withDefaults(defineProps<{
  open: boolean
  kind: ConfirmKind
  /** The verb glyph; the confirm button repeats it unless confirmIcon says otherwise. */
  icon: Component
  confirmIcon?: Component | null
  /** A question — "Verb object?". */
  title: string
  /** Plain text, and the fallback for the description slot, which carries markup when needed. */
  description: string
  /** Repeats the title's verb — never OK, Yes or Confirm. */
  confirmLabel: string
  wide?: boolean
  preflight?: PreflightRows | null
  /** A hard block — unsupported, in use, or safety unknown. Nothing in the dialog clears it. */
  blocked?: ConfirmBlock | null
  /** The runhold.prune.protect label. Only the override clears it. */
  protectBlock?: ConfirmBlock | null
  /** With a protect block, the admin's way past it; without one, an opt-in (prune). */
  override?: ConfirmOverride | null
  steps?: ConfirmStep[] | null
  stepsTitle?: string
  note?: string
  noteKind?: 'info' | 'warn'
  /** What the action leaves alone: Compose or IaC, a Swarm service's definition and stack, Runhold's own
   *  state, or — standalone — nothing declared. */
  scope?: 'runtime' | 'swarm' | 'runhold' | 'standalone'
}>(), {
  confirmIcon: null,
  wide: false,
  preflight: null,
  blocked: null,
  protectBlock: null,
  override: null,
  steps: null,
  stepsTitle: undefined,
  note: undefined,
  noteKind: 'info',
  scope: 'runtime',
})

const emit = defineEmits<{
  /** Whether the override was ticked — false whenever none was offered. */
  confirm: [overridden: boolean]
  cancel: []
}>()

const { t } = useI18n()
const hintId = useId()
const contentRef = ref<InstanceType<typeof DialogContent> | null>(null)
const focusReturn = useFocusReturn()

const isDanger = computed(() => props.kind === 'danger')

// A hard block wins over everything: no switch is offered, so ticking one can never enable a
// resource that is protected and also in use, unknown or unsupported.
const overrideOffered = computed(() => !!props.override && !props.blocked)
const overridden = ref(false)
const protectBlocks = computed(() => !!props.protectBlock && !(overrideOffered.value && overridden.value))
const effectiveBlocked = computed(() => !!props.blocked || protectBlocks.value)

const verdict = computed<'ok' | 'bad' | 'overridden'>(() => {
  if (effectiveBlocked.value) return 'bad'

  return props.protectBlock ? 'overridden' : 'ok'
})
// The hard reason first: it is the one nothing here can clear.
const verdictBlock = computed(() => props.blocked ?? (protectBlocks.value ? props.protectBlock : null))

// Whether a slot was passed is read in the template, never in a computed: slots are not reactive, so
// a computed would keep its first answer while the parent swaps a v-if'd slot in or out — a page
// reused for another container would show the last one's warn note, or lose its own.
const preflightFromProps = computed(() =>
  !!props.preflight || !!props.blocked || !!props.protectBlock || !!props.override)

function variantOf(hasPreflightSlot: boolean): ConfirmVariant {
  return confirmVariant(props.kind, preflightFromProps.value || hasPreflightSlot, !!props.steps?.length)
}

// Esc belongs to the dialog alone (keyboard-shortcuts.md): taken in the capture phase at the window
// and stopped there, so neither the runtime panel nor the page's own Esc handling also fires. Only
// while focus is in it, though: an overlay opened over it (the `?` overlay, a menu) holds focus and
// takes its own Escape, and closing the confirmation under it would answer a question the operator
// cannot see (QA-167). Focus, not document order, says which layer is on top: a teleport mounted
// at startup sits before one a page mounted later, whatever opened last.
function onWindowKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  const root = contentRef.value?.$el as HTMLElement | undefined
  const active = document.activeElement
  if (root && active && active !== document.body && !root.contains(active)) return
  event.stopPropagation()
  emit('cancel')
}

// The override must never survive a close: the next open, even of the same action, starts unset.
watch(() => props.open, (isOpen) => {
  if (isOpen) {
    overridden.value = false
    // Before the dialog takes focus, so what is focused now is the opener.
    focusReturn.capture()
    window.addEventListener('keydown', onWindowKeydown, true)
  } else {
    window.removeEventListener('keydown', onWindowKeydown, true)
  }
}, { immediate: true })

onBeforeUnmount(() => window.removeEventListener('keydown', onWindowKeydown, true))

// Danger focuses Cancel so a stray Enter never destroys; primary focuses its confirm.
function onOpenAutoFocus(event: Event) {
  event.preventDefault()
  const root = contentRef.value?.$el as HTMLElement | undefined
  root?.querySelector<HTMLElement>('[data-autofocus]')?.focus()
}

function onConfirm() {
  if (effectiveBlocked.value) return
  emit('confirm', overrideOffered.value && overridden.value)
}
</script>

<template>
  <DialogRoot :open="open">
    <DialogPortal>
      <div
        v-if="open"
        class="modal-wrap"
      >
        <!-- Cancels for every variant: nothing is lost, the override resets on the next open. -->
        <div
          class="scrim"
          aria-hidden="true"
          @click="emit('cancel')"
        />
        <DialogContent
          ref="contentRef"
          :class="['modal', { wide }]"
          :role="isDanger ? 'alertdialog' : 'dialog'"
          aria-modal="true"
          :data-variant="variantOf(!!$slots.preflight)"
          @open-auto-focus="onOpenAutoFocus"
          @close-auto-focus="focusReturn.onCloseAutoFocus"
          @escape-key-down.prevent
          @interact-outside.prevent
        >
          <div class="mh">
            <div :class="['mi', kind]">
              <component
                :is="icon"
                :size="19"
                :stroke-width="1.75"
                aria-hidden="true"
              />
            </div>
            <div>
              <DialogTitle class="mt">
                {{ title }}
              </DialogTitle>
              <DialogDescription
                as="div"
                class="md"
              >
                <slot name="description">
                  {{ description }}
                </slot>
              </DialogDescription>
            </div>
          </div>

          <ConfirmPreflight
            v-if="preflightFromProps || $slots.preflight"
            v-model:overridden="overridden"
            :rows="preflight"
            :verdict="verdict"
            :reason="verdictBlock?.reason"
            :remedy="verdictBlock?.remedy"
            :override="overrideOffered ? override : null"
          >
            <template
              v-if="$slots.preflight"
              #default
            >
              <slot name="preflight" />
            </template>
          </ConfirmPreflight>

          <div
            v-if="steps?.length"
            class="md-steps"
          >
            <div class="md-steps-k">
              {{ stepsTitle ?? t('dialogs.confirm.preflight.willHappen') }}
            </div>
            <ul>
              <li
                v-for="(step, idx) in steps"
                :key="idx"
              >
                <template v-if="step.lead">
                  <b>{{ step.lead }}</b>{{ ' ' }}
                </template>{{ step.text }}
              </li>
            </ul>
          </div>

          <div
            v-if="note || $slots.note"
            :class="['md-note', { warn: noteKind === 'warn' }]"
          >
            <TriangleAlert
              v-if="noteKind === 'warn'"
              :size="14"
              aria-hidden="true"
            />
            <Info
              v-else
              :size="14"
              aria-hidden="true"
            />
            <span><slot name="note">{{ note }}</slot></span>
          </div>

          <div class="scope">
            <span class="ico">
              <ShieldCheck
                :size="14"
                aria-hidden="true"
              />
            </span>
            <template v-if="scope === 'runhold'">
              {{ t('dialogs.confirm.scopeLine.runhold') }}
            </template>
            <template v-else-if="scope === 'swarm'">
              {{ t('dialogs.confirm.scopeLine.swarm') }}
            </template>
            <template v-else-if="scope === 'standalone'">
              {{ t('dialogs.confirm.scopeLine.standalone') }}
            </template>
            <template v-else>
              {{ t('dialogs.confirm.scopeLine.runtime') }}
            </template>
          </div>

          <div class="mf">
            <span
              v-if="effectiveBlocked"
              :id="hintId"
              class="mf-hint"
            >
              {{ overrideOffered ? t('dialogs.confirm.hint.override') : t('dialogs.confirm.hint.resolve') }}
            </span>
            <Button
              variant="secondary"
              :data-autofocus="isDanger ? '' : undefined"
              @click="emit('cancel')"
            >
              {{ t('dialogs.confirm.cancel') }}
            </Button>
            <Button
              :variant="isDanger ? 'danger-solid' : 'default'"
              :data-autofocus="isDanger ? undefined : ''"
              :aria-disabled="effectiveBlocked || undefined"
              :aria-describedby="effectiveBlocked ? hintId : undefined"
              @click="onConfirm"
            >
              <component
                :is="confirmIcon ?? icon"
                :size="14"
                class="mf-icon"
                aria-hidden="true"
              />
              {{ confirmLabel }}
            </Button>
          </div>
        </DialogContent>
      </div>
    </DialogPortal>
  </DialogRoot>
</template>
