<script setup lang="ts">
defineProps<{ version: string }>()
</script>

<template>
  <span class="future-badge">{{ version }}</span>
</template>
