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
  LogsOrderToggle — flips the Logs tab between oldest first and newest first. Its icon and label name
  the order shown and the one a click switches to (ui_kits/console/Overlays.jsx, LogsView).
-->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDownNarrowWide, ArrowDownWideNarrow } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import type { LogsOrder } from '@/composables/useLogsOrder'

const order = defineModel<LogsOrder>({ required: true })

const { t } = useI18n()

const newestFirst = computed(() => order.value === 'newest')
</script>

<template>
  <Button
    variant="ghost"
    size="icon-sm"
    :aria-label="newestFirst ? t('drawer.logs.orderNewestAria') : t('drawer.logs.orderOldestAria')"
    :title="newestFirst ? t('drawer.logs.orderNewestTitle') : t('drawer.logs.orderOldestTitle')"
    @click="order = newestFirst ? 'oldest' : 'newest'"
  >
    <component
      :is="newestFirst ? ArrowDownWideNarrow : ArrowDownNarrowWide"
      :size="16"
      aria-hidden="true"
    />
  </Button>
</template>
