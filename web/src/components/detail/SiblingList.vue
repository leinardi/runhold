<script setup lang="ts">
import { useI18n } from 'vue-i18n'

interface Sibling {
  id: string
  label: string
  isCurrent: boolean
  hasContainer: boolean
}

defineProps<{ siblings: Sibling[] }>()

const emit = defineEmits<{
  'open-container': [id: string]
  'open-task': [id: string]
}>()

const { t } = useI18n()
</script>

<template>
  <div class="sib-list">
    <button
      v-for="s in siblings"
      :key="s.id"
      class="sib"
      :class="{ current: s.isCurrent }"
      :disabled="s.isCurrent"
      @click="s.hasContainer ? emit('open-container', s.id) : emit('open-task', s.id)"
    >
      <span class="sib-id mono">{{ s.label }}</span>
      <span v-if="s.isCurrent" class="sib-tag">{{ t('detail.siblings.current') }}</span>
      <span v-else-if="!s.hasContainer" class="sib-go mono">{{ t('detail.siblings.taskOnly') }}</span>
    </button>
    <p v-if="!siblings.length" class="spec-empty">{{ t('detail.siblings.empty') }}</p>
  </div>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
