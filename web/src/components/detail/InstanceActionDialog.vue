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
  The confirmation for an instance action, one instance or all of them. Worded as the same action
  on a container is: a restart is a primary confirm, a stop or a remove a destructive preflight.

  A whole-workload run is a loop in the browser, so the confirmation lists the targets in the order
  they will be acted on, says nothing is rolled back, and says closing the tab stops it — rather
  than implying Runhold will finish the job on its own.
-->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RotateCw, Square, Trash2 } from '@lucide/vue'
import type { InstanceTarget } from '@/lib/instanceRun'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import PreflightRow from '@/components/confirm/PreflightRow.vue'
import type { ConfirmBlock, ConfirmStep } from '@/components/confirm/types'

export type InstanceAction = 'restart' | 'stop' | 'remove'

export interface InstanceRequest {
  action: InstanceAction
  scope: 'one' | 'all'
  /** What the confirmation names: one instance, or the workload. */
  subject: string
  targets: InstanceTarget[]
}

const props = withDefaults(defineProps<{
  request: InstanceRequest | null
  /** Compose instances are declared elsewhere, which changes what stopping or removing one means. */
  isCompose: boolean
  /** Why members of a whole-workload run are ineligible: a hard block nothing here clears. */
  blockedReason?: string | null
  /** The one instance a single remove targets carries runhold.prune.protect. */
  protected?: boolean
  canOverride?: boolean
  confirmLabel: string
}>(), {
  blockedReason: null,
  protected: false,
  canOverride: false,
})

const emit = defineEmits<{
  confirm: [overridden: boolean]
  cancel: []
}>()

const { t } = useI18n()

const action = computed(() => props.request?.action ?? 'restart')
const isAll = computed(() => props.request?.scope === 'all')
const subject = computed(() => props.request?.subject ?? '')
const count = computed(() => props.request?.targets.length ?? 0)
const names = computed(() => (props.request?.targets ?? []).map((target) => target.name).join(', '))

const icon = computed(() => {
  if (action.value === 'restart') return RotateCw

  return action.value === 'stop' ? Square : Trash2
})

// Written out per case rather than looked up by key: a dynamic message key cannot be checked
// against the catalog.
const title = computed(() => {
  if (isAll.value) {
    if (action.value === 'restart') {
      return t('workloads.instances.confirm.titleAll.restart', { count: count.value, name: subject.value }, count.value)
    }
    if (action.value === 'stop') {
      return t('workloads.instances.confirm.titleAll.stop', { count: count.value, name: subject.value }, count.value)
    }

    return t('workloads.instances.confirm.titleAll.remove', { count: count.value, name: subject.value }, count.value)
  }
  if (action.value === 'restart') return t('containers.dialog.restart.title', { name: subject.value })
  if (action.value === 'stop') return t('containers.dialog.stop.title', { name: subject.value })

  return t('containers.dialog.remove.title', { name: subject.value })
})

// A standalone container is its own workload, so there are no other instances to leave untouched,
// and its restart reads as the container's own confirmation does (QA-100).
const description = computed(() => {
  if (isAll.value) return t('workloads.instances.confirm.description', { count: count.value })
  if (props.isCompose) return t('workloads.instances.confirm.descriptionOne')

  return action.value === 'restart'
    ? t('containers.dialog.restart.bodyStandalone')
    : t('workloads.instances.confirm.descriptionStandalone')
})

// What a stop or a remove leaves behind, by what declared the instances — the same sentences the
// container's own confirmation uses, so the two never describe one container differently.
const outcome = computed(() => {
  if (action.value === 'stop') {
    return props.isCompose
      ? t('containers.dialog.stop.willHappenCompose')
      : t('containers.dialog.stop.willHappenStandalone')
  }
  if (action.value === 'remove') {
    return props.isCompose
      ? t('containers.dialog.remove.willHappenCompose')
      : t('containers.dialog.remove.willHappenStandalone')
  }

  return null
})

// Stated, not implied: the run's order, that nothing is undone, and (in the note) that it lives in
// this tab.
const runFacts = computed(() => (isAll.value
  ? [t('workloads.instances.confirm.sequential'), t('workloads.instances.confirm.noRollback')]
  : []))

const willHappen = computed(() => [outcome.value, ...runFacts.value].filter((line) => !!line).join(' '))

// A restart has no preflight, so its account is a step list instead.
const steps = computed<ConfirmStep[] | null>(() => {
  if (action.value !== 'restart') return null

  return [
    { lead: t('workloads.instances.confirm.targetsLead'), text: names.value },
    ...runFacts.value.map((text) => ({ text })),
  ]
})

const blocked = computed<ConfirmBlock | null>(() => (props.blockedReason
  ? { reason: props.blockedReason, remedy: t('workloads.instances.blocked') }
  : null))
const isProtectedRemove = computed(() => action.value === 'remove' && !isAll.value && props.protected)
const protectBlock = computed<ConfirmBlock | null>(() => (isProtectedRemove.value
  ? { reason: t('dialogs.confirm.protect.reason'), remedy: t('dialogs.confirm.protect.remedy') }
  : null))
const override = computed(() => (isProtectedRemove.value && props.canOverride
  ? { label: t('dialogs.confirm.removal.overrideLabel'), detail: t('dialogs.confirm.removal.overrideDescription') }
  : null))
</script>

<template>
  <ConfirmDialog
    :open="!!request"
    :kind="action === 'restart' ? 'primary' : 'danger'"
    :icon="icon"
    :title="title"
    :description="description"
    :confirm-label="confirmLabel"
    :steps="steps"
    :blocked="blocked"
    :protect-block="protectBlock"
    :override="override"
    :note="isAll ? t('workloads.instances.confirm.transient') : undefined"
    :scope="isCompose ? 'runtime' : 'standalone'"
    @confirm="(overridden) => emit('confirm', overridden)"
    @cancel="emit('cancel')"
  >
    <template
      v-if="action !== 'restart'"
      #preflight
    >
      <PreflightRow
        :label="t('workloads.instances.confirm.targetsLabel')"
        :value="names"
      />
      <PreflightRow
        :label="t('dialogs.confirm.preflight.willHappen')"
        :value="willHappen"
      />
    </template>
  </ConfirmDialog>
</template>
