<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
  items: string[] | Record<string, string>
  kind?: 'label' | 'env'
  redacted?: boolean
  empty?: string
}>(), {
  kind: 'env',
})

const { t } = useI18n()

const MAX = 40

interface Row { k: string; v: string | null }

const allRows = computed<Row[]>(() => {
  if (Array.isArray(props.items)) {
    return props.items.map((item) => ({ k: item, v: null }))
  }
  return Object.entries(props.items).map(([k, v]) => ({ k, v }))
})

const rows = computed(() => allRows.value.slice(0, MAX))
const overflow = computed(() => Math.max(0, allRows.value.length - MAX))
</script>

<template>
  <div v-if="rows.length" class="chiplist">
    <span v-for="row in rows" :key="row.k" class="speckip" :class="kind">
      <span class="ck">{{ row.k }}</span>
      <template v-if="!redacted && row.v">
        <span class="sep">:</span>
        <span class="cv">{{ row.v }}</span>
      </template>
    </span>
    <span v-if="overflow > 0" class="speckip faint">{{ t('detail.overflow', { n: overflow }) }}</span>
  </div>
  <p v-else class="spec-empty">{{ empty ?? t('detail.empty.noItems') }}</p>
</template>
