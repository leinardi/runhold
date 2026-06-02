<script setup lang="ts">
import { onMounted } from 'vue'
import AppShell from '@/layouts/AppShell.vue'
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
  <AppShell>
    <RouterView />
  </AppShell>
</template>
