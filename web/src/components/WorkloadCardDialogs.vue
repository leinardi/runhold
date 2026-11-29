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

<!-- The confirmations a workload card opens: the same dialogs the detail page uses, so a mutation
     started from the grid is previewed exactly as one started from the page. -->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RotateCw } from '@lucide/vue'
import type { Workload } from '@/api/workloads'
import type { WorkloadCardDialog } from '@/composables/useWorkloadCardActions'
import { useSession } from '@/composables/useSession'
import ConfirmDialog from './confirm/ConfirmDialog.vue'
import ServiceRemoveDialog from './confirm/ServiceRemoveDialog.vue'
import ComposeRefreshDialog from './ComposeRefreshDialog.vue'
import DigestRefreshDialog, { type DigestRefreshTarget } from './DigestRefreshDialog.vue'

const props = defineProps<{
  workload: Workload
}>()

const dialog = defineModel<WorkloadCardDialog | null>('dialog', { required: true })

const emit = defineEmits<{
  restart: []
  remove: [override: boolean]
  refresh: [force: boolean]
}>()

const { t } = useI18n()
const { isAdmin } = useSession()

// A Swarm workload is its service, under the projection's names for the same facts.
const refreshTarget = computed<DigestRefreshTarget>(() => ({
  name: props.workload.name,
  replicasDesired: props.workload.replicasDesired,
  replicasRunning: props.workload.replicasRunning,
  remoteDigest: props.workload.remoteDigest,
  imageDigest: props.workload.imageDigest,
  stackName: props.workload.project,
  reason: props.workload.updateReason,
  imageRef: props.workload.imageRef,
  updateState: props.workload.updateState,
}))

function close() {
  dialog.value = null
}
</script>

<template>
  <ConfirmDialog
    :open="dialog === 'restart'"
    kind="primary"
    :icon="RotateCw"
    :title="t('workloads.dialog.restart.title', { name: workload.name })"
    :description="t('workloads.dialog.restart.body')"
    :confirm-label="t('workloads.dialog.restart.confirm')"
    scope="swarm"
    @confirm="emit('restart')"
    @cancel="close"
  />

  <ServiceRemoveDialog
    :open="dialog === 'remove'"
    :name="workload.name"
    :task-count="workload.replicasRunning ?? 0"
    :nodes="workload.nodes"
    :in-stack="!!workload.project"
    :protected="workload.protected"
    :can-override="isAdmin"
    @confirm="(override: boolean) => emit('remove', override)"
    @cancel="close"
  />

  <DigestRefreshDialog
    :open="dialog === 'refresh'"
    :service="refreshTarget"
    :node-names="workload.nodes"
    @confirm="emit('refresh', false)"
    @cancel="close"
  />

  <DigestRefreshDialog
    :open="dialog === 'forceRefresh'"
    :service="refreshTarget"
    :node-names="workload.nodes"
    force
    @confirm="emit('refresh', true)"
    @cancel="close"
  />

  <ComposeRefreshDialog
    :open="dialog === 'composeRefresh'"
    :workload="workload"
    @confirm="emit('refresh', false)"
    @cancel="close"
  />
</template>
