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
  Restart, stop and remove for one container, worded by what owns it (actions-and-edge-cases.md §
  Ownership-aware actions). A Swarm task's actions stay available but carry a warn note steering to
  the service-level action, because Swarm recreates the task straight away; a Compose container may
  be recreated on the next apply; a standalone one is acted on directly and nothing brings it back.
-->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RotateCw, Square, Trash2 } from '@lucide/vue'
import type { Container } from '@/api/containers'
import { formatRelative } from '@/composables/useTimeFormat'
import { ownerType } from '@/components/detail/ownerType'
import ConfirmDialog from './ConfirmDialog.vue'
import type { ConfirmBlock, PreflightRows } from './types'
import { joinNames } from '@/lib/punctuation'

export type ContainerAction = 'restart' | 'stop' | 'remove'

const props = withDefaults(defineProps<{
  open: boolean
  action: ContainerAction
  container: Container | null
  /** The owning service (Swarm) or Compose service — named in the body and the steer. */
  workloadName?: string | null
  nodeName?: string | null
  /** The container carries runhold.prune.protect: removal is blocked unless overridden. */
  protected?: boolean
  /** Offers the admin override on a protected removal. */
  canOverride?: boolean
  /** A hard block on removal, which nothing in the dialog clears. */
  blocked?: ConfirmBlock | null
}>(), {
  workloadName: null,
  nodeName: null,
  protected: false,
  canOverride: false,
  blocked: null,
})

const emit = defineEmits<{
  confirm: [overridden: boolean]
  cancel: []
}>()

const { t } = useI18n()

const owner = computed(() => (props.container ? ownerType(props.container) : 'Standalone'))
const isSwarm = computed(() => owner.value === 'Swarm')
const name = computed(() => props.container?.name ?? '')
const service = computed(() => props.workloadName ?? props.container?.composeService ?? name.value)

const title = computed(() => {
  if (props.action === 'restart') return t('containers.dialog.restart.title', { name: name.value })
  if (props.action === 'stop') return t('containers.dialog.stop.title', { name: name.value })

  return t('containers.dialog.remove.title', { name: name.value })
})

const description = computed(() => {
  if (props.action === 'restart') {
    if (isSwarm.value) return t('containers.dialog.restart.bodySwarm', { service: service.value })

    return owner.value === 'Compose'
      ? t('containers.dialog.restart.bodyCompose')
      : t('containers.dialog.restart.bodyStandalone')
  }
  if (props.action === 'stop') {
    return isSwarm.value
      ? t('containers.dialog.stop.bodySwarm', { service: service.value })
      : t('containers.dialog.stop.body', { name: name.value })
  }

  return isSwarm.value
    ? t('containers.dialog.remove.bodySwarm', { name: name.value })
    : t('containers.dialog.remove.body', { name: name.value })
})

const confirmLabel = computed(() => {
  if (props.action === 'restart') return t('containers.dialog.restart.confirm')
  if (props.action === 'stop') return t('containers.dialog.stop.confirm')

  return t('containers.dialog.remove.confirm')
})

const icon = computed(() => {
  if (props.action === 'restart') return RotateCw

  return props.action === 'stop' ? Square : Trash2
})

// The discouraged steer, Swarm tasks only: the lead says how wrong it usually is, the rest what to
// do instead.
const note = computed(() => {
  if (!isSwarm.value) return null
  if (props.action === 'restart') {
    return {
      lead: t('containers.dialog.restart.noteLead'),
      text: t('containers.dialog.restart.note', { service: service.value }),
    }
  }
  if (props.action === 'stop') {
    return {
      lead: t('containers.dialog.stop.noteLead'),
      text: t('containers.dialog.stop.note', { service: service.value }),
    }
  }

  return { lead: t('containers.dialog.remove.noteLead'), text: t('containers.dialog.remove.note') }
})

const ownerLabel = computed(() => {
  if (owner.value === 'Swarm') return 'com.docker.swarm.service.name'

  return owner.value === 'Compose' ? 'com.docker.compose.project' : null
})

// A standalone container is its own workload: naming it under "Used by" reads as the container
// using itself, so it keeps only its node, which still tells two same-named containers apart.
const usedBy = computed(() => {
  if (owner.value === 'Standalone' || props.workloadName === name.value) {
    return props.nodeName ? t('containers.dialog.usedByNode', { node: props.nodeName }) : undefined
  }
  if (props.workloadName && props.nodeName) {
    return t('containers.dialog.usedBy', { workload: props.workloadName, node: props.nodeName })
  }
  if (props.nodeName) return t('containers.dialog.usedByNode', { node: props.nodeName })

  return props.workloadName ?? undefined
})

const lastSeen = computed(() => {
  if (props.container?.status === 'running') return t('containers.dialog.lastSeenRunning')
  // Stop is offered on a paused container too (QA-197): it is live, not last seen when it started.
  if (props.container?.status === 'paused') return t('containers.dialog.lastSeenPaused')
  const started = props.container?.startedAt

  return started ? t('containers.dialog.lastSeenStarted', { relative: formatRelative(started) }) : undefined
})

const willHappen = computed(() => {
  if (props.action === 'stop') {
    if (isSwarm.value) return t('containers.dialog.stop.willHappenSwarm')

    return owner.value === 'Compose'
      ? t('containers.dialog.stop.willHappenCompose')
      : t('containers.dialog.stop.willHappenStandalone')
  }
  if (isSwarm.value) return t('containers.dialog.remove.willHappenSwarm')

  return owner.value === 'Compose'
    ? t('containers.dialog.remove.willHappenCompose')
    : t('containers.dialog.remove.willHappenStandalone')
})

const isRemoveProtected = computed(() => props.action === 'remove' && props.protected)

// A restart recreates nothing an operator loses, so it is a plain confirm with no preflight.
const preflight = computed<PreflightRows | null>(() => {
  if (props.action === 'restart') return null
  const labels = [ownerLabel.value, isRemoveProtected.value ? 'runhold.prune.protect=true' : null]
    .filter((label): label is string => !!label)

  return {
    usedBy: usedBy.value,
    protectedLabels: labels.length ? joinNames(labels) : '—',
    lastSeen: lastSeen.value,
    willHappen: willHappen.value,
  }
})

const protectBlock = computed<ConfirmBlock | null>(() => (isRemoveProtected.value
  ? { reason: t('dialogs.confirm.protect.reason'), remedy: t('dialogs.confirm.protect.remedy') }
  : null))
const override = computed(() => (isRemoveProtected.value && props.canOverride
  ? { label: t('dialogs.confirm.removal.overrideLabel'), detail: t('dialogs.confirm.removal.overrideDescription') }
  : null))
</script>

<template>
  <ConfirmDialog
    :open="open"
    :kind="action === 'restart' ? 'primary' : 'danger'"
    :icon="icon"
    :title="title"
    :description="description"
    :confirm-label="confirmLabel"
    :preflight="preflight"
    :blocked="action === 'remove' ? blocked : null"
    :protect-block="protectBlock"
    :override="override"
    note-kind="warn"
    :scope="owner === 'Standalone' ? 'standalone' : 'runtime'"
    @confirm="(overridden) => emit('confirm', overridden)"
    @cancel="emit('cancel')"
  >
    <template
      v-if="note"
      #note
    >
      <b>{{ note.lead }}</b>{{ ' ' }}{{ note.text }}
    </template>
  </ConfirmDialog>
</template>
