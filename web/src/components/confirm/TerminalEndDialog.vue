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
  TerminalEndDialog — the End session confirmation. Ending a session means the same thing wherever
  it is ended from, the runtime panel or Settings → Terminal, so both state it from here; only the
  description names the container, when the caller knows it.

  A consequences dialog on the Runhold side: the session is Runhold's own, and the container it ran
  in keeps running exactly as declared (ui_kits/console/Overlays.jsx, the kit's End session).
-->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { LogOut } from '@lucide/vue'
import ConfirmDialog from '@/components/confirm/ConfirmDialog.vue'

defineProps<{
  open: boolean
  /** The container the session runs in, set in bold in the description when it is known. */
  container?: string
}>()

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const { t } = useI18n()

const steps = computed(() => [
  { lead: t('drawer.terminal.endNoteLead'), text: t('drawer.terminal.endNote') },
  { lead: t('drawer.terminal.endNoteIacLead'), text: t('drawer.terminal.endNoteIac') },
  { text: t('drawer.terminal.endNoteAudit') },
])
</script>

<template>
  <ConfirmDialog
    :open="open"
    kind="danger"
    :icon="LogOut"
    wide
    :title="t('drawer.terminal.endTitle')"
    :description="t('drawer.terminal.endDescription')"
    :confirm-label="t('drawer.terminal.endSession')"
    :steps="steps"
    scope="runhold"
    @confirm="emit('confirm')"
    @cancel="emit('cancel')"
  >
    <template
      v-if="container"
      #description
    >
      <i18n-t
        keypath="drawer.terminal.endDescriptionOn"
        tag="span"
      >
        <template #container>
          <strong>{{ container }}</strong>
        </template>
      </i18n-t>
    </template>
    <template #note>
      <b>{{ t('drawer.terminal.endScopeLead') }}</b>{{ ' ' }}{{ t('drawer.terminal.endScope') }}
    </template>
  </ConfirmDialog>
</template>
