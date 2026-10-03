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
  - "Run now", as its confirmation. Three surfaces offer it — the job row, the maintenance page and
  - a job's own detail page — and each had its own copy of the same fourteen bindings. A copy is
  - how one of them comes to describe a prune's blast radius differently from the others, or to
  - keep offering the protect override to a viewer after the others stop.
  -
  - A prune is the only job type that deletes anything, so it is the only one that reads as
  - destructive, states what it will delete, and offers the protect-label override — to an admin,
  - who is the only role the endpoint answers for at all.
  -->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Play, Trash2 } from '@lucide/vue'
import type { Job } from '@/api/maintenance'
import { useSession } from '@/composables/useSession'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import type { PreflightRows } from '@/components/confirm/types'

const props = defineProps<{
  open: boolean
  job: Job
}>()

const emit = defineEmits<{
  confirm: [override: boolean]
  cancel: []
}>()

const { t } = useI18n()
const { isAdmin } = useSession()

const isPrune = computed(() => props.job.type === 'prune')

const description = computed(() => (
  isPrune.value
    ? t('maintenance.dialog.runPruneDescription')
    : t('maintenance.dialog.runDescription', { name: props.job.name })
))

const preflight = computed<PreflightRows | null>(() => (
  isPrune.value
    ? {
        willHappen: [
          t('dialogs.confirm.whatWillHappen.jobRunPrune.objectsDeleted'),
          t('dialogs.confirm.whatWillHappen.jobRunPrune.neverTouches'),
          t('dialogs.confirm.whatWillHappen.jobRunPrune.auditRecorded'),
        ],
      }
    : null
))

// An opt-in under a No verdict, not a block: nothing stops the prune, the switch only widens it.
const override = computed(() => (isPrune.value && isAdmin.value
  ? {
      label: t('maintenance.dialog.protectOverrideOptInLabel'),
      detail: t('maintenance.dialog.protectOverrideOptInDescription'),
    }
  : null))

// A digest refresh rolls tasks but loses nothing, and says up front what it leaves alone.
const note = computed(() => (props.job.type === 'digest_refresh' ? t('maintenance.dialog.digestRefreshNote') : undefined))
</script>

<template>
  <ConfirmDialog
    :open="open"
    :kind="isPrune ? 'danger' : 'primary'"
    :icon="isPrune ? Trash2 : Play"
    :title="t('maintenance.dialog.runTitle', { name: job.name })"
    :description="description"
    :confirm-label="t('maintenance.action.runNow')"
    :preflight="preflight"
    :override="override"
    :note="note"
    @confirm="(override: boolean) => emit('confirm', override)"
    @cancel="emit('cancel')"
  />
</template>
