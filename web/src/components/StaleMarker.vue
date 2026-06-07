<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Clock } from '@lucide/vue'
import { formatRelative } from '@/composables/useTimeFormat'

const props = defineProps<{
  lastSeenAt: string | null | undefined
  stale?: boolean
}>()

const { t } = useI18n()

const isStale = computed(() => {
  if (props.stale) return true
  if (!props.lastSeenAt) return false
  return Date.now() - new Date(props.lastSeenAt).getTime() > 5 * 60_000
})

const title = computed(() => {
  if (!props.lastSeenAt) return t('badges.stale.noLastSeen')
  return t('badges.stale.lastSeen', { relative: formatRelative(props.lastSeenAt) })
})
</script>

<template>
  <span
    v-if="isStale"
    class="stale-marker"
    :title="title"
    :aria-label="title"
  >
    <Clock
      :size="12"
      :stroke-width="2"
      aria-hidden="true"
    />
    {{ t('badges.stale.label') }}
  </span>
</template>

<style scoped>
.stale-marker {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  font-family: var(--font-cond);
  font-size: var(--text-caption);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps);
  text-transform: uppercase;
  border-radius: var(--radius-full);
  padding: var(--space-0-5) var(--space-2) var(--space-0-5) var(--space-1-5);
  background: var(--stale-bg, var(--warn-bg));
  border: 1px solid var(--stale-border, var(--warn-border));
  color: var(--stale, var(--warn));
}
</style>
