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
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'

const props = defineProps<{
  open: boolean
  title: string
  data: Record<string, unknown> | null | undefined
  loading?: boolean
}>()

const { t } = useI18n()

const emit = defineEmits<{
  close: []
}>()

type Tab = 'pretty' | 'raw'
const activeTab = ref<Tab>('pretty')

watch(
  () => props.open,
  (val) => {
    if (val) activeTab.value = 'pretty'
  },
)

function formatJson(obj: unknown): string {
  return JSON.stringify(obj, null, 2)
}
</script>

<template>
  <Sheet
    :open="open"
    @update:open="(v) => !v && emit('close')"
  >
    <SheetContent
      side="right"
      class="drawer-content flex flex-col p-0 gap-0"
    >
      <SheetHeader class="px-5 py-4 border-b border-border">
        <SheetTitle class="text-base font-semibold truncate">
          {{ t('drawer.inspect.titlePrefix', { name: title }) }}
        </SheetTitle>
      </SheetHeader>

      <div class="drawer-tabs">
        <button
          class="drawer-tab"
          :class="{ 'drawer-tab--active': activeTab === 'pretty' }"
          @click="activeTab = 'pretty'"
        >
          {{ t('drawer.inspect.pretty') }}
        </button>
        <button
          class="drawer-tab"
          :class="{ 'drawer-tab--active': activeTab === 'raw' }"
          @click="activeTab = 'raw'"
        >
          {{ t('drawer.inspect.rawJson') }}
        </button>
      </div>

      <div class="drawer-body">
        <div
          v-if="loading"
          class="drawer-msg"
        >
          {{ t('drawer.inspect.loadingShort') }}
        </div>
        <pre
          v-else-if="data"
          class="drawer-json"
        >{{ activeTab === 'raw' ? JSON.stringify(data) : formatJson(data) }}</pre>
        <p
          v-else
          class="drawer-msg"
        >
          {{ t('drawer.inspect.noDataShort') }}
        </p>
      </div>
    </SheetContent>
  </Sheet>
</template>

<style scoped>
.drawer-content {
  width: 480px;
  max-width: 100vw;
}

.drawer-tabs {
  display: flex;
  gap: var(--space-0-5);
  padding: var(--space-2) var(--space-5);
  border-bottom: 1px solid var(--border-subtle);
}

.drawer-tab {
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  padding: var(--space-1-5) var(--space-3);
  border-radius: var(--radius-md);
  border: none;
  background: transparent;
  color: var(--fg-muted);
  cursor: pointer;
}

.drawer-tab--active {
  background: var(--primary-bg);
  color: var(--primary);
}

.drawer-body {
  flex: 1;
  overflow: auto;
  padding: var(--space-4) var(--space-5);
}

.drawer-json {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--fg);
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0;
}

.drawer-msg {
  font-size: var(--text-sm);
  color: var(--fg-muted);
}
</style>
