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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Copy } from '@lucide/vue'

const props = withDefaults(defineProps<{
  value: string
  short?: boolean
  what?: string
}>(), {
  what: 'ID',
})

const emit = defineEmits<{ copied: [] }>()

const { t } = useI18n()

const display = computed(() =>
  props.short && props.value.length > 12 ? props.value.slice(0, 12) + '…' : props.value,
)

async function copy() {
  await navigator.clipboard.writeText(props.value)
  emit('copied')
}
</script>

<template>
  <button class="idline mono" :title="t('detail.copy')" @click="copy">
    {{ display }}
    <Copy :size="13" />
  </button>
</template>
