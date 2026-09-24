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
import { computed, ref, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { ShieldAlert, AlertTriangle, ArrowRight, Info } from '@lucide/vue'
import ConfirmConsequences from '@/components/confirm/ConfirmConsequences.vue'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from '@/components/ui/alert-dialog'
import { Switch } from '@/components/ui/switch'

const props = withDefaults(defineProps<{
  open: boolean
  title: string
  /** Plain text, and the fallback for the description slot, which carries markup when it is needed. */
  description: string
  confirmLabel?: string
  protected?: boolean
  /**
   * Non-destructive confirms (e.g. triggering a maintenance job) set this false. Default true.
   *
   * Nullable, and defaulted explicitly, because Vue casts an absent Boolean-typed prop to false:
   * with a plain optional boolean every caller that simply omitted it — which is most of them,
   * including container removal — silently got the non-dangerous dialog it never asked for.
   */
  danger?: boolean | null
  diff?: { ref: string; from: string; to: string }
  usedBy?: Array<{ id: string; label: string; href?: string }> | null
  lastSeenUsed?: { timestamp: string; relative: string } | null
  whatWillHappen?: Array<{ kind: 'info' | 'warning' | 'destructive'; text: string }> | null
  /** Presence of both renders an off-by-default opt-in switch (e.g. prune's protect override). */
  optInLabel?: string
  optInDescription?: string
  /**
   * A hard block: Runhold does not support removing this resource at all (plugin driver, global
   * scope, one of Docker's predefined networks). Distinct from `protected`, which an admin may
   * override — no switch clears this one, so the confirm stays disabled and the reason is shown
   * verbatim as the server phrased it.
   */
  blockedReason?: string | null
  /**
   * Where the action lands. `cluster` means every node sees it (an overlay network, a Swarm config
   * or secret); `node` means one machine, named in `scopeNode`. The distinction is the difference
   * between "this is gone everywhere" and "this is gone here", which an operator cannot infer from
   * the resource's name.
   */
  scope?: 'cluster' | 'node'
  scopeNode?: string
  /** Adds the "IaC may recreate this" line — true for anything a deployment declares. */
  mayBeRecreated?: boolean
  /** The wide modal, for a body that is an account (steps and a note) rather than a sentence. */
  wide?: boolean
  /** Replaces the header icon. A blocked action keeps the shield: that it is blocked comes first. */
  icon?: Component | null
  confirmIcon?: Component | null
  stepsTitle?: string
  /** What happens, in order. A lead is set in bold before its text — markup without v-html. */
  steps?: Array<{ lead?: string; text: string }> | null
}>(), {
  // Every optional prop is defaulted explicitly rather than left implicit: the reason danger needed
  // one at all is that Vue casts an absent Boolean-typed prop to false.
  confirmLabel: undefined,
  danger: null,
  diff: undefined,
  usedBy: null,
  lastSeenUsed: null,
  whatWillHappen: null,
  optInLabel: undefined,
  optInDescription: undefined,
  blockedReason: null,
  scope: undefined,
  scopeNode: undefined,
  icon: null,
  confirmIcon: null,
  stepsTitle: undefined,
  steps: null,
})

const emit = defineEmits<{
  confirm: [optIn: boolean]
  cancel: []
}>()

const { t } = useI18n()
const isDanger = computed(() => props.danger !== false)
const showOptIn = computed(() => !!props.optInLabel && !!props.optInDescription)
const optIn = ref(false)

// A protected resource is blocked unless the dialog offers an override switch and the operator
// turns it on. Without the switch the label is simply a block, which is what a viewer sees.
const protectedBlocks = computed(() => props.protected === true && !(showOptIn.value && optIn.value))

// Unsupported removal is not overridable by anyone: no switch, no admin role, nothing clears it.
const isUnsupported = computed(() => !!props.blockedReason)

const isBlocked = computed(() => isUnsupported.value || protectedBlocks.value)

const headerIcon = computed(() => {
  if (isBlocked.value) return { is: ShieldAlert, tone: 'danger' }

  return { is: props.icon ?? (isDanger.value ? AlertTriangle : Info), tone: isDanger.value ? 'warn' : 'info' }
})

// The opt-in must never survive a close — the next open (even for the same action) starts unset.
watch(() => props.open, (isOpen) => {
  if (isOpen) optIn.value = false
})
</script>

<template>
  <AlertDialog
    :open="open"
    @update:open="(v) => !v && emit('cancel')"
  >
    <AlertDialogContent
      class="dialog-content gap-4"
      :class="{ 'confirm--wide': wide }"
    >
      <AlertDialogHeader class="gap-3">
        <div class="flex items-center gap-3">
          <component
            :is="headerIcon.is"
            :class="['shrink-0', `dialog-icon--${headerIcon.tone}`]"
            :size="20"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          <AlertDialogTitle>{{ title }}</AlertDialogTitle>
        </div>
        <AlertDialogDescription>
          <slot name="description">
            {{ description }}
          </slot>
        </AlertDialogDescription>
      </AlertDialogHeader>

      <div
        v-if="steps?.length"
        class="md-steps"
      >
        <div class="md-steps-k">
          {{ stepsTitle ?? t('dialogs.confirm.whatWillHappen.title') }}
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

      <!-- Same shape as the digest-refresh preflight: two labelled rows on the shared grid, not a
           single from-arrow-to line that lines up with nothing around it. -->
      <div
        v-if="diff"
        class="preflight"
      >
        <div class="pf-diff">
          <div class="digline">
            <span class="tag">{{ t('dialogs.digestRefresh.running') }}</span>
            <code class="hash declared">{{ diff.from }}</code>
          </div>
          <div class="digline">
            <span class="tag">
              {{ t('dialogs.digestRefresh.resolved') }}
              <span
                class="arrow"
                aria-hidden="true"
              >
                <ArrowRight :size="14" />
              </span>
            </span>
            <code class="hash diff">{{ diff.to }}</code>
          </div>
          <p class="pf-diff-ref">
            {{ diff.ref }}
          </p>
        </div>
      </div>

      <div
        v-if="usedBy?.length"
        class="pf-meta-section"
      >
        <p class="pf-meta-title">
          {{ t('dialogs.confirm.usedBy.title') }}
        </p>
        <ul class="pf-used-by">
          <li
            v-for="item in usedBy"
            :key="item.id"
          >
            <a
              v-if="item.href"
              :href="item.href"
              class="pf-link"
            >{{ item.label }}</a>
            <span v-else>{{ item.label }}</span>
          </li>
        </ul>
      </div>

      <div
        v-if="lastSeenUsed"
        class="pf-meta-section"
      >
        <p class="pf-meta-title">
          {{ t('dialogs.confirm.lastSeen.title') }}
        </p>
        <span class="pf-meta-value">{{ lastSeenUsed.relative }}</span>
      </div>

      <ConfirmConsequences
        :what-will-happen="whatWillHappen"
        :scope="scope"
        :scope-node="scopeNode"
        :may-be-recreated="mayBeRecreated"
        :show-iac-note="!isBlocked"
      >
        <div
          v-if="showOptIn"
          class="opt-in-row"
        >
          <Switch
            id="confirm-opt-in"
            v-model="optIn"
          />
          <label
            for="confirm-opt-in"
            class="opt-in-copy"
          >
            <span class="opt-in-label">{{ optInLabel }}</span>
            <span class="opt-in-desc">{{ optInDescription }}</span>
          </label>
        </div>

        <div
          v-if="isUnsupported"
          class="block-notice"
        >
          <ShieldAlert
            :size="14"
            :stroke-width="2"
            aria-hidden="true"
          />
          <span>{{ blockedReason }}</span>
        </div>

        <div
          v-else-if="protectedBlocks"
          class="block-notice"
        >
          <ShieldAlert
            :size="14"
            :stroke-width="2"
            aria-hidden="true"
          />
          <i18n-t
            v-if="showOptIn"
            keypath="dialogs.confirm.protectedOverridable"
            tag="span"
            scope="global"
          >
            <template #label>
              <code>runhold.prune.protect=true</code>
            </template>
          </i18n-t>
          <i18n-t
            v-else
            keypath="dialogs.confirm.protectedNotice"
            tag="span"
            scope="global"
          >
            <template #label>
              <code>runhold.prune.protect=true</code>
            </template>
          </i18n-t>
        </div>

        <div
          v-if="$slots.note"
          class="md-note"
        >
          <Info
            :size="14"
            aria-hidden="true"
          />
          <span><slot name="note" /></span>
        </div>
      </ConfirmConsequences>

      <AlertDialogFooter>
        <AlertDialogCancel @click="emit('cancel')">
          {{ t('dialogs.confirm.cancel') }}
        </AlertDialogCancel>
        <AlertDialogAction
          :disabled="isBlocked"
          :variant="isDanger ? 'danger-solid' : 'default'"
          @click="!isBlocked && emit('confirm', optIn)"
        >
          <component
            :is="confirmIcon"
            v-if="confirmIcon"
            :size="14"
            aria-hidden="true"
          />
          {{ confirmLabel ?? t('dialogs.confirm.confirm') }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<style scoped>
.dialog-icon--danger {
  color: var(--danger);
}

.dialog-icon--warn {
  color: var(--warn);
}

.dialog-icon--info {
  color: var(--info);
}

.pf-meta-value {
  font-size: var(--text-sm);
  color: var(--fg-primary);
}

.pf-used-by {
  list-style: none;
  padding: 0;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.pf-used-by li {
  font-size: var(--text-sm);
}

.pf-link {
  color: var(--action-primary);
  text-decoration: none;
}

.pf-link:hover {
  text-decoration: underline;
}

.opt-in-row {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-md);
  padding: var(--space-3);
}

.opt-in-copy {
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
  cursor: pointer;
}

.opt-in-label {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.opt-in-desc {
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

.block-notice {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
  background: var(--danger-bg);
  border: 1px solid var(--danger-border);
  border-radius: var(--radius-md);
  padding: var(--space-3);
  font-size: var(--text-sm);
  color: var(--danger);
}
</style>
