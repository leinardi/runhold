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
  AgentRevokeDialog — the Settings → Agents revocation. A consequences dialog on the Runhold side:
  what is withdrawn is the controller's trust in one host, and nothing on that host is changed. The
  steps come from useAgentRevoke, which owns the request they describe.
-->
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { KeyRound } from '@lucide/vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'
import type { ConfirmStep } from '@/components/confirm/types'

defineProps<{
  open: boolean
  hostname: string
  steps: ConfirmStep[]
}>()

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const { t } = useI18n()
</script>

<template>
  <ConfirmDialog
    :open="open"
    kind="danger"
    :icon="KeyRound"
    wide
    :title="t('settings.agents.revokeTitle')"
    :description="t('settings.agents.revokeDescription', { hostname })"
    :confirm-label="t('settings.agents.revokeConfirm')"
    :steps="steps"
    scope="runhold"
    @confirm="emit('confirm')"
    @cancel="emit('cancel')"
  >
    <template #description>
      <i18n-t
        keypath="settings.agents.revokeDescription"
        tag="span"
      >
        <template #hostname>
          <strong>{{ hostname }}</strong>
        </template>
      </i18n-t>
    </template>
    <template #note>
      <i18n-t
        keypath="settings.agents.revokeNodeScoped"
        tag="span"
      >
        <template #lead>
          <b>{{ t('settings.agents.revokeNodeScopedLead') }}</b>
        </template>
        <template #hostname>
          <span class="mono">{{ hostname }}</span>
        </template>
      </i18n-t>
    </template>
  </ConfirmDialog>
</template>
