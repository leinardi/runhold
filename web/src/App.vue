<script setup lang="ts">
import { onMounted } from 'vue'
import { useTheme } from '@/composables/useTheme'
import { useDensity } from '@/composables/useDensity'

const { initTheme } = useTheme()
const { initDensity } = useDensity()

onMounted(() => {
  initTheme()
  initDensity()
})
</script>

<template>
  <RouterView />
</template>
