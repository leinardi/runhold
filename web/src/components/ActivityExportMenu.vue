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
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Braces, Download, Sheet } from '@lucide/vue'
import { exportAuditEvents, type AuditExportFormat, type ListAuditParams } from '@/api/audit'
import { errorMessage } from '@/api/client'
import { saveFile } from '@/lib/download'
import { useToast } from '@/composables/useToast'
import ActionBtn from '@/components/detail/ActionBtn.vue'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

// Activity's Export: every event the page's filters match, not the pages loaded so far, as CSV for
// a spreadsheet or NDJSON for a script (GET /api/audit/export).
const props = defineProps<{ filters: ListAuditParams }>()

const { t } = useI18n()
const toast = useToast()
const pending = ref(false)

async function download(format: AuditExportFormat) {
  pending.value = true
  try {
    const file = await exportAuditEvents(props.filters, format)
    saveFile(file.blob, file.filename)
  } catch (err) {
    toast.error(errorMessage(err, t('activity.page.exportFailed')))
  } finally {
    pending.value = false
  }
}
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <ActionBtn
        :icon="Download"
        :label="t('activity.page.export')"
        :disabled="pending"
      />
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end">
      <DropdownMenuItem
        class="gap-2"
        @select="download('csv')"
      >
        <Sheet
          :size="15"
          aria-hidden="true"
        />
        {{ t('activity.page.exportCsv') }}
      </DropdownMenuItem>
      <DropdownMenuItem
        class="gap-2"
        @select="download('ndjson')"
      >
        <Braces
          :size="15"
          aria-hidden="true"
        />
        {{ t('activity.page.exportNdjson') }}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
