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
  /** Show only the first this-many characters, then an ellipsis: a long ID in a narrow card. */
  chars?: number
  what?: string
  // Only the copy icon, for a value already shown beside it (a <pre> block, say): the button then
  // names what it copies instead of repeating the value.
  iconOnly?: boolean
}>(), {
  what: undefined,
  chars: undefined,
})

const emit = defineEmits<{ copied: [] }>()

const { t } = useI18n()

const whatLabel = computed(() => props.what ?? t('detail.copyDefaultWhat'))

const copied = ref(false)
let resetTimer: ReturnType<typeof setTimeout> | null = null

// Docker's short ID is the first 12 characters, the form docker ps prints: a complete identifier,
// not a cut-off, so it carries no ellipsis.
const SHORT_ID_LENGTH = 12
const display = computed(() => {
  if (props.short) return props.value.slice(0, SHORT_ID_LENGTH)
  if (props.chars && props.value.length > props.chars) return props.value.slice(0, props.chars) + '…'

  return props.value
})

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
    :aria-label="iconOnly ? t('detail.copyWhat', { what: whatLabel }) : undefined"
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
    :aria-label="copied ? t('detail.copied', { what: whatLabel }) : undefined"
  />
</template>

<!-- Its own rule: with two root nodes the component inherits no parent's scoped .mono. -->
<style scoped>
.mono {
  font-family: var(--font-mono);
}
</style>
