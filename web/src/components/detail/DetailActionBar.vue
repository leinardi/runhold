<script setup lang="ts">
defineProps<{ label: string }>()
</script>

<template>
  <div class="detail-actionbar" role="toolbar" :aria-label="label">
    <slot />
  </div>
</template>
