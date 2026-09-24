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
  LogsDisplayMenu — the Logs toolbar's ⋯ menu, which the spec calls the display options menu:
  timestamps, line wrap and download, as the UI kit's LogsView overflow menu has them.

  The trigger follows detail/DetailMoreBtn: a native title rather than a Reka Tooltip, because a
  TooltipTrigger wrapped around a menu trigger takes over the menu's anchor and the content opens
  anchored to nothing. It is ghost, as the kit's is, and size="icon-sm" makes it square at
  calc(var(--space-6) + var(--space-1)) — the same expression that sets the toolbar's other
  controls' height, so the row stays one line of controls.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Clock, Download, MoreHorizontal, WrapText } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

defineProps<{
  // Nothing to download while no line is shown.
  canDownload: boolean
}>()

const showTimestamps = defineModel<boolean>('showTimestamps', { required: true })
const wrap = defineModel<boolean>('wrap', { required: true })

const emit = defineEmits<{
  download: []
}>()

const { t } = useI18n()

// A toggle keeps the menu open, as the kit's keepOpen items do: the operator sees the lines change
// behind it and may flip the other one too.
function keepOpen(event: Event) {
  event.preventDefault()
}
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <Button
        variant="ghost"
        size="icon-sm"
        :aria-label="t('drawer.logs.displayOptions')"
        :title="t('drawer.logs.displayOptions')"
      >
        <MoreHorizontal
          :size="16"
          aria-hidden="true"
        />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end">
      <DropdownMenuCheckboxItem
        v-model="showTimestamps"
        class="gap-2"
        @select="keepOpen"
      >
        <Clock
          :size="15"
          aria-hidden="true"
        />
        {{ t('drawer.logs.showTimestamps') }}
      </DropdownMenuCheckboxItem>
      <DropdownMenuCheckboxItem
        v-model="wrap"
        class="gap-2"
        @select="keepOpen"
      >
        <WrapText
          :size="15"
          aria-hidden="true"
        />
        {{ t('drawer.logs.wrapLines') }}
      </DropdownMenuCheckboxItem>
      <DropdownMenuSeparator />
      <!-- Inset, so its icon lines up with the toggles' behind their check column. -->
      <DropdownMenuItem
        inset
        :disabled="!canDownload"
        @select="emit('download')"
      >
        <Download
          :size="15"
          aria-hidden="true"
        />
        {{ t('drawer.logs.downloadLogs') }}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
