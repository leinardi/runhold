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

<!-- Removing a Swarm service, from its detail page or its card: one destructive preflight, so the
     two entry points can never describe the same removal differently. -->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Trash2 } from '@lucide/vue'
import ConfirmDialog from './ConfirmDialog.vue'
import type { ConfirmBlock, PreflightRows } from './types'
import { joinNames } from '@/lib/punctuation'

const props = withDefaults(defineProps<{
  open: boolean
  name: string
  taskCount: number
  nodes?: string[]
  /** When the most recent task started, already relative ("3 hours ago"). */
  lastSeen?: string | null
  /** The service belongs to a stack, whose namespace label it carries. */
  inStack?: boolean
  /** The service carries runhold.prune.protect: removal is blocked unless overridden. */
  protected?: boolean
  /** Offers the admin override on a protected removal. */
  canOverride?: boolean
  /** A hard block, which nothing in the dialog clears. */
  blocked?: ConfirmBlock | null
}>(), {
  nodes: () => [],
  lastSeen: null,
  inStack: false,
  protected: false,
  canOverride: false,
  blocked: null,
})

const emit = defineEmits<{
  confirm: [overridden: boolean]
  cancel: []
}>()

const { t } = useI18n()

const preflight = computed<PreflightRows>(() => {
  const labels = [
    props.inStack ? 'com.docker.stack.namespace' : null,
    props.protected ? 'runhold.prune.protect=true' : null,
  ].filter((label): label is string => !!label)

  return {
    usedBy: props.nodes.length
      ? t('workloads.dialog.remove.usedBy', { tasks: props.taskCount, nodes: joinNames(props.nodes) }, props.taskCount)
      : t('workloads.dialog.remove.usedByNoNodes', { tasks: props.taskCount }, props.taskCount),
    protectedLabels: labels.length ? joinNames(labels) : '—',
    lastSeen: props.lastSeen ? t('workloads.dialog.remove.lastSeen', { relative: props.lastSeen }) : undefined,
    willHappen: t('workloads.dialog.remove.willHappen'),
  }
})

const protectBlock = computed<ConfirmBlock | null>(() => (props.protected
  ? { reason: t('dialogs.confirm.protect.reason'), remedy: t('dialogs.confirm.protect.remedy') }
  : null))
const override = computed(() => (props.protected && props.canOverride
  ? { label: t('dialogs.confirm.removal.overrideLabel'), detail: t('dialogs.confirm.removal.overrideDescription') }
  : null))
</script>

<template>
  <ConfirmDialog
    :open="open"
    kind="danger"
    :icon="Trash2"
    :title="t('workloads.dialog.remove.title', { name })"
    :description="t('workloads.dialog.remove.body', { name })"
    :confirm-label="t('workloads.dialog.remove.confirm')"
    :preflight="preflight"
    :blocked="blocked"
    :protect-block="protectBlock"
    :override="override"
    scope="swarm"
    @confirm="(overridden) => emit('confirm', overridden)"
    @cancel="emit('cancel')"
  />
</template>
