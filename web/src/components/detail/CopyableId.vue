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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy } from '@lucide/vue'

const props = withDefaults(defineProps<{
  value: string
  short?: boolean
  what?: string
  // Only the copy icon, for a value already shown beside it (a <pre> block, say): the button then
  // names what it copies instead of repeating the value.
  iconOnly?: boolean
}>(), {
  what: 'ID',
})

const emit = defineEmits<{ copied: [] }>()

const { t } = useI18n()

const copied = ref(false)
let resetTimer: ReturnType<typeof setTimeout> | null = null

const display = computed(() =>
  props.short && props.value.length > 12 ? props.value.slice(0, 12) + '…' : props.value,
)

async function copy() {
  await navigator.clipboard.writeText(props.value)
  copied.value = true
  emit('copied')
  if (resetTimer) clearTimeout(resetTimer)
  resetTimer = setTimeout(() => { copied.value = false }, 1500)
}
</script>

<template>
  <button
    class="idline mono"
    :title="t('detail.copy')"
    :aria-label="iconOnly ? t('detail.copyWhat', { what: props.what }) : undefined"
    @click="copy"
  >
    <template v-if="!iconOnly">
      {{ display }}
    </template>
    <Check
      v-if="copied"
      :size="13"
      aria-hidden="true"
    />
    <Copy
      v-else
      :size="13"
      aria-hidden="true"
    />
  </button>
  <span
    class="sr-only"
    role="status"
    aria-live="polite"
    :aria-label="copied ? t('detail.copied', { what: props.what }) : undefined"
  />
</template>
