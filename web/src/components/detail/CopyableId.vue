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
